package taskagent

import (
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
)

// agentsRequestAttrTypes is the shape of assigned_request and
// last_completed_request: the identifying subset of a job request.
var agentsRequestAttrTypes = map[string]attr.Type{
	"request_id":      types.Int64Type,
	"job_name":        types.StringType,
	"job_id":          types.StringType,
	"plan_id":         types.StringType,
	"plan_type":       types.StringType,
	"result":          types.StringType,
	"status_message":  types.StringType,
	"definition_name": types.StringType,
	"owner_name":      types.StringType,
	"queue_time":      types.StringType,
	"assign_time":     types.StringType,
	"receive_time":    types.StringType,
	"finish_time":     types.StringType,
}

// agentsItemAttrTypes is the shape of one entry of the agents list.
var agentsItemAttrTypes = map[string]attr.Type{
	"id":                     types.Int64Type,
	"name":                   types.StringType,
	"version":                types.StringType,
	"os_description":         types.StringType,
	"enabled":                types.BoolType,
	"status":                 types.StringType,
	"provisioning_state":     types.StringType,
	"access_point":           types.StringType,
	"max_parallelism":        types.Int64Type,
	"created_on":             types.StringType,
	"status_changed_on":      types.StringType,
	"system_capabilities":    types.MapType{ElemType: types.StringType},
	"user_capabilities":      types.MapType{ElemType: types.StringType},
	"properties":             types.MapType{ElemType: types.StringType},
	"assigned_request":       types.ObjectType{AttrTypes: agentsRequestAttrTypes},
	"last_completed_request": types.ObjectType{AttrTypes: agentsRequestAttrTypes},
}

func agentsItemObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: agentsItemAttrTypes}
}

func agentsRequestSchemaAttributes(what string) map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"request_id":      schema.Int64Attribute{Computed: true, Description: "The ID of the " + what + "."},
		"job_name":        schema.StringAttribute{Computed: true, Description: "The name of the job."},
		"job_id":          schema.StringAttribute{Computed: true, Description: "The ID of the job."},
		"plan_id":         schema.StringAttribute{Computed: true, Description: "The ID of the orchestration plan."},
		"plan_type":       schema.StringAttribute{Computed: true, Description: "The type of the orchestration plan."},
		"result":          schema.StringAttribute{Computed: true, Description: "The result of the request, once finished."},
		"status_message":  schema.StringAttribute{Computed: true, Description: "The status message of the request."},
		"definition_name": schema.StringAttribute{Computed: true, Description: "The name of the pipeline definition that queued the request."},
		"owner_name":      schema.StringAttribute{Computed: true, Description: "The name of the pipeline run that queued the request."},
		"queue_time":      schema.StringAttribute{Computed: true, Description: "When the request was queued (RFC 3339)."},
		"assign_time":     schema.StringAttribute{Computed: true, Description: "When the request was assigned to the agent (RFC 3339)."},
		"receive_time":    schema.StringAttribute{Computed: true, Description: "When the agent received the request (RFC 3339)."},
		"finish_time":     schema.StringAttribute{Computed: true, Description: "When the request finished (RFC 3339)."},
	}
}

func agentsItemSchemaAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":                 schema.Int64Attribute{Computed: true, Description: "The ID of the agent."},
		"name":               schema.StringAttribute{Computed: true, Description: "The name of the agent."},
		"version":            schema.StringAttribute{Computed: true, Description: "The agent software version."},
		"os_description":     schema.StringAttribute{Computed: true, Description: "The operating system of the agent host."},
		"enabled":            schema.BoolAttribute{Computed: true, Description: "Whether the agent runs jobs."},
		"status":             schema.StringAttribute{Computed: true, Description: "Whether the agent is online or offline."},
		"provisioning_state": schema.StringAttribute{Computed: true, Description: "The provisioning state of the agent."},
		"access_point":       schema.StringAttribute{Computed: true, Description: "The access point of the agent."},
		"max_parallelism":    schema.Int64Attribute{Computed: true, Description: "The maximum job parallelism of the agent."},
		"created_on":         schema.StringAttribute{Computed: true, Description: "When the agent was registered (RFC 3339)."},
		"status_changed_on":  schema.StringAttribute{Computed: true, Description: "When the agent last changed between online and offline (RFC 3339)."},
		"system_capabilities": schema.MapAttribute{
			Computed: true, ElementType: types.StringType,
			Description: "System capabilities of the agent host; set when `include_capabilities` is true (the service also returns them when `demands` is set).",
		},
		"user_capabilities": schema.MapAttribute{
			Computed: true, ElementType: types.StringType,
			Description: "User capabilities of the agent; set when `include_capabilities` is true (the service also returns them when `demands` is set).",
		},
		"properties": schema.MapAttribute{
			Computed: true, ElementType: types.StringType,
			Description: "Custom agent properties selected by `property_filters`.",
		},
		"assigned_request": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "The job request the agent is running; set only when `include_assigned_request` is true and the agent is busy.",
			Attributes:  agentsRequestSchemaAttributes("assigned request"),
		},
		"last_completed_request": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "The job request the agent completed most recently; set only when `include_last_completed_request` is true.",
			Attributes:  agentsRequestSchemaAttributes("last completed request"),
		},
	}
}

func agentsTimeString(t *azuredevops.Time) types.String {
	if t == nil {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339))
}

func agentsCapabilities(in *map[string]string) (types.Map, diag.Diagnostics) {
	if in == nil {
		return types.MapNull(types.StringType), nil
	}
	values := make(map[string]attr.Value, len(*in))
	for k, v := range *in {
		values[k] = types.StringValue(v)
	}
	return types.MapValue(types.StringType, values)
}

func flattenAgentsRequest(in *taskagent.TaskAgentJobRequest) (types.Object, diag.Diagnostics) {
	if in == nil {
		return types.ObjectNull(agentsRequestAttrTypes), nil
	}
	requestID := types.Int64Null()
	if in.RequestId != nil {
		requestID = types.Int64Value(int64(*in.RequestId))
	}
	result := types.StringNull()
	if in.Result != nil {
		result = types.StringValue(string(*in.Result))
	}
	definitionName, ownerName := types.StringNull(), types.StringNull()
	if in.Definition != nil {
		definitionName = stringPtr(in.Definition.Name)
	}
	if in.Owner != nil {
		ownerName = stringPtr(in.Owner.Name)
	}
	jobID, planID := types.StringNull(), types.StringNull()
	if in.JobId != nil {
		jobID = types.StringValue(in.JobId.String())
	}
	if in.PlanId != nil {
		planID = types.StringValue(in.PlanId.String())
	}
	return types.ObjectValue(agentsRequestAttrTypes, map[string]attr.Value{
		"request_id":      requestID,
		"job_name":        stringPtr(in.JobName),
		"job_id":          jobID,
		"plan_id":         planID,
		"plan_type":       stringPtr(in.PlanType),
		"result":          result,
		"status_message":  stringPtr(in.StatusMessage),
		"definition_name": definitionName,
		"owner_name":      ownerName,
		"queue_time":      agentsTimeString(in.QueueTime),
		"assign_time":     agentsTimeString(in.AssignTime),
		"receive_time":    agentsTimeString(in.ReceiveTime),
		"finish_time":     agentsTimeString(in.FinishTime),
	})
}

func flattenAgentsItem(in taskagent.TaskAgent) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	status := types.StringNull()
	if in.Status != nil {
		status = types.StringValue(string(*in.Status))
	}
	sys, d := agentsCapabilities(in.SystemCapabilities)
	diags.Append(d...)
	usr, d := agentsCapabilities(in.UserCapabilities)
	diags.Append(d...)
	props := types.MapNull(types.StringType)
	if in.Properties != nil {
		props, d = flattenAgentPoolProperties(in.Properties)
		diags.Append(d...)
	}
	assigned, d := flattenAgentsRequest(in.AssignedRequest)
	diags.Append(d...)
	last, d := flattenAgentsRequest(in.LastCompletedRequest)
	diags.Append(d...)
	if diags.HasError() {
		return types.ObjectNull(agentsItemAttrTypes), diags
	}

	obj, d := types.ObjectValue(agentsItemAttrTypes, map[string]attr.Value{
		"id":                     int64Ptr(in.Id),
		"name":                   stringPtr(in.Name),
		"version":                stringPtr(in.Version),
		"os_description":         stringPtr(in.OsDescription),
		"enabled":                boolPtr(in.Enabled),
		"status":                 status,
		"provisioning_state":     stringPtr(in.ProvisioningState),
		"access_point":           stringPtr(in.AccessPoint),
		"max_parallelism":        int64Ptr(in.MaxParallelism),
		"created_on":             agentsTimeString(in.CreatedOn),
		"status_changed_on":      agentsTimeString(in.StatusChangedOn),
		"system_capabilities":    sys,
		"user_capabilities":      usr,
		"properties":             props,
		"assigned_request":       assigned,
		"last_completed_request": last,
	})
	diags.Append(d...)
	return obj, diags
}

// flattenAgentsList converts the API list, preserving its order. A nil list
// (the service returned nothing) yields an empty list, never null.
func flattenAgentsList(in *[]taskagent.TaskAgent) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	var agents []taskagent.TaskAgent
	if in != nil {
		agents = *in
	}
	items := make([]attr.Value, 0, len(agents))
	for _, agent := range agents {
		item, d := flattenAgentsItem(agent)
		diags.Append(d...)
		if diags.HasError() {
			return types.ListNull(agentsItemObjectType()), diags
		}
		items = append(items, item)
	}
	list, d := types.ListValue(agentsItemObjectType(), items)
	diags.Append(d...)
	return list, diags
}
