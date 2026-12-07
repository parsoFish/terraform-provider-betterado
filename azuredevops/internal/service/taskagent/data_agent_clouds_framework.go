package taskagent

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// agentCloudsDataSourceID is the fixed id of the organisation-wide list.
const agentCloudsDataSourceID = "agent-clouds"

var (
	_ datasource.DataSource              = (*agentCloudsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*agentCloudsDataSource)(nil)
)

// agentCloudsDataSource is the data source for betterado_agent_clouds.
type agentCloudsDataSource struct {
	client *client.AggregatedClient
}

// NewAgentCloudsDataSource returns the data source for betterado_agent_clouds.
func NewAgentCloudsDataSource() datasource.DataSource {
	return &agentCloudsDataSource{}
}

type agentCloudsDataModel struct {
	ID          types.String          `tfsdk:"id"`
	AgentClouds []agentCloudsRowModel `tfsdk:"agent_clouds"`
}

// agentCloudsRowModel deliberately has no shared secret: the data source never
// exposes a credential.
type agentCloudsRowModel struct {
	ID                            types.String `tfsdk:"id"`
	AgentCloudID                  types.Int64  `tfsdk:"agent_cloud_id"`
	Name                          types.String `tfsdk:"name"`
	Type                          types.String `tfsdk:"type"`
	Internal                      types.Bool   `tfsdk:"internal"`
	AcquireAgentEndpoint          types.String `tfsdk:"acquire_agent_endpoint"`
	ReleaseAgentEndpoint          types.String `tfsdk:"release_agent_endpoint"`
	GetAccountParallelismEndpoint types.String `tfsdk:"get_account_parallelism_endpoint"`
	GetAgentDefinitionEndpoint    types.String `tfsdk:"get_agent_definition_endpoint"`
	GetAgentRequestStatusEndpoint types.String `tfsdk:"get_agent_request_status_endpoint"`
	AcquisitionTimeout            types.Int64  `tfsdk:"acquisition_timeout"`
	MaxParallelism                types.Int64  `tfsdk:"max_parallelism"`
}

func (d *agentCloudsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_agent_clouds"
}

func (d *agentCloudsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the agent clouds of the organisation. The shared secret of a cloud is never exposed.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Always `" + agentCloudsDataSourceID + "`: the agent clouds are organisation-wide.",
			},
			"agent_clouds": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The agent clouds of the organisation, including the internal `Azure Pipelines` cloud.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                               schema.StringAttribute{Computed: true, Description: "The id (UUID) of the agent cloud."},
						"agent_cloud_id":                   schema.Int64Attribute{Computed: true, Description: "The numeric id of the agent cloud."},
						"name":                             schema.StringAttribute{Computed: true, Description: "The name of the agent cloud."},
						"type":                             schema.StringAttribute{Computed: true, Description: "The type of the agent cloud."},
						"internal":                         schema.BoolAttribute{Computed: true, Description: "Whether the agent cloud is internal to the service and not user-manageable."},
						"acquire_agent_endpoint":           schema.StringAttribute{Computed: true, Description: "The endpoint a request to acquire a new agent is made to."},
						"release_agent_endpoint":           schema.StringAttribute{Computed: true, Description: "The endpoint a request to release an agent is made to."},
						"get_account_parallelism_endpoint": schema.StringAttribute{Computed: true, Description: "The endpoint the account parallelism is read from."},
						"get_agent_definition_endpoint":    schema.StringAttribute{Computed: true, Description: "The endpoint the agent definitions are read from."},
						"get_agent_request_status_endpoint": schema.StringAttribute{
							Computed:    true,
							Description: "The endpoint the status of an agent request is read from.",
						},
						"acquisition_timeout": schema.Int64Attribute{Computed: true, Description: "The time, in seconds, after which an agent acquisition times out."},
						"max_parallelism":     schema.Int64Attribute{Computed: true, Description: "The maximum number of agents the cloud runs in parallel."},
					},
				},
			},
		},
	}
}

func (d *agentCloudsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	agg, diags := orgExtrasClientFrom(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	d.client = agg
}

func (d *agentCloudsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	clouds, err := d.client.TaskAgentClient.GetAgentClouds(ctx, taskagent.GetAgentCloudsArgs{})
	if err != nil {
		resp.Diagnostics.AddError("Error reading the agent clouds", fmt.Sprintf("listing the agent clouds: %v", err))
		return
	}

	model := agentCloudsDataModel{
		ID:          types.StringValue(agentCloudsDataSourceID),
		AgentClouds: flattenAgentCloudsRows(clouds),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func flattenAgentCloudsRows(clouds *[]taskagent.TaskAgentCloud) []agentCloudsRowModel {
	if clouds == nil {
		return []agentCloudsRowModel{}
	}
	rows := make([]agentCloudsRowModel, 0, len(*clouds))
	for _, c := range *clouds {
		rows = append(rows, agentCloudsRowModel{
			ID:                            orgExtrasUUID(c.Id),
			AgentCloudID:                  orgExtrasInt64(c.AgentCloudId),
			Name:                          orgExtrasString(c.Name),
			Type:                          orgExtrasString(c.Type),
			Internal:                      orgExtrasBool(c.Internal),
			AcquireAgentEndpoint:          orgExtrasString(c.AcquireAgentEndpoint),
			ReleaseAgentEndpoint:          orgExtrasString(c.ReleaseAgentEndpoint),
			GetAccountParallelismEndpoint: orgExtrasString(c.GetAccountParallelismEndpoint),
			GetAgentDefinitionEndpoint:    orgExtrasString(c.GetAgentDefinitionEndpoint),
			GetAgentRequestStatusEndpoint: orgExtrasString(c.GetAgentRequestStatusEndpoint),
			AcquisitionTimeout:            orgExtrasInt64(c.AcquisitionTimeout),
			MaxParallelism:                orgExtrasInt64(c.MaxParallelism),
		})
	}
	return rows
}
