package release

// resource_release_definition_stage_ext_framework.go — validators, computed attributes and the
// process parameter data source bindings of the stages of betterado_release_definition: the
// value sets the service accepts for the stage's enumerations and bounded numbers, the
// references the service computes (the stage's current release, its deploy step, the condition
// evaluation result, the definition of an environment trigger) and the data source bindings of a
// stage's process parameters.

import (
	"context"
	"fmt"
	"regexp"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/distributedtaskcommon"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// The value sets the service accepts, as the release API names them. The service matches them
// exactly: it drops the unknown phase types of a save, rejects an unknown e-mail notification type
// and silently replaces an unknown approval execution order or parallel execution type.
var (
	releaseDefinitionConditionTypes           = []string{"undefined", "event", "environmentState", "artifact"}
	releaseDefinitionPhaseTypes               = []string{releaseDefinitionPhaseTypeAgent, releaseDefinitionPhaseTypeServer, releaseDefinitionPhaseTypeMachineGroup, "deploymentGates"}
	releaseDefinitionParallelExecutionTypes   = []string{"none", "multiConfiguration", "multiMachine"}
	releaseDefinitionEmailNotificationTypes   = []string{"OnlyOnFailure", "Always", "Never"}
	releaseDefinitionEnvironmentTriggerTypes  = []string{"", "undefined", "deploymentGroupRedeploy", "rollbackRedeploy"}
	releaseDefinitionApprovalExecutionOrders  = []string{"beforeGates", "afterSuccessfulGates", "afterGatesAlways"}
	releaseDefinitionTaskIDPattern            = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	releaseDefinitionQueueDepthCounts         = []int64{0, 1}
	releaseDefinitionApprovalTimeoutMaxMinute = int64(525600)
)

// The bounds of a schedule: the bitmask of the seven days, the hours of a day, the minutes of an hour.
const (
	releaseDefinitionScheduleDaysMax    = int64(127)
	releaseDefinitionScheduleHoursMax   = int64(23)
	releaseDefinitionScheduleMinutesMax = int64(59)
)

// releaseDefinitionOneOfValidator is stringvalidator.OneOf with the value set named in its message.
func releaseDefinitionOneOfValidator(values []string) []validator.String {
	return []validator.String{stringvalidator.OneOf(values...)}
}

// releaseDefinitionTaskIDValidators requires a task id to be a UUID: the write path drops an id it cannot parse,
// which would send a task without one.
func releaseDefinitionTaskIDValidators() []validator.String {
	return []validator.String{stringvalidator.RegexMatches(releaseDefinitionTaskIDPattern, "must be a UUID")}
}

// releaseDefinitionQueueDepthValidators limits execution_policy.queue_depth_count to the values the service
// accepts (0 queues every release, 1 keeps only the latest).
func releaseDefinitionQueueDepthValidators() []validator.Int64 {
	return []validator.Int64{int64validator.OneOf(releaseDefinitionQueueDepthCounts...)}
}

// releaseDefinitionApprovalTimeoutValidators limits approval_options.timeout_in_minutes to the range the service
// accepts (0 to 365 days).
func releaseDefinitionApprovalTimeoutValidators() []validator.Int64 {
	return []validator.Int64{int64validator.Between(0, releaseDefinitionApprovalTimeoutMaxMinute)}
}

// releaseDefinitionStageNameValidators requires a stage to be named: the service rejects an empty name.
func releaseDefinitionStageNameValidators() []validator.String {
	return []validator.String{stringvalidator.LengthAtLeast(1)}
}

// releaseDefinitionStageRankValidators requires the rank of a stage to be 1 or more: the ranks are 1-based.
func releaseDefinitionStageRankValidators() []validator.Int64 {
	return []validator.Int64{int64validator.AtLeast(1)}
}

// releaseDefinitionScheduleDaysValidators limits days_to_release of a release trigger schedule to the bitmask of the
// seven days (Monday is 1, Sunday is 64, all days are 127).
func releaseDefinitionScheduleDaysValidators() []validator.Int64 {
	return []validator.Int64{int64validator.Between(0, releaseDefinitionScheduleDaysMax)}
}

// releaseDefinitionStageScheduleDaysValidators limits days_to_release of a stage schedule to the bitmask of the seven
// days, without 0: the service reads a stage schedule that has no day back as one that has every day, so a 0 could never
// be read back as written.
func releaseDefinitionStageScheduleDaysValidators() []validator.Int64 {
	return []validator.Int64{int64validator.Between(1, releaseDefinitionScheduleDaysMax)}
}

// releaseDefinitionScheduleHoursValidators limits start_hours to the hours of a day.
func releaseDefinitionScheduleHoursValidators() []validator.Int64 {
	return []validator.Int64{int64validator.Between(0, releaseDefinitionScheduleHoursMax)}
}

// releaseDefinitionScheduleMinutesValidators limits start_minutes to the minutes of an hour.
func releaseDefinitionScheduleMinutesValidators() []validator.Int64 {
	return []validator.Int64{int64validator.Between(0, releaseDefinitionScheduleMinutesMax)}
}

// releaseDefinitionApproverNameAttribute is a name of an approver identity that the service computes.
func releaseDefinitionApproverNameAttribute(description string) schema.Attribute {
	return schema.StringAttribute{
		Computed:            true,
		MarkdownDescription: description + " Null for an automated approval step, which has no identity.",
	}
}

// releaseDefinitionApproverNotificationAttribute is the is_notification_on flag of an approval step.
func releaseDefinitionApproverNotificationAttribute() schema.Attribute {
	return schema.BoolAttribute{
		Optional:            true,
		Computed:            true,
		Default:             staticBool(false),
		MarkdownDescription: "Whether the approval notification is set for this approver (the service's isNotificationOn flag).",
	}
}

// releaseDefinitionApprovalStepIDAttribute is the step_id of an approval step: the id the service gives the step.
func releaseDefinitionApprovalStepIDAttribute() schema.Attribute {
	return schema.Int64Attribute{
		Computed: true,
		MarkdownDescription: "Id the service assigns to the approval step. Read-only: the service may assign a new one whenever the " +
			"definition is saved, so a plan shows it as known after apply whenever the stage changes.",
	}
}

// releaseDefinitionGatesStepIDAttribute is the id of a pre or post deployment gates step.
func releaseDefinitionGatesStepIDAttribute() schema.Attribute {
	return schema.Int64Attribute{
		Computed: true,
		MarkdownDescription: "Id the service assigns to the gates step. Read-only: the service may assign a new one whenever the " +
			"definition is saved, so a plan shows it as known after apply whenever the stage changes.",
	}
}

// releaseDefinitionGateGeneratedAttribute is the is_generated flag of a gate.
func releaseDefinitionGateGeneratedAttribute() schema.Attribute {
	return schema.BoolAttribute{
		Computed: true,
		MarkdownDescription: "Whether the service generated the gate (an injected check) rather than the definition authoring it. " +
			"Read-only; false for a gate written through Terraform.",
	}
}

// releaseDefinitionConditionResultAttribute is stages[].condition[].result.
func releaseDefinitionConditionResultAttribute() schema.Attribute {
	return schema.BoolAttribute{
		Computed: true,
		MarkdownDescription: "The evaluation result the service reports for the condition. The service sends none for a condition of a " +
			"definition, so this is null unless it reports one.",
	}
}

// releaseDefinitionStageCurrentReleaseAttribute is stages[].current_release_id.
func releaseDefinitionStageCurrentReleaseAttribute() schema.Attribute {
	return schema.Int64Attribute{
		Computed: true,
		MarkdownDescription: "Id of the release currently deployed to the stage. Null while no release has been deployed to it. " +
			"Changes with every deployment, so a plan shows it as known after apply whenever the stage changes.",
	}
}

// releaseDefinitionStageDeployStepAttribute is stages[].deploy_step_id.
func releaseDefinitionStageDeployStepAttribute() schema.Attribute {
	return schema.Int64Attribute{
		Computed:            true,
		MarkdownDescription: "Id of the deploy step the service assigns to the stage.",
	}
}

// releaseDefinitionEnvironmentTriggerDefinitionAttribute is stages[].environment_trigger[].release_definition_id.
func releaseDefinitionEnvironmentTriggerDefinitionAttribute() schema.Attribute {
	return schema.Int64Attribute{
		Computed: true,
		MarkdownDescription: "Id of the release definition the trigger belongs to. The service always sets the id of this definition, " +
			"whatever a save sends, so it cannot be configured.",
	}
}

// releaseDefinitionDataSourceBindingModel maps one distributedtaskcommon.DataSourceBindingBase.
type releaseDefinitionDataSourceBindingModel struct {
	CallbackContextTemplate  types.String `tfsdk:"callback_context_template"`
	CallbackRequiredTemplate types.String `tfsdk:"callback_required_template"`
	DataSourceName           types.String `tfsdk:"data_source_name"`
	EndpointID               types.String `tfsdk:"endpoint_id"`
	EndpointURL              types.String `tfsdk:"endpoint_url"`
	Headers                  types.Map    `tfsdk:"headers"`
	InitialContextTemplate   types.String `tfsdk:"initial_context_template"`
	Parameters               types.Map    `tfsdk:"parameters"`
	RequestContent           types.String `tfsdk:"request_content"`
	RequestVerb              types.String `tfsdk:"request_verb"`
	ResultSelector           types.String `tfsdk:"result_selector"`
	ResultTemplate           types.String `tfsdk:"result_template"`
	Target                   types.String `tfsdk:"target"`
}

var releaseDefinitionDataSourceBindingAttrTypes = map[string]attr.Type{
	"callback_context_template":  types.StringType,
	"callback_required_template": types.StringType,
	"data_source_name":           types.StringType,
	"endpoint_id":                types.StringType,
	"endpoint_url":               types.StringType,
	"headers":                    types.MapType{ElemType: types.StringType},
	"initial_context_template":   types.StringType,
	"parameters":                 types.MapType{ElemType: types.StringType},
	"request_content":            types.StringType,
	"request_verb":               types.StringType,
	"result_selector":            types.StringType,
	"result_template":            types.StringType,
	"target":                     types.StringType,
}

// releaseDefinitionBindingString is an optional, non-empty binding string: the service omits a field it holds none
// for, so an empty string could not be read back.
func releaseDefinitionBindingString(description string) schema.Attribute {
	return schema.StringAttribute{
		Optional:            true,
		Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
		MarkdownDescription: description,
	}
}

// releaseDefinitionDataSourceBindingAttribute is stages[].process_parameters[].data_source_binding.
func releaseDefinitionDataSourceBindingAttribute() schema.Attribute {
	return schema.ListNestedAttribute{
		Optional:            true,
		Computed:            true,
		PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
		MarkdownDescription: "Data source bindings of the process parameters: the requests the service makes to fill the options of a parameter.",
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"data_source_name": schema.StringAttribute{
					Required:            true,
					Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
					MarkdownDescription: "Name of the data source.",
				},
				"endpoint_id":                releaseDefinitionBindingString("Id of the service endpoint the request is made through."),
				"endpoint_url":               releaseDefinitionBindingString("Url of the service endpoint the request is made to."),
				"callback_context_template":  releaseDefinitionBindingString("Pagination format the data source supports (continuation token or skip and top), as a template."),
				"callback_required_template": releaseDefinitionBindingString("Template that says whether subsequent calls are needed."),
				"initial_context_template":   releaseDefinitionBindingString("Template of the initial value of the query parameters."),
				"headers": schema.MapAttribute{
					Optional:    true,
					Sensitive:   true,
					ElementType: types.StringType,
					Validators:  []validator.Map{mapvalidator.SizeAtLeast(1)},
					MarkdownDescription: "Authorization headers of the request, keyed by header name. The service stores the values as given, " +
						"so a value is as sensitive as the credential it carries.",
				},
				"parameters": schema.MapAttribute{
					Optional:            true,
					ElementType:         types.StringType,
					Validators:          []validator.Map{mapvalidator.SizeAtLeast(1)},
					MarkdownDescription: "Parameters of the data source.",
				},
				"request_content": releaseDefinitionBindingString("Body of the http request."),
				"request_verb":    releaseDefinitionBindingString("Http verb of the request (GET, POST)."),
				"result_selector": releaseDefinitionBindingString("Selector that picks the result out of the response."),
				"result_template": releaseDefinitionBindingString("Template that shapes the result."),
				"target":          releaseDefinitionBindingString("Target of the data source."),
			},
		},
	}
}

// releaseDefinitionExpandDataSourceBindings converts the data_source_binding list to the API model. It returns nil
// when the list is unset or empty.
func releaseDefinitionExpandDataSourceBindings(ctx context.Context, list types.List) (*[]distributedtaskcommon.DataSourceBindingBase, error) {
	if list.IsNull() || list.IsUnknown() {
		return nil, nil
	}
	var models []releaseDefinitionDataSourceBindingModel
	if d := list.ElementsAs(ctx, &models, false); d.HasError() {
		return nil, fmt.Errorf("decoding data_source_binding: %s", d)
	}
	if len(models) == 0 {
		return nil, nil
	}
	bindings := make([]distributedtaskcommon.DataSourceBindingBase, 0, len(models))
	for _, m := range models {
		binding := distributedtaskcommon.DataSourceBindingBase{
			CallbackContextTemplate:  releaseDefinitionOptionalString(m.CallbackContextTemplate),
			CallbackRequiredTemplate: releaseDefinitionOptionalString(m.CallbackRequiredTemplate),
			DataSourceName:           releaseDefinitionOptionalString(m.DataSourceName),
			EndpointId:               releaseDefinitionOptionalString(m.EndpointID),
			EndpointUrl:              releaseDefinitionOptionalString(m.EndpointURL),
			InitialContextTemplate:   releaseDefinitionOptionalString(m.InitialContextTemplate),
			RequestContent:           releaseDefinitionOptionalString(m.RequestContent),
			RequestVerb:              releaseDefinitionOptionalString(m.RequestVerb),
			ResultSelector:           releaseDefinitionOptionalString(m.ResultSelector),
			ResultTemplate:           releaseDefinitionOptionalString(m.ResultTemplate),
			Target:                   releaseDefinitionOptionalString(m.Target),
		}
		if !m.Headers.IsNull() && !m.Headers.IsUnknown() {
			var headers map[string]string
			if d := m.Headers.ElementsAs(ctx, &headers, false); d.HasError() {
				return nil, fmt.Errorf("decoding data_source_binding headers: %s", d)
			}
			names := make([]string, 0, len(headers))
			for name := range headers {
				names = append(names, name)
			}
			sort.Strings(names)
			list := make([]distributedtaskcommon.AuthorizationHeader, 0, len(names))
			for _, name := range names {
				list = append(list, distributedtaskcommon.AuthorizationHeader{Name: converter.String(name), Value: converter.String(headers[name])})
			}
			if len(list) > 0 {
				binding.Headers = &list
			}
		}
		if !m.Parameters.IsNull() && !m.Parameters.IsUnknown() {
			var params map[string]string
			if d := m.Parameters.ElementsAs(ctx, &params, false); d.HasError() {
				return nil, fmt.Errorf("decoding data_source_binding parameters: %s", d)
			}
			if len(params) > 0 {
				binding.Parameters = &params
			}
		}
		bindings = append(bindings, binding)
	}
	return &bindings, nil
}

// releaseDefinitionOptionalString is the value of a set string, nil for a null, unknown or empty one.
func releaseDefinitionOptionalString(s types.String) *string {
	if s.IsNull() || s.IsUnknown() || s.ValueString() == "" {
		return nil
	}
	return converter.String(s.ValueString())
}

// releaseDefinitionBindingStringValue is a string read from the service: null when it holds none.
func releaseDefinitionBindingStringValue(s *string) types.String {
	if s == nil || *s == "" {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

// releaseDefinitionFlattenDataSourceBindings converts the data source bindings of the service to the data_source_binding
// list; an empty list when it holds none.
func releaseDefinitionFlattenDataSourceBindings(bindings *[]distributedtaskcommon.DataSourceBindingBase) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	elemType := types.ObjectType{AttrTypes: releaseDefinitionDataSourceBindingAttrTypes}
	if bindings == nil || len(*bindings) == 0 {
		return types.ListValueMust(elemType, []attr.Value{}), diags
	}
	objs := make([]attr.Value, 0, len(*bindings))
	for _, b := range *bindings {
		headers := types.MapNull(types.StringType)
		if b.Headers != nil && len(*b.Headers) > 0 {
			values := make(map[string]attr.Value, len(*b.Headers))
			for _, h := range *b.Headers {
				if h.Name != nil {
					values[*h.Name] = types.StringValue(converter.ToString(h.Value, ""))
				}
			}
			var d diag.Diagnostics
			headers, d = types.MapValue(types.StringType, values)
			diags.Append(d...)
		}
		params := types.MapNull(types.StringType)
		if b.Parameters != nil && len(*b.Parameters) > 0 {
			values := make(map[string]attr.Value, len(*b.Parameters))
			for k, v := range *b.Parameters {
				values[k] = types.StringValue(v)
			}
			var d diag.Diagnostics
			params, d = types.MapValue(types.StringType, values)
			diags.Append(d...)
		}
		obj, d := types.ObjectValue(releaseDefinitionDataSourceBindingAttrTypes, map[string]attr.Value{
			"callback_context_template":  releaseDefinitionBindingStringValue(b.CallbackContextTemplate),
			"callback_required_template": releaseDefinitionBindingStringValue(b.CallbackRequiredTemplate),
			"data_source_name":           releaseDefinitionBindingStringValue(b.DataSourceName),
			"endpoint_id":                releaseDefinitionBindingStringValue(b.EndpointId),
			"endpoint_url":               releaseDefinitionBindingStringValue(b.EndpointUrl),
			"headers":                    headers,
			"initial_context_template":   releaseDefinitionBindingStringValue(b.InitialContextTemplate),
			"parameters":                 params,
			"request_content":            releaseDefinitionBindingStringValue(b.RequestContent),
			"request_verb":               releaseDefinitionBindingStringValue(b.RequestVerb),
			"result_selector":            releaseDefinitionBindingStringValue(b.ResultSelector),
			"result_template":            releaseDefinitionBindingStringValue(b.ResultTemplate),
			"target":                     releaseDefinitionBindingStringValue(b.Target),
		})
		diags.Append(d...)
		objs = append(objs, obj)
	}
	list, d := types.ListValue(elemType, objs)
	diags.Append(d...)
	return list, diags
}

// releaseDefinitionStageCurrentReleaseID is the id of the release deployed to the stage: the service sends a
// reference with id 0 while there is none, which reads as null.
func releaseDefinitionStageCurrentReleaseID(ref *releaseapi.ReleaseShallowReference) types.Int64 {
	if ref == nil || ref.Id == nil || *ref.Id == 0 {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*ref.Id))
}

// releaseDefinitionStageDeployStepID is the id of the stage's deploy step, null when the service sends none.
func releaseDefinitionStageDeployStepID(step *releaseapi.ReleaseDefinitionDeployStep) types.Int64 {
	if step == nil || step.Id == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*step.Id))
}
