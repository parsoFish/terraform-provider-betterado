package release

import (
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	distributedtaskcommon "github.com/microsoft/azure-devops-go-api/azuredevops/v7/distributedtaskcommon"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
)

// flattenExecutionPolicyFramework converts EnvironmentExecutionPolicy to a types.List.
func flattenExecutionPolicyFramework(ep *releaseapi.EnvironmentExecutionPolicy) (types.List, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: executionPolicyAttrTypes}
	if ep == nil {
		return types.ListValueMust(elemType, []attr.Value{}), nil
	}
	cc := int64(0)
	if ep.ConcurrencyCount != nil {
		cc = int64(*ep.ConcurrencyCount)
	}
	qd := int64(0)
	if ep.QueueDepthCount != nil {
		qd = int64(*ep.QueueDepthCount)
	}
	obj, diags := types.ObjectValue(executionPolicyAttrTypes, map[string]attr.Value{
		"concurrency_count": types.Int64Value(cc),
		"queue_depth_count": types.Int64Value(qd),
	})
	if diags.HasError() {
		return types.ListValueMust(elemType, []attr.Value{}), diags
	}
	list, d := types.ListValue(elemType, []attr.Value{obj})
	diags.Append(d...)
	return list, diags
}

// flattenEnvironmentTriggersFramework converts []EnvironmentTrigger to a types.List.
func flattenEnvironmentTriggersFramework(triggers *[]releaseapi.EnvironmentTrigger) (types.List, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: environmentTriggerAttrTypes}
	if triggers == nil || len(*triggers) == 0 {
		return types.ListValueMust(elemType, []attr.Value{}), nil
	}
	var diags diag.Diagnostics
	objs := make([]attr.Value, 0, len(*triggers))
	for _, t := range *triggers {
		defEnvID := int64(0)
		if t.DefinitionEnvironmentId != nil {
			defEnvID = int64(*t.DefinitionEnvironmentId)
		}
		releaseDefID := types.Int64Null()
		if t.ReleaseDefinitionId != nil {
			releaseDefID = types.Int64Value(int64(*t.ReleaseDefinitionId))
		}
		trigType := ""
		if t.TriggerType != nil {
			trigType = string(*t.TriggerType)
		}
		trigContent := ""
		if t.TriggerContent != nil {
			trigContent = *t.TriggerContent
		}
		obj, d := types.ObjectValue(environmentTriggerAttrTypes, map[string]attr.Value{
			"definition_environment_id": types.Int64Value(defEnvID),
			"release_definition_id":     releaseDefID,
			"trigger_type":              types.StringValue(trigType),
			"trigger_content":           types.StringValue(trigContent),
		})
		diags.Append(d...)
		objs = append(objs, obj)
	}
	list, d := types.ListValue(elemType, objs)
	diags.Append(d...)
	return list, diags
}

// flattenStageSchedulesFramework converts []ReleaseSchedule to a types.List.
func flattenStageSchedulesFramework(scheds *[]releaseapi.ReleaseSchedule) (types.List, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: stageScheduleAttrTypes}
	if scheds == nil || len(*scheds) == 0 {
		return types.ListValueMust(elemType, []attr.Value{}), nil
	}
	var diags diag.Diagnostics
	objs := make([]attr.Value, 0, len(*scheds))
	for _, s := range *scheds {
		days := int64(127)
		if s.DaysToRelease != nil {
			if d, err := strconv.Atoi(string(*s.DaysToRelease)); err == nil {
				days = int64(d)
			}
		}
		startH := int64(0)
		if s.StartHours != nil {
			startH = int64(*s.StartHours)
		}
		startM := int64(0)
		if s.StartMinutes != nil {
			startM = int64(*s.StartMinutes)
		}
		tz := "UTC"
		if s.TimeZoneId != nil {
			tz = *s.TimeZoneId
		}
		jobID := ""
		if s.JobId != nil {
			jobID = s.JobId.String()
		}
		obj, d := types.ObjectValue(stageScheduleAttrTypes, map[string]attr.Value{
			"days_to_release": types.Int64Value(days),
			"start_hours":     types.Int64Value(startH),
			"start_minutes":   types.Int64Value(startM),
			"time_zone_id":    types.StringValue(tz),
			"job_id":          types.StringValue(jobID),
		})
		diags.Append(d...)
		objs = append(objs, obj)
	}
	list, d := types.ListValue(elemType, objs)
	diags.Append(d...)
	return list, diags
}

// flattenProcessParametersFramework converts ProcessParameters to a types.List.
func flattenProcessParametersFramework(pp *distributedtaskcommon.ProcessParameters) (types.List, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: processParametersAttrTypes}
	if pp == nil {
		return types.ListValueMust(elemType, []attr.Value{}), nil
	}
	var diags diag.Diagnostics
	inputElemType := types.ObjectType{AttrTypes: processParameterInputAttrTypes}
	var inputObjs []attr.Value
	if pp.Inputs != nil {
		inputObjs = make([]attr.Value, 0, len(*pp.Inputs))
		for _, inp := range *pp.Inputs {
			name := ""
			if inp.Name != nil {
				name = *inp.Name
			}
			dv := ""
			if inp.DefaultValue != nil {
				dv = *inp.DefaultValue
			}
			pt := ""
			if inp.Type != nil {
				pt = *inp.Type
			}
			values, d := releaseDefinitionFlattenProcessInputExtra(inp)
			diags.Append(d...)
			values["name"] = types.StringValue(name)
			values["default_value"] = types.StringValue(dv)
			values["parameter_type"] = types.StringValue(pt)
			iObj, d := types.ObjectValue(processParameterInputAttrTypes, values)
			diags.Append(d...)
			inputObjs = append(inputObjs, iObj)
		}
	}
	inputList, d := types.ListValue(inputElemType, inputObjs)
	diags.Append(d...)

	bindingList, d := releaseDefinitionFlattenDataSourceBindings(pp.DataSourceBindings)
	diags.Append(d...)

	sourceList, d := releaseDefinitionFlattenSourceDefinitions(pp.SourceDefinitions)
	diags.Append(d...)

	obj, d := types.ObjectValue(processParametersAttrTypes, map[string]attr.Value{
		"input":               inputList,
		"data_source_binding": bindingList,
		"source_definition":   sourceList,
	})
	diags.Append(d...)
	list, d := types.ListValue(elemType, []attr.Value{obj})
	diags.Append(d...)
	return list, diags
}

// flattenStagePropertiesFramework unwraps ADO's {"$type":"System.String","$value":"..."}
// wrapper from stage properties and returns a types.Map of string values.
func flattenStagePropertiesFramework(properties interface{}) (types.Map, diag.Diagnostics) {
	if properties == nil {
		return types.MapValueMust(types.StringType, map[string]attr.Value{}), nil
	}
	props, ok := properties.(map[string]interface{})
	if !ok || len(props) == 0 {
		return types.MapValueMust(types.StringType, map[string]attr.Value{}), nil
	}
	attrs := make(map[string]attr.Value, len(props))
	for k, v := range props {
		switch cv := v.(type) {
		case string:
			attrs[k] = types.StringValue(cv)
		case map[string]interface{}:
			// Unwrap ADO's {"$type":"System.String","$value":"..."} wrapper.
			if val, ok := cv["$value"].(string); ok {
				attrs[k] = types.StringValue(val)
			} else {
				attrs[k] = types.StringValue(fmt.Sprintf("%v", v))
			}
		default:
			attrs[k] = types.StringValue(fmt.Sprintf("%v", v))
		}
	}
	return types.MapValue(types.StringType, attrs)
}
