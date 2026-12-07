package taskagent

import (
	"context"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/taskagentusage"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource              = (*ResourceUsageDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ResourceUsageDataSource)(nil)
)

// ResourceUsageDataSource is the terraform-plugin-framework data source for
// betterado_resource_usage.
type ResourceUsageDataSource struct {
	client *client.AggregatedClient
}

// NewResourceUsageDataSource returns a new framework data source for betterado_resource_usage.
func NewResourceUsageDataSource() datasource.DataSource {
	return &ResourceUsageDataSource{}
}

// resourceUsageDataModel is the tfsdk model for the betterado_resource_usage data source.
type resourceUsageDataModel struct {
	ID                     types.String `tfsdk:"id"`
	ParallelismTag         types.String `tfsdk:"parallelism_tag"`
	PoolIsHosted           types.Bool   `tfsdk:"pool_is_hosted"`
	IncludeRunningRequests types.Bool   `tfsdk:"include_running_requests"`

	UsedCount       types.Int64                    `tfsdk:"used_count"`
	UsedMinutes     types.Int64                    `tfsdk:"used_minutes"`
	ResourceLimit   *resourceUsageLimitModel       `tfsdk:"resource_limit"`
	RunningRequests []resourceUsageRunningReqModel `tfsdk:"running_requests"`
}

// resourceUsageLimitModel is the resource limit the usage is measured against.
type resourceUsageLimitModel struct {
	HostID                    types.String `tfsdk:"host_id"`
	ParallelismTag            types.String `tfsdk:"parallelism_tag"`
	IsHosted                  types.Bool   `tfsdk:"is_hosted"`
	IsPremium                 types.Bool   `tfsdk:"is_premium"`
	TotalCount                types.Int64  `tfsdk:"total_count"`
	TotalMinutes              types.Int64  `tfsdk:"total_minutes"`
	FailedToReachAllProviders types.Bool   `tfsdk:"failed_to_reach_all_providers"`
	ResourceLimitsData        types.Map    `tfsdk:"resource_limits_data"`
}

// resourceUsageRunningReqModel is one job request that currently counts against the limit.
type resourceUsageRunningReqModel struct {
	RequestID              types.Int64  `tfsdk:"request_id"`
	JobID                  types.String `tfsdk:"job_id"`
	JobName                types.String `tfsdk:"job_name"`
	PlanID                 types.String `tfsdk:"plan_id"`
	PlanType               types.String `tfsdk:"plan_type"`
	PlanGroup              types.String `tfsdk:"plan_group"`
	OrchestrationID        types.String `tfsdk:"orchestration_id"`
	HostID                 types.String `tfsdk:"host_id"`
	ScopeID                types.String `tfsdk:"scope_id"`
	ServiceOwner           types.String `tfsdk:"service_owner"`
	PoolID                 types.Int64  `tfsdk:"pool_id"`
	QueueID                types.Int64  `tfsdk:"queue_id"`
	Priority               types.Int64  `tfsdk:"priority"`
	DefinitionID           types.Int64  `tfsdk:"definition_id"`
	DefinitionName         types.String `tfsdk:"definition_name"`
	OwnerID                types.Int64  `tfsdk:"owner_id"`
	OwnerName              types.String `tfsdk:"owner_name"`
	ReservedAgentID        types.Int64  `tfsdk:"reserved_agent_id"`
	ReservedAgentName      types.String `tfsdk:"reserved_agent_name"`
	QueueTime              types.String `tfsdk:"queue_time"`
	AssignTime             types.String `tfsdk:"assign_time"`
	ReceiveTime            types.String `tfsdk:"receive_time"`
	FinishTime             types.String `tfsdk:"finish_time"`
	LockedUntil            types.String `tfsdk:"locked_until"`
	Result                 types.String `tfsdk:"result"`
	StatusMessage          types.String `tfsdk:"status_message"`
	UserDelayed            types.Bool   `tfsdk:"user_delayed"`
	MatchesAllAgentsInPool types.Bool   `tfsdk:"matches_all_agents_in_pool"`
}

func (d *ResourceUsageDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_resource_usage"
}

func (d *ResourceUsageDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: description}
	}
	num := func(description string) schema.Int64Attribute {
		return schema.Int64Attribute{Computed: true, Description: description}
	}
	flag := func(description string) schema.BoolAttribute {
		return schema.BoolAttribute{Computed: true, Description: description}
	}
	resp.Schema = schema.Schema{
		Description: "Use this data source to read the pipeline parallelism usage of the organization: how many parallel jobs are in use against the limit.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the data source (the parallelism tag and pool kind asked for).",
			},
			"parallelism_tag": schema.StringAttribute{
				Optional:    true,
				Description: "The parallelism tag to measure, for example Private (self-hosted) or Public. Without it the service reports no resource limit.",
			},
			"pool_is_hosted": schema.BoolAttribute{
				Optional:    true,
				Description: "Whether to measure Microsoft-hosted pools (true) or self-hosted pools (false).",
			},
			"include_running_requests": schema.BoolAttribute{
				Optional:    true,
				Description: "Ask the service to include the job requests that are running now.",
			},
			"used_count": num("The number of parallel jobs in use."),
			"used_minutes": schema.Int64Attribute{
				Computed:    true,
				Description: "The minutes used; null when the service reports none.",
			},
			"resource_limit": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The limit the usage is measured against; null when no parallelism tag is given.",
				Attributes: map[string]schema.Attribute{
					"host_id":                       str("The ID of the organization the limit belongs to."),
					"parallelism_tag":               str("The parallelism tag of the limit."),
					"is_hosted":                     flag("Whether the limit is for Microsoft-hosted pools."),
					"is_premium":                    flag("Whether the limit is premium."),
					"total_count":                   num("The total number of parallel jobs allowed."),
					"total_minutes":                 num("The total number of minutes allowed."),
					"failed_to_reach_all_providers": flag("Whether the service could not reach every licence provider, so the limit may be incomplete."),
					"resource_limits_data": schema.MapAttribute{
						Computed:    true,
						ElementType: types.StringType,
						Description: "The counts the limit is made of (for example FreeCount and PurchasedCount).",
					},
				},
			},
			"running_requests": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The job requests that currently count against the limit, ordered by request id. Empty unless include_running_requests is true and jobs are running.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"request_id":                 num("The ID of the request."),
						"job_id":                     str("The ID of the job resulting from the request."),
						"job_name":                   str("The name of the job."),
						"plan_id":                    str("The ID of the orchestration plan."),
						"plan_type":                  str("The type of the orchestration plan."),
						"plan_group":                 str("The plan group."),
						"orchestration_id":           str("The orchestration ID."),
						"host_id":                    str("The ID of the organization that triggered the request."),
						"scope_id":                   str("The ID of the project the pipeline belongs to."),
						"service_owner":              str("The ID of the service that owns the request."),
						"pool_id":                    num("The ID of the pool the request targets."),
						"queue_id":                   num("The ID of the queue the request targets."),
						"priority":                   num("The priority of the request."),
						"definition_id":              num("The ID of the pipeline definition."),
						"definition_name":            str("The name of the pipeline definition."),
						"owner_id":                   num("The ID of the pipeline run."),
						"owner_name":                 str("The name of the pipeline run."),
						"reserved_agent_id":          num("The ID of the agent allocated to the request."),
						"reserved_agent_name":        str("The name of the agent allocated to the request."),
						"queue_time":                 str("When the request was queued (RFC 3339, UTC)."),
						"assign_time":                str("When the request was assigned (RFC 3339, UTC)."),
						"receive_time":               str("When an agent received the request (RFC 3339, UTC)."),
						"finish_time":                str("When the request finished (RFC 3339, UTC)."),
						"locked_until":               str("The deadline for the agent to renew the lock (RFC 3339, UTC)."),
						"result":                     str("The result of the request."),
						"status_message":             str("The status message of the request."),
						"user_delayed":               flag("Whether the user delayed the request."),
						"matches_all_agents_in_pool": flag("Whether the request matches every agent in the pool."),
					},
				},
			},
		},
	}
}

func (d *ResourceUsageDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *ResourceUsageDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model resourceUsageDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args := taskagentusage.GetResourceUsageArgs{}
	id := "resource-usage"
	if !model.ParallelismTag.IsNull() && !model.ParallelismTag.IsUnknown() {
		value := model.ParallelismTag.ValueString()
		args.ParallelismTag = &value
		id = fmt.Sprintf("%s/%s", id, value)
	}
	if !model.PoolIsHosted.IsNull() && !model.PoolIsHosted.IsUnknown() {
		value := model.PoolIsHosted.ValueBool()
		args.PoolIsHosted = &value
		id = fmt.Sprintf("%s/hosted=%t", id, value)
	}
	if !model.IncludeRunningRequests.IsNull() && !model.IncludeRunningRequests.IsUnknown() {
		value := model.IncludeRunningRequests.ValueBool()
		args.IncludeRunningRequests = &value
	}

	usage, err := d.client.TaskAgentUsageClient.GetResourceUsage(d.client.Ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error reading resource usage", fmt.Sprintf("reading the parallelism usage: %+v", err))
		return
	}
	if usage == nil {
		resp.Diagnostics.AddError("Error reading resource usage", "the service returned no usage")
		return
	}

	limit, diags := flattenResourceUsageLimit(ctx, usage.ResourceLimit)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(id)
	model.UsedCount = int64Ptr(usage.UsedCount)
	model.UsedMinutes = int64Ptr(usage.UsedMinutes)
	model.ResourceLimit = limit
	model.RunningRequests = flattenResourceUsageRequests(usage.RunningRequests)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// flattenResourceUsageLimit converts the resource limit; a missing one is null.
func flattenResourceUsageLimit(ctx context.Context, limit *taskagent.ResourceLimit) (*resourceUsageLimitModel, diag.Diagnostics) {
	if limit == nil {
		return nil, nil
	}
	data := map[string]string{}
	if limit.ResourceLimitsData != nil {
		data = *limit.ResourceLimitsData
	}
	dataMap, diags := types.MapValueFrom(ctx, types.StringType, data)
	out := &resourceUsageLimitModel{
		HostID:                    types.StringNull(),
		ParallelismTag:            stringPtr(limit.ParallelismTag),
		IsHosted:                  boolPtr(limit.IsHosted),
		IsPremium:                 boolPtr(limit.IsPremium),
		TotalCount:                int64Ptr(limit.TotalCount),
		TotalMinutes:              int64Ptr(limit.TotalMinutes),
		FailedToReachAllProviders: boolPtr(limit.FailedToReachAllProviders),
		ResourceLimitsData:        dataMap,
	}
	if limit.HostId != nil {
		out.HostID = types.StringValue(limit.HostId.String())
	}
	return out, diags
}

// flattenResourceUsageRequests converts the running requests, ordered by request id.
func flattenResourceUsageRequests(requests *[]taskagent.TaskAgentJobRequest) []resourceUsageRunningReqModel {
	if requests == nil {
		return []resourceUsageRunningReqModel{}
	}
	items := make([]resourceUsageRunningReqModel, 0, len(*requests))
	for _, request := range *requests {
		item := resourceUsageRunningReqModel{
			JobName:                stringPtr(request.JobName),
			PlanType:               stringPtr(request.PlanType),
			PlanGroup:              stringPtr(request.PlanGroup),
			OrchestrationID:        stringPtr(request.OrchestrationId),
			PoolID:                 int64Ptr(request.PoolId),
			QueueID:                int64Ptr(request.QueueId),
			Priority:               int64Ptr(request.Priority),
			StatusMessage:          stringPtr(request.StatusMessage),
			UserDelayed:            boolPtr(request.UserDelayed),
			MatchesAllAgentsInPool: boolPtr(request.MatchesAllAgentsInPool),
			QueueTime:              taskagentTimeOrNull(request.QueueTime),
			AssignTime:             taskagentTimeOrNull(request.AssignTime),
			ReceiveTime:            taskagentTimeOrNull(request.ReceiveTime),
			FinishTime:             taskagentTimeOrNull(request.FinishTime),
			LockedUntil:            taskagentTimeOrNull(request.LockedUntil),
			RequestID:              types.Int64Null(),
			JobID:                  types.StringNull(),
			PlanID:                 types.StringNull(),
			HostID:                 types.StringNull(),
			ScopeID:                types.StringNull(),
			ServiceOwner:           types.StringNull(),
			Result:                 types.StringNull(),
			DefinitionID:           types.Int64Null(),
			DefinitionName:         types.StringNull(),
			OwnerID:                types.Int64Null(),
			OwnerName:              types.StringNull(),
			ReservedAgentID:        types.Int64Null(),
			ReservedAgentName:      types.StringNull(),
		}
		if request.RequestId != nil {
			item.RequestID = types.Int64Value(int64(*request.RequestId))
		}
		if request.JobId != nil {
			item.JobID = types.StringValue(request.JobId.String())
		}
		if request.PlanId != nil {
			item.PlanID = types.StringValue(request.PlanId.String())
		}
		if request.HostId != nil {
			item.HostID = types.StringValue(request.HostId.String())
		}
		if request.ScopeId != nil {
			item.ScopeID = types.StringValue(request.ScopeId.String())
		}
		if request.ServiceOwner != nil {
			item.ServiceOwner = types.StringValue(request.ServiceOwner.String())
		}
		if request.Result != nil {
			item.Result = types.StringValue(string(*request.Result))
		}
		if request.Definition != nil {
			item.DefinitionID = int64Ptr(request.Definition.Id)
			item.DefinitionName = stringPtr(request.Definition.Name)
		}
		if request.Owner != nil {
			item.OwnerID = int64Ptr(request.Owner.Id)
			item.OwnerName = stringPtr(request.Owner.Name)
		}
		if request.ReservedAgent != nil {
			item.ReservedAgentID = int64Ptr(request.ReservedAgent.Id)
			item.ReservedAgentName = stringPtr(request.ReservedAgent.Name)
		}
		items = append(items, item)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].RequestID.ValueInt64() < items[j].RequestID.ValueInt64() })
	return items
}
