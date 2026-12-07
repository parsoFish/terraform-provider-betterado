package taskagent

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource              = (*AgentPoolsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*AgentPoolsDataSource)(nil)
)

// AgentPoolsDataSource is the terraform-plugin-framework data source for
// betterado_agent_pools.
type AgentPoolsDataSource struct {
	client *client.AggregatedClient
}

// NewAgentPoolsDataSource returns a new framework data source for betterado_agent_pools.
func NewAgentPoolsDataSource() datasource.DataSource {
	return &AgentPoolsDataSource{}
}

// agentPoolsActionFilters lists the values of the action filter, in the case the API takes them.
var agentPoolsActionFilters = []string{
	string(taskagent.TaskAgentPoolActionFilterValues.None),
	string(taskagent.TaskAgentPoolActionFilterValues.Manage),
	string(taskagent.TaskAgentPoolActionFilterValues.Use),
}

// agentPoolsDataModel is the tfsdk model for the data source.
type agentPoolsDataModel struct {
	ID           types.String         `tfsdk:"id"`
	Name         types.String         `tfsdk:"name"`
	PoolType     types.String         `tfsdk:"pool_type"`
	ActionFilter types.String         `tfsdk:"action_filter"`
	Properties   types.Set            `tfsdk:"properties"`
	IDs          types.Set            `tfsdk:"ids"`
	AgentPools   []agentPoolItemModel `tfsdk:"agent_pools"`
}

// agentPoolItemModel is the model for each agent pool entry in the list.
type agentPoolItemModel struct {
	ID            types.Int64  `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	PoolType      types.String `tfsdk:"pool_type"`
	AutoProvision types.Bool   `tfsdk:"auto_provision"`
	AutoUpdate    types.Bool   `tfsdk:"auto_update"`
	AgentCloudID  types.Int64  `tfsdk:"agent_cloud_id"`
	AutoSize      types.Bool   `tfsdk:"auto_size"`
	Options       types.String `tfsdk:"options"`
	Owner         types.Object `tfsdk:"owner"`
	CreatedBy     types.Object `tfsdk:"created_by"`
	CreatedOn     types.String `tfsdk:"created_on"`
	IsHosted      types.Bool   `tfsdk:"is_hosted"`
	IsLegacy      types.Bool   `tfsdk:"is_legacy"`
	Size          types.Int64  `tfsdk:"size"`
	TargetSize    types.Int64  `tfsdk:"target_size"`
	Scope         types.String `tfsdk:"scope"`
	Properties    types.Map    `tfsdk:"properties"`
}

func (d *AgentPoolsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_agent_pools"
}

func (d *AgentPoolsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about the Azure DevOps Agent Pools of the organization, optionally narrowed by filters.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the data source (timestamp).",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Description: "Only return the pool with this name. The service matches the whole name, ignoring letter case.",
				Validators: []validator.String{
					agentPoolNameNotBlank{},
				},
			},
			"pool_type": schema.StringAttribute{
				Optional:    true,
				Description: "Only return pools of this type: `automation` or `deployment` (letter case is not significant).",
				Validators: []validator.String{
					stringvalidator.OneOfCaseInsensitive(agentPoolPoolTypes...),
				},
			},
			"action_filter": schema.StringAttribute{
				Optional:    true,
				Description: "Only return pools the calling identity may `use` or `manage` (`none` applies no filter).",
				Validators: []validator.String{
					stringvalidator.OneOf(agentPoolsActionFilters...),
				},
			},
			"properties": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Names of pool properties the service should include in each pool's `properties`.",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
				},
			},
			"ids": schema.SetAttribute{
				Optional:    true,
				ElementType: types.Int64Type,
				Description: "Only return the pools with these IDs; an ID no pool has is left out of the result. " +
					"Cannot be combined with `name`, `pool_type` or `properties`.",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueInt64sAre(int64validator.AtLeast(1)),
					setvalidator.ConflictsWith(
						path.MatchRoot("name"),
						path.MatchRoot("pool_type"),
						path.MatchRoot("properties"),
					),
				},
			},
			"agent_pools": schema.ListNestedAttribute{
				Computed:    true,
				Description: "A list of existing agent pools.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.Int64Attribute{
							Computed:    true,
							Description: "The ID of the agent pool.",
						},
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "The name of the agent pool.",
						},
						"pool_type": schema.StringAttribute{
							Computed:    true,
							Description: "The type of the agent pool (Automation or Deployment).",
						},
						"auto_provision": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the agent pool is automatically provisioned.",
						},
						"auto_update": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether agents in the pool are automatically updated.",
						},
						"agent_cloud_id": schema.Int64Attribute{
							Computed:    true,
							Description: "The ID of the agent cloud the pool is associated with.",
						},
						"auto_size": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the pool autosizes itself based on the agent cloud provider settings.",
						},
						"options": schema.StringAttribute{
							Computed:    true,
							Description: "Additional pool settings (none, elasticPool, singleUseAgents, preserveAgentOnJobFailure).",
						},
						"owner": schema.SingleNestedAttribute{
							Computed:    true,
							Description: "The owner (administrator) identity of the pool.",
							Attributes:  agentPoolIdentityDataSourceAttributes(),
						},
						"created_by": schema.SingleNestedAttribute{
							Computed:    true,
							Description: "The identity that created the pool.",
							Attributes:  agentPoolIdentityDataSourceAttributes(),
						},
						"created_on": schema.StringAttribute{
							Computed:    true,
							Description: "The creation time of the pool (RFC 3339).",
						},
						"is_hosted": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the pool is managed by the service (Microsoft-hosted).",
						},
						"is_legacy": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the pool is a legacy pool.",
						},
						"size": schema.Int64Attribute{
							Computed:    true,
							Description: "The current number of agents in the pool.",
						},
						"target_size": schema.Int64Attribute{
							Computed:    true,
							Description: "The target parallelism of a pool backed by a pool provider; null for regular pools.",
						},
						"scope": schema.StringAttribute{
							Computed:    true,
							Description: "The ID of the scope (host) the pool belongs to.",
						},
						"properties": schema.MapAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "The server-managed property bag of the pool (the properties asked for with the `properties` filter).",
						},
					},
				},
			},
		},
	}
}

func (d *AgentPoolsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *AgentPoolsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model agentPoolsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	agentPools, err := d.listPools(ctx, model, &resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error reading agent pools",
			fmt.Sprintf("finding agent pools. Error: %v", err))
		return
	}
	if resp.Diagnostics.HasError() {
		return
	}
	log.Printf("[TRACE] plugin.terraform-provider-betterado: Read [%d] agent pools from current organization", len(agentPools))

	items, diags := flattenAgentPoolReferencesFramework(&agentPools)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(time.Now().UTC().String())
	model.AgentPools = items

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// listPools runs the call the filters select: the by-ids call when ids is set,
// the (filtered) list call otherwise.
func (d *AgentPoolsDataSource) listPools(ctx context.Context, model agentPoolsDataModel, diags *diag.Diagnostics) ([]taskagent.TaskAgentPool, error) {
	var actionFilter *taskagent.TaskAgentPoolActionFilter
	if !model.ActionFilter.IsNull() && !model.ActionFilter.IsUnknown() {
		v := taskagent.TaskAgentPoolActionFilter(model.ActionFilter.ValueString())
		actionFilter = &v
	}

	if !model.IDs.IsNull() && !model.IDs.IsUnknown() {
		var ids []int64
		diags.Append(model.IDs.ElementsAs(ctx, &ids, false)...)
		if diags.HasError() {
			return nil, nil
		}
		poolIDs := make([]int, 0, len(ids))
		for _, id := range ids {
			poolIDs = append(poolIDs, int(id))
		}
		pools, err := d.client.TaskAgentClient.GetAgentPoolsByIds(d.client.Ctx, taskagent.GetAgentPoolsByIdsArgs{
			PoolIds:      &poolIDs,
			ActionFilter: actionFilter,
		})
		if err != nil {
			return nil, err
		}
		return d.fillAutoSize(derefAgentPools(pools))
	}

	args := taskagent.GetAgentPoolsArgs{ActionFilter: actionFilter}
	if !model.Name.IsNull() && !model.Name.IsUnknown() {
		args.PoolName = converter.String(model.Name.ValueString())
	}
	if !model.PoolType.IsNull() && !model.PoolType.IsUnknown() {
		poolType := taskagent.TaskAgentPoolType(strings.ToLower(model.PoolType.ValueString()))
		args.PoolType = &poolType
	}
	if !model.Properties.IsNull() && !model.Properties.IsUnknown() {
		var names []string
		diags.Append(model.Properties.ElementsAs(ctx, &names, false)...)
		if diags.HasError() {
			return nil, nil
		}
		args.Properties = &names
	}
	pools, err := d.client.TaskAgentClient.GetAgentPools(d.client.Ctx, args)
	if err != nil {
		return nil, err
	}
	return derefAgentPools(pools), nil
}

// fillAutoSize completes the autoSize the by-ids call never returns (like the
// single-pool GET, only the pool list reports it) from one unfiltered list call,
// made only when a pool lacks it. A pool the list does not know keeps it null.
func (d *AgentPoolsDataSource) fillAutoSize(pools []taskagent.TaskAgentPool) ([]taskagent.TaskAgentPool, error) {
	missing := false
	for _, p := range pools {
		if p.AutoSize == nil {
			missing = true
			break
		}
	}
	if !missing {
		return pools, nil
	}
	listed, err := d.client.TaskAgentClient.GetAgentPools(d.client.Ctx, taskagent.GetAgentPoolsArgs{})
	if err != nil {
		return nil, fmt.Errorf("looking up the auto size of the pools: %w", err)
	}
	autoSizeByID := map[int]*bool{}
	for _, p := range derefAgentPools(listed) {
		if p.Id != nil && p.AutoSize != nil {
			autoSizeByID[*p.Id] = p.AutoSize
		}
	}
	out := make([]taskagent.TaskAgentPool, len(pools))
	for i, p := range pools {
		if p.AutoSize == nil && p.Id != nil {
			p.AutoSize = autoSizeByID[*p.Id]
		}
		out[i] = p
	}
	return out, nil
}

func derefAgentPools(pools *[]taskagent.TaskAgentPool) []taskagent.TaskAgentPool {
	if pools == nil {
		return []taskagent.TaskAgentPool{}
	}
	return *pools
}

func flattenAgentPoolReferencesFramework(input *[]taskagent.TaskAgentPool) ([]agentPoolItemModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	if input == nil {
		return []agentPoolItemModel{}, diags
	}

	results := make([]agentPoolItemModel, 0, len(*input))
	for i := range *input {
		element := &(*input)[i]
		item := agentPoolItemModel{
			ID:            types.Int64Null(),
			Name:          stringPtr(element.Name),
			PoolType:      types.StringNull(),
			AutoProvision: boolPtr(element.AutoProvision),
			AutoUpdate:    boolPtr(element.AutoUpdate),
		}
		if element.Id != nil {
			item.ID = types.Int64Value(int64(*element.Id))
		}
		if element.PoolType != nil {
			item.PoolType = types.StringValue(string(*element.PoolType))
		}

		computed, d := flattenAgentPoolComputed(element)
		diags.Append(d...)
		item.AgentCloudID = computed.AgentCloudID
		item.AutoSize = computed.AutoSize
		item.Options = computed.Options
		item.Owner = computed.Owner
		item.CreatedBy = computed.CreatedBy
		item.CreatedOn = computed.CreatedOn
		item.IsHosted = computed.IsHosted
		item.IsLegacy = computed.IsLegacy
		item.Size = computed.Size
		item.TargetSize = computed.TargetSize
		item.Scope = computed.Scope
		item.Properties = computed.Properties

		results = append(results, item)
	}
	return results, diags
}
