package taskagent

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource              = (*AgentsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*AgentsDataSource)(nil)
)

// AgentsDataSource is the terraform-plugin-framework data source for
// betterado_agents: the agents registered in one agent pool.
type AgentsDataSource struct {
	client *client.AggregatedClient
}

// NewAgentsDataSource returns a new framework data source for betterado_agents.
func NewAgentsDataSource() datasource.DataSource {
	return &AgentsDataSource{}
}

// agentsDataModel is the tfsdk model for the data source.
type agentsDataModel struct {
	ID                          types.String `tfsdk:"id"`
	PoolID                      types.Int64  `tfsdk:"pool_id"`
	AgentName                   types.String `tfsdk:"agent_name"`
	IncludeCapabilities         types.Bool   `tfsdk:"include_capabilities"`
	IncludeAssignedRequest      types.Bool   `tfsdk:"include_assigned_request"`
	IncludeLastCompletedRequest types.Bool   `tfsdk:"include_last_completed_request"`
	PropertyFilters             types.List   `tfsdk:"property_filters"`
	Demands                     types.List   `tfsdk:"demands"`
	Agents                      types.List   `tfsdk:"agents"`
}

func (d *AgentsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_agents"
}

func (d *AgentsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	notBlank := []validator.String{stringvalidator.LengthAtLeast(1)}
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the agents registered in an Azure DevOps agent pool.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the data source (the pool ID).",
			},
			"pool_id": schema.Int64Attribute{
				Required:    true,
				Description: "The ID of the agent pool whose agents are listed.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"agent_name": schema.StringAttribute{
				Optional:    true,
				Description: "Only return the agent with this name.",
				Validators:  notBlank,
			},
			"include_capabilities": schema.BoolAttribute{
				Optional:    true,
				Description: "Whether to return the system and user capabilities of each agent.",
			},
			"include_assigned_request": schema.BoolAttribute{
				Optional:    true,
				Description: "Whether to return the job request each agent is currently running.",
			},
			"include_last_completed_request": schema.BoolAttribute{
				Optional:    true,
				Description: "Whether to return the job request each agent completed most recently.",
			},
			"property_filters": schema.ListAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Names of the custom agent properties to return in `properties`.",
				Validators:  []validator.List{listvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))},
			},
			"demands": schema.ListAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Only return agents that can satisfy these demands, for example `git` or `Agent.OS -equals Linux`.",
				Validators:  []validator.List{listvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))},
			},
			"agents": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "The agents of the pool.",
				NestedObject: schema.NestedAttributeObject{Attributes: agentsItemSchemaAttributes()},
			},
		},
	}
}

func (d *AgentsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *AgentsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model agentsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args, diags := agentsExpandArgs(ctx, model)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	agents, err := d.client.TaskAgentClient.GetAgents(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error reading agents",
			fmt.Sprintf("listing agents of agent pool %d: %v", *args.PoolId, err))
		return
	}

	items, diags := flattenAgentsList(agents)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(strconv.FormatInt(model.PoolID.ValueInt64(), 10))
	model.Agents = items
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// agentsExpandArgs turns the configured filters into the GetAgents arguments.
// Unset filters stay nil so the request carries no query parameter for them.
func agentsExpandArgs(ctx context.Context, model agentsDataModel) (taskagent.GetAgentsArgs, diag.Diagnostics) {
	var diags diag.Diagnostics
	poolID := int(model.PoolID.ValueInt64())
	args := taskagent.GetAgentsArgs{PoolId: &poolID}

	if !model.AgentName.IsNull() {
		args.AgentName = model.AgentName.ValueStringPointer()
	}
	if !model.IncludeCapabilities.IsNull() {
		args.IncludeCapabilities = model.IncludeCapabilities.ValueBoolPointer()
	}
	if !model.IncludeAssignedRequest.IsNull() {
		args.IncludeAssignedRequest = model.IncludeAssignedRequest.ValueBoolPointer()
	}
	if !model.IncludeLastCompletedRequest.IsNull() {
		args.IncludeLastCompletedRequest = model.IncludeLastCompletedRequest.ValueBoolPointer()
	}
	if !model.PropertyFilters.IsNull() {
		var filters []string
		diags.Append(model.PropertyFilters.ElementsAs(ctx, &filters, false)...)
		args.PropertyFilters = &filters
	}
	if !model.Demands.IsNull() {
		var demands []string
		diags.Append(model.Demands.ElementsAs(ctx, &demands, false)...)
		args.Demands = &demands
	}
	return args, diags
}
