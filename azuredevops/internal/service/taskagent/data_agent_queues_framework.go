package taskagent

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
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
)

// Ensure interface compliance.
var (
	_ datasource.DataSource                     = (*AgentQueuesDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*AgentQueuesDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*AgentQueuesDataSource)(nil)
)

// AgentQueuesDataSource is the terraform-plugin-framework data source for
// betterado_agent_queues: the queues of one project, optionally narrowed by
// queue ids, queue names, pool ids and the caller's permissions.
type AgentQueuesDataSource struct {
	client *client.AggregatedClient
}

// NewAgentQueuesDataSource returns a new framework data source for betterado_agent_queues.
func NewAgentQueuesDataSource() datasource.DataSource {
	return &AgentQueuesDataSource{}
}

// agentQueuesDataModel is the tfsdk model for the data source.
type agentQueuesDataModel struct {
	ID           types.String           `tfsdk:"id"`
	ProjectID    types.String           `tfsdk:"project_id"`
	QueueIDs     types.Set              `tfsdk:"queue_ids"`
	QueueNames   types.Set              `tfsdk:"queue_names"`
	PoolIDs      types.Set              `tfsdk:"pool_ids"`
	ActionFilter types.String           `tfsdk:"action_filter"`
	Queues       []agentQueuesItemModel `tfsdk:"queues"`
}

// agentQueuesItemModel is the model of one queue in the list.
type agentQueuesItemModel struct {
	ID           types.Int64  `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	ProjectID    types.String `tfsdk:"project_id"`
	AgentPoolID  types.Int64  `tfsdk:"agent_pool_id"`
	PoolName     types.String `tfsdk:"pool_name"`
	PoolIsHosted types.Bool   `tfsdk:"pool_is_hosted"`
	PoolIsLegacy types.Bool   `tfsdk:"pool_is_legacy"`
	PoolType     types.String `tfsdk:"pool_type"`
	PoolOptions  types.String `tfsdk:"pool_options"`
	PoolScope    types.String `tfsdk:"pool_scope"`
	PoolSize     types.Int64  `tfsdk:"pool_size"`
}

// agentQueuesActionFilters are the values the API documents for TaskAgentQueueActionFilter.
func agentQueuesActionFilters() []string {
	return []string{
		string(taskagent.TaskAgentQueueActionFilterValues.None),
		string(taskagent.TaskAgentQueueActionFilterValues.Manage),
		string(taskagent.TaskAgentQueueActionFilterValues.Use),
	}
}

// ConfigValidators: the service answers "Multiple actions were found that match the
// request" when more than one of the list filters is sent, so at most one may be set.
func (d *AgentQueuesDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.Conflicting(
			path.MatchRoot("queue_ids"),
			path.MatchRoot("queue_names"),
			path.MatchRoot("pool_ids"),
		),
	}
}

func (d *AgentQueuesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_agent_queues"
}

func (d *AgentQueuesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the Azure DevOps agent queues of a project. " +
			"At most one of queue_ids, queue_names and pool_ids may be set.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the data source (the project ID).",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project whose agent queues are listed.",
			},
			"queue_ids": schema.SetAttribute{
				Optional:    true,
				ElementType: types.Int64Type,
				Description: "Only return the queues with these IDs. Conflicts with queue_names and pool_ids.",
				Validators:  []validator.Set{setvalidator.SizeAtLeast(1)},
			},
			"queue_names": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Only return the queues with these names. Conflicts with queue_ids and pool_ids.",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(
						stringvalidator.LengthAtLeast(1),
						agentQueuesNoCommaValidator{},
					),
				},
			},
			"pool_ids": schema.SetAttribute{
				Optional:    true,
				ElementType: types.Int64Type,
				Description: "Only return the queues that point at these agent pools. Conflicts with queue_ids and queue_names.",
				Validators:  []validator.Set{setvalidator.SizeAtLeast(1)},
			},
			"action_filter": schema.StringAttribute{
				Optional:    true,
				Description: "Only return the queues the calling identity may use or manage: none, manage or use.",
				Validators:  []validator.String{stringvalidator.OneOf(agentQueuesActionFilters()...)},
			},
			"queues": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The agent queues found, ordered by ID.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":             schema.Int64Attribute{Computed: true, Description: "The ID of the agent queue."},
						"name":           schema.StringAttribute{Computed: true, Description: "The name of the agent queue."},
						"project_id":     schema.StringAttribute{Computed: true, Description: "The ID of the project the queue belongs to."},
						"agent_pool_id":  schema.Int64Attribute{Computed: true, Description: "The ID of the underlying agent pool."},
						"pool_name":      schema.StringAttribute{Computed: true, Description: "The name of the underlying agent pool."},
						"pool_is_hosted": schema.BoolAttribute{Computed: true, Description: "Whether the underlying agent pool is managed by the service (Microsoft-hosted)."},
						"pool_is_legacy": schema.BoolAttribute{Computed: true, Description: "Whether the underlying agent pool is a legacy pool."},
						"pool_type":      schema.StringAttribute{Computed: true, Description: "The type of the underlying agent pool (automation or deployment)."},
						"pool_options":   schema.StringAttribute{Computed: true, Description: "Additional settings of the underlying agent pool."},
						"pool_scope":     schema.StringAttribute{Computed: true, Description: "The scope (organization or project id) the underlying agent pool belongs to."},
						"pool_size":      schema.Int64Attribute{Computed: true, Description: "The current number of agents in the underlying agent pool."},
					},
				},
			},
		},
	}
}

func (d *AgentQueuesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *AgentQueuesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model agentQueuesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	queues, diags := d.listQueues(ctx, model)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(model.ProjectID.ValueString())
	model.Queues = flattenAgentQueuesItems(queues)

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// listQueues sends the one list call that matches the configured filter.
func (d *AgentQueuesDataSource) listQueues(ctx context.Context, model agentQueuesDataModel) (*[]taskagent.TaskAgentQueue, diag.Diagnostics) {
	var diags diag.Diagnostics

	projectID := model.ProjectID.ValueString()
	var actionFilter *taskagent.TaskAgentQueueActionFilter
	if !model.ActionFilter.IsNull() && !model.ActionFilter.IsUnknown() {
		f := taskagent.TaskAgentQueueActionFilter(model.ActionFilter.ValueString())
		actionFilter = &f
	}

	var (
		queues *[]taskagent.TaskAgentQueue
		err    error
	)
	switch {
	case agentQueuesSetIsConfigured(model.QueueIDs):
		var ids []int64
		diags.Append(model.QueueIDs.ElementsAs(ctx, &ids, false)...)
		if diags.HasError() {
			return nil, diags
		}
		queueIDs := agentQueuesInts(ids)
		queues, err = d.client.TaskAgentClient.GetAgentQueuesByIds(d.client.Ctx, taskagent.GetAgentQueuesByIdsArgs{
			Project: &projectID, QueueIds: &queueIDs, ActionFilter: actionFilter,
		})
	case agentQueuesSetIsConfigured(model.QueueNames):
		var names []string
		diags.Append(model.QueueNames.ElementsAs(ctx, &names, false)...)
		if diags.HasError() {
			return nil, diags
		}
		sort.Strings(names)
		queues, err = d.client.TaskAgentClient.GetAgentQueuesByNames(d.client.Ctx, taskagent.GetAgentQueuesByNamesArgs{
			Project: &projectID, QueueNames: &names, ActionFilter: actionFilter,
		})
	case agentQueuesSetIsConfigured(model.PoolIDs):
		var ids []int64
		diags.Append(model.PoolIDs.ElementsAs(ctx, &ids, false)...)
		if diags.HasError() {
			return nil, diags
		}
		poolIDs := agentQueuesInts(ids)
		queues, err = d.client.TaskAgentClient.GetAgentQueuesForPools(d.client.Ctx, taskagent.GetAgentQueuesForPoolsArgs{
			Project: &projectID, PoolIds: &poolIDs, ActionFilter: actionFilter,
		})
	default:
		queues, err = d.client.TaskAgentClient.GetAgentQueues(d.client.Ctx, taskagent.GetAgentQueuesArgs{
			Project: &projectID, ActionFilter: actionFilter,
		})
	}
	if err != nil {
		diags.AddError("Error reading agent queues",
			fmt.Sprintf("listing the agent queues of project %s: %v", projectID, err))
		return nil, diags
	}
	return queues, diags
}

func agentQueuesSetIsConfigured(s types.Set) bool {
	return !s.IsNull() && !s.IsUnknown()
}

// agentQueuesInts converts the set elements to the int slice the SDK wants, sorted
// so the request is the same on every plan.
func agentQueuesInts(in []int64) []int {
	out := make([]int, 0, len(in))
	for _, v := range in {
		out = append(out, int(v))
	}
	sort.Ints(out)
	return out
}

// flattenAgentQueuesItems converts the service answer to the list model, ordered by id.
func flattenAgentQueuesItems(input *[]taskagent.TaskAgentQueue) []agentQueuesItemModel {
	if input == nil {
		return []agentQueuesItemModel{}
	}
	results := make([]agentQueuesItemModel, 0, len(*input))
	for _, q := range *input {
		item := agentQueuesItemModel{
			ID:        types.Int64Null(),
			Name:      types.StringNull(),
			ProjectID: types.StringNull(),
		}
		if q.Id != nil {
			item.ID = types.Int64Value(int64(*q.Id))
		}
		if q.Name != nil {
			item.Name = types.StringValue(*q.Name)
		}
		if q.ProjectId != nil {
			item.ProjectID = types.StringValue(q.ProjectId.String())
		}
		pool := flattenQueuePool(q.Pool)
		item.AgentPoolID = pool.ID
		item.PoolName = pool.Name
		item.PoolIsHosted = pool.IsHosted
		item.PoolIsLegacy = pool.IsLegacy
		item.PoolType = pool.PoolType
		item.PoolOptions = pool.Options
		item.PoolScope = pool.Scope
		item.PoolSize = pool.Size
		results = append(results, item)
	}
	sort.SliceStable(results, func(i, j int) bool {
		return results[i].ID.ValueInt64() < results[j].ID.ValueInt64()
	})
	return results
}

// agentQueuesNoCommaValidator rejects a queue name containing a comma: the service
// takes the names as one comma separated query value, so such a name could never match.
type agentQueuesNoCommaValidator struct{}

func (agentQueuesNoCommaValidator) Description(_ context.Context) string {
	return "must not contain a comma"
}

func (v agentQueuesNoCommaValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (agentQueuesNoCommaValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if strings.Contains(req.ConfigValue.ValueString(), ",") {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid queue name",
			fmt.Sprintf("queue name %q contains a comma; the service lists queues by a comma separated name list", req.ConfigValue.ValueString()))
	}
}
