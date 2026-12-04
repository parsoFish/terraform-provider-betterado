package taskagent

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource              = (*AgentCloudDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*AgentCloudDataSource)(nil)
)

// AgentCloudDataSource is the terraform-plugin-framework data source for betterado_agent_cloud.
type AgentCloudDataSource struct {
	client *client.AggregatedClient
}

// NewAgentCloudDataSource returns a new framework data source for betterado_agent_cloud.
func NewAgentCloudDataSource() datasource.DataSource {
	return &AgentCloudDataSource{}
}

// agentCloudDataModel is the tfsdk model of the data source: the resource's
// attributes without the write-only shared secret.
type agentCloudDataModel struct {
	ID                            types.String `tfsdk:"id"`
	AgentCloudID                  types.Int64  `tfsdk:"agent_cloud_id"`
	Name                          types.String `tfsdk:"name"`
	Type                          types.String `tfsdk:"type"`
	AcquireAgentEndpoint          types.String `tfsdk:"acquire_agent_endpoint"`
	ReleaseAgentEndpoint          types.String `tfsdk:"release_agent_endpoint"`
	GetAgentDefinitionEndpoint    types.String `tfsdk:"get_agent_definition_endpoint"`
	GetAgentRequestStatusEndpoint types.String `tfsdk:"get_agent_request_status_endpoint"`
	GetAccountParallelismEndpoint types.String `tfsdk:"get_account_parallelism_endpoint"`
	AcquisitionTimeout            types.Int64  `tfsdk:"acquisition_timeout"`
	MaxParallelism                types.Int64  `tfsdk:"max_parallelism"`
	Internal                      types.Bool   `tfsdk:"internal"`
}

func (d *AgentCloudDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_agent_cloud"
}

func (d *AgentCloudDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computedString := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: description}
	}
	resp.Schema = schema.Schema{
		Description: "Reads an Azure DevOps agent cloud by its integer id or by its name. The organisation always has the " +
			"internal `Azure Pipelines` cloud (id 1).",
		Attributes: map[string]schema.Attribute{
			"id": computedString("The UUID of the agent cloud."),
			"agent_cloud_id": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "The integer id of the agent cloud. Set exactly one of `agent_cloud_id` and `name`.",
				Validators: []validator.Int64{
					int64validator.AtLeast(1),
					int64validator.ExactlyOneOf(path.MatchRoot("name")),
				},
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the agent cloud, matched case-insensitively. Set exactly one of `agent_cloud_id` and `name`.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.ExactlyOneOf(path.MatchRoot("agent_cloud_id")),
				},
			},
			"type":                              computedString("The agent cloud type."),
			"acquire_agent_endpoint":            computedString("The endpoint the service calls to acquire a new agent."),
			"release_agent_endpoint":            computedString("The endpoint the service calls to release an agent."),
			"get_agent_definition_endpoint":     computedString("The endpoint that returns the agent definitions."),
			"get_agent_request_status_endpoint": computedString("The endpoint that returns the status of an agent request."),
			"get_account_parallelism_endpoint":  computedString("The endpoint that returns the parallelism available to the account."),
			"acquisition_timeout": schema.Int64Attribute{
				Computed:    true,
				Description: "How long the service waits for the cloud to acquire an agent.",
			},
			"max_parallelism": schema.Int64Attribute{
				Computed:    true,
				Description: "The maximum number of agents the cloud may run in parallel.",
			},
			"internal": schema.BoolAttribute{
				Computed:    true,
				Description: "True for a platform cloud that is not user-manageable.",
			},
		},
	}
}

func (d *AgentCloudDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	d.client = agg
}

func (d *AgentCloudDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model agentCloudDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var (
		cloud *taskagent.TaskAgentCloud
		err   error
	)
	switch {
	case !model.AgentCloudID.IsNull() && !model.AgentCloudID.IsUnknown():
		id := int(model.AgentCloudID.ValueInt64())
		cloud, err = agentCloudGet(ctx, d.client.TaskAgentClient, id)
		if err == nil && cloud == nil {
			err = fmt.Errorf("agent cloud %d does not exist", id)
		}
	case !model.Name.IsNull() && !model.Name.IsUnknown():
		cloud, err = agentCloudFindByName(ctx, d.client.TaskAgentClient, model.Name.ValueString())
	default:
		err = fmt.Errorf("set exactly one of agent_cloud_id and name")
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading agent cloud", err.Error())
		return
	}

	flat := agentCloudFlatten(cloud)
	out := agentCloudDataModel{
		ID:                            flat.id,
		AgentCloudID:                  flat.agentCloudID,
		Name:                          flat.name,
		Type:                          flat.cloudType,
		AcquireAgentEndpoint:          flat.acquireAgentEndpoint,
		ReleaseAgentEndpoint:          flat.releaseAgentEndpoint,
		GetAgentDefinitionEndpoint:    flat.getAgentDefinitionEndpoint,
		GetAgentRequestStatusEndpoint: flat.getAgentRequestStatusEndpoint,
		GetAccountParallelismEndpoint: flat.getAccountParallelismEndpoint,
		AcquisitionTimeout:            flat.acquisitionTimeout,
		MaxParallelism:                flat.maxParallelism,
		Internal:                      flat.internal,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &out)...)
}

// agentCloudFindByName finds the one agent cloud with the given name,
// case-insensitively. No match and more than one match are both errors.
func agentCloudFindByName(ctx context.Context, c taskagent.Client, name string) (*taskagent.TaskAgentCloud, error) {
	clouds, err := c.GetAgentClouds(ctx, taskagent.GetAgentCloudsArgs{})
	if err != nil {
		return nil, fmt.Errorf("listing agent clouds: %w", err)
	}
	var matches []taskagent.TaskAgentCloud
	if clouds != nil {
		for _, cur := range *clouds {
			if cur.Name != nil && strings.EqualFold(*cur.Name, name) {
				matches = append(matches, cur)
			}
		}
	}
	switch len(matches) {
	case 0:
		return nil, fmt.Errorf("no agent cloud named %q", name)
	case 1:
		return &matches[0], nil
	default:
		return nil, fmt.Errorf("%d agent clouds are named %q; look the cloud up by agent_cloud_id", len(matches), name)
	}
}
