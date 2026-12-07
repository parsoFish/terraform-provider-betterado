package taskagent

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource              = (*AgentDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*AgentDataSource)(nil)
)

// AgentDataSource is the terraform-plugin-framework data source for betterado_agent.
type AgentDataSource struct {
	client *client.AggregatedClient
}

// NewAgentDataSource returns a new framework data source for betterado_agent.
func NewAgentDataSource() datasource.DataSource { return &AgentDataSource{} }

// poolAgentDataModel is the tfsdk model for the data source.
type poolAgentDataModel struct {
	ID                    types.String `tfsdk:"id"`
	PoolID                types.Int64  `tfsdk:"pool_id"`
	AgentID               types.Int64  `tfsdk:"agent_id"`
	Name                  types.String `tfsdk:"name"`
	Enabled               types.Bool   `tfsdk:"enabled"`
	MaxParallelism        types.Int64  `tfsdk:"max_parallelism"`
	UserCapabilities      types.Map    `tfsdk:"user_capabilities"`
	SystemCapabilities    types.Map    `tfsdk:"system_capabilities"`
	Version               types.String `tfsdk:"version"`
	OsDescription         types.String `tfsdk:"os_description"`
	AuthorizationClientID types.String `tfsdk:"authorization_client_id"`
	AuthorizationURL      types.String `tfsdk:"authorization_url"`
	AccessPoint           types.String `tfsdk:"access_point"`
	ProvisioningState     types.String `tfsdk:"provisioning_state"`
	Status                types.String `tfsdk:"status"`
	StatusChangedOn       types.String `tfsdk:"status_changed_on"`
	CreatedOn             types.String `tfsdk:"created_on"`
	PendingUpdate         types.Object `tfsdk:"pending_update"`
	Properties            types.Map    `tfsdk:"properties"`
}

func (d *AgentDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_agent"
}

func (d *AgentDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) schema.Attribute { return schema.StringAttribute{Computed: true, Description: desc} }
	capabilities := func(desc string) schema.Attribute {
		return schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: desc}
	}
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an agent registered in an Azure DevOps agent pool.",
		Attributes: map[string]schema.Attribute{
			"id": str("The ID of the agent in the form `<pool_id>/<agent_id>`."),
			"pool_id": schema.Int64Attribute{
				Required:    true,
				Description: "The ID of the agent pool the agent is registered in.",
			},
			"agent_id": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "The numeric ID of the agent within its pool. Exactly one of `agent_id` and `name` must be set.",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the agent. Exactly one of `agent_id` and `name` must be set.",
				Validators: []validator.String{
					agentPoolNameNotBlank{},
					stringvalidator.ExactlyOneOf(path.MatchRoot("agent_id")),
				},
			},
			"enabled":                 schema.BoolAttribute{Computed: true, Description: "Whether the agent runs jobs."},
			"max_parallelism":         schema.Int64Attribute{Computed: true, Description: "The maximum number of jobs the agent runs in parallel."},
			"user_capabilities":       capabilities("The user-defined capabilities of the agent."),
			"system_capabilities":     capabilities("The system capabilities the agent reports about its host."),
			"version":                 str("The agent software version."),
			"os_description":          str("A description of the operating system of the agent host."),
			"authorization_client_id": str("The OAuth client identifier of the agent."),
			"authorization_url":       str("The endpoint the agent obtains access tokens from."),
			"access_point":            str("The access point of the agent."),
			"provisioning_state":      str("The provisioning state of the agent."),
			"status":                  str("Whether the agent is `online` or `offline`."),
			"status_changed_on":       str("When the connectivity status of the agent last changed (RFC 3339)."),
			"created_on":              str("When the agent was created (RFC 3339)."),
			"pending_update": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The pending self-update of the agent, null when none is pending.",
				Attributes: map[string]schema.Attribute{
					"current_state":  str("The state of the update."),
					"reason":         str("Why the update was requested: `manual`, `minAgentVersionRequired` or `downgrade`."),
					"requested_by":   schema.SingleNestedAttribute{Computed: true, Description: "The identity that requested the update.", Attributes: agentPoolIdentityDataSourceAttributes()},
					"request_time":   str("When the update was requested (RFC 3339)."),
					"source_version": str("The agent version before the update."),
					"target_version": str("The agent version the update installs."),
				},
			},
			"properties": capabilities("The server-managed property bag of the agent."),
		},
	}
}

func (d *AgentDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	d.client = agg
}

func (d *AgentDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model poolAgentDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	poolID := int(model.PoolID.ValueInt64())

	agent := d.lookupAgent(ctx, poolID, model, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	values, diags := flattenPoolAgent(agent)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(poolAgentID(int64(poolID), values.AgentID.ValueInt64()))
	model.AgentID = values.AgentID
	model.Name = values.Name
	model.Enabled = values.Enabled
	model.MaxParallelism = values.MaxParallelism
	model.UserCapabilities = values.UserCapabilities
	model.SystemCapabilities = values.SystemCapabilities
	model.Version = values.Version
	model.OsDescription = values.OsDescription
	model.AuthorizationClientID = values.ClientID
	model.AuthorizationURL = values.AuthorizationURL
	model.AccessPoint = values.AccessPoint
	model.ProvisioningState = values.ProvisioningState
	model.Status = values.Status
	model.StatusChangedOn = values.StatusChangedOn
	model.CreatedOn = values.CreatedOn
	model.PendingUpdate = values.PendingUpdate
	model.Properties = values.Properties
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// lookupAgent finds the agent by id when agent_id is set, otherwise by name.
func (d *AgentDataSource) lookupAgent(ctx context.Context, poolID int, model poolAgentDataModel, diags *diag.Diagnostics) *taskagent.TaskAgent {
	if !model.AgentID.IsNull() && !model.AgentID.IsUnknown() {
		agentID := int(model.AgentID.ValueInt64())
		agent, err := d.client.TaskAgentClient.GetAgent(ctx, poolAgentGetArgs(poolID, agentID))
		if err != nil {
			if utils.ResponseWasNotFound(err) {
				diags.AddError("Agent not found", fmt.Sprintf("Unable to find agent %d in pool %d", agentID, poolID))
				return nil
			}
			diags.AddError("Error reading agent", fmt.Sprintf("looking up agent %d in pool %d: %v", agentID, poolID, err))
			return nil
		}
		if agent == nil || agent.Id == nil {
			diags.AddError("Agent not found", fmt.Sprintf("Unable to find agent %d in pool %d", agentID, poolID))
			return nil
		}
		return agent
	}

	name := model.Name.ValueString()
	include := true
	agents, err := d.client.TaskAgentClient.GetAgents(ctx, taskagent.GetAgentsArgs{
		PoolId:              &poolID,
		AgentName:           converter.String(name),
		IncludeCapabilities: &include,
		PropertyFilters:     &[]string{"*"},
	})
	if err != nil {
		diags.AddError("Error reading agents", fmt.Sprintf("listing agents of pool %d: %v", poolID, err))
		return nil
	}
	var matches []taskagent.TaskAgent
	if agents != nil {
		for _, a := range *agents {
			if a.Id != nil && a.Name != nil && strings.EqualFold(*a.Name, name) {
				matches = append(matches, a)
			}
		}
	}
	switch len(matches) {
	case 0:
		diags.AddError("Agent not found", fmt.Sprintf("Unable to find an agent named %q in pool %d", name, poolID))
		return nil
	case 1:
		return &matches[0]
	default:
		diags.AddError("Multiple agents found", fmt.Sprintf("Found %d agents named %q in pool %d; use agent_id", len(matches), name, poolID))
		return nil
	}
}
