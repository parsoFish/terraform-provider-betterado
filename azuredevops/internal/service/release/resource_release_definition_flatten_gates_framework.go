package release

import (
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func flattenDeploymentGatesFramework(step *releaseapi.ReleaseDefinitionGatesStep) (types.List, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: deploymentGatesAttrTypes}
	if step == nil {
		return types.ListValueMust(elemType, []attr.Value{}), nil
	}

	var diags diag.Diagnostics

	// GatesOptions
	gatesOptElemType := types.ObjectType{AttrTypes: gatesOptionsAttrTypes}
	var optObjs []attr.Value
	if step.GatesOptions != nil {
		o := step.GatesOptions
		timeout := int64(0)
		if o.Timeout != nil {
			timeout = int64(*o.Timeout)
		}
		sampling := int64(0)
		if o.SamplingInterval != nil {
			sampling = int64(*o.SamplingInterval)
		}
		stabilization := int64(0)
		if o.StabilizationTime != nil {
			stabilization = int64(*o.StabilizationTime)
		}
		minSuccess := int64(0)
		if o.MinimumSuccessDuration != nil {
			minSuccess = int64(*o.MinimumSuccessDuration)
		}
		obj, d := types.ObjectValue(gatesOptionsAttrTypes, map[string]attr.Value{
			"is_enabled":               types.BoolValue(converter.ToBool(o.IsEnabled, false)),
			"timeout":                  types.Int64Value(timeout),
			"sampling_interval":        types.Int64Value(sampling),
			"stabilization_time":       types.Int64Value(stabilization),
			"minimum_success_duration": types.Int64Value(minSuccess),
		})
		diags.Append(d...)
		optObjs = append(optObjs, obj)
	}
	optList, d := types.ListValue(gatesOptElemType, optObjs)
	diags.Append(d...)

	// Gates
	gateElemType := types.ObjectType{AttrTypes: gateAttrTypes}
	var gateObjs []attr.Value
	if step.Gates != nil {
		for _, g := range *step.Gates {
			gateTaskList, d := flattenGateTasksFramework(g.Tasks)
			diags.Append(d...)
			gateObj, d := types.ObjectValue(gateAttrTypes, map[string]attr.Value{
				"task":         gateTaskList,
				"is_generated": types.BoolValue(converter.ToBool(g.IsGenerated, false)),
			})
			diags.Append(d...)
			gateObjs = append(gateObjs, gateObj)
		}
	}
	gateList, d := types.ListValue(gateElemType, gateObjs)
	diags.Append(d...)

	gatesStepID := types.Int64Null()
	if step.Id != nil {
		gatesStepID = types.Int64Value(int64(*step.Id))
	}
	obj, d := types.ObjectValue(deploymentGatesAttrTypes, map[string]attr.Value{
		"id":            gatesStepID,
		"gates_options": optList,
		"gate":          gateList,
	})
	diags.Append(d...)

	list, d := types.ListValue(elemType, []attr.Value{obj})
	diags.Append(d...)
	return list, diags
}

// flattenGateTasksFramework converts *[]releaseapi.WorkflowTask (from a gate) to types.List.
func flattenGateTasksFramework(tasks *[]releaseapi.WorkflowTask) (types.List, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: gateTaskAttrTypes}
	if tasks == nil || len(*tasks) == 0 {
		return types.ListValueMust(elemType, []attr.Value{}), nil
	}
	var diags diag.Diagnostics
	taskObjs := make([]attr.Value, 0, len(*tasks))
	for _, t := range *tasks {
		taskID := ""
		if t.TaskId != nil {
			taskID = t.TaskId.String()
		}
		displayName := ""
		if t.Name != nil {
			displayName = *t.Name
		}
		versionSpec := "0.*"
		if t.Version != nil {
			versionSpec = *t.Version
		}
		enabled := true
		if t.Enabled != nil {
			enabled = *t.Enabled
		}
		alwaysRun := false
		if t.AlwaysRun != nil {
			alwaysRun = *t.AlwaysRun
		}
		condition := "succeeded()"
		if t.Condition != nil {
			condition = *t.Condition
		}
		timeout := int64(0)
		if t.TimeoutInMinutes != nil {
			timeout = int64(*t.TimeoutInMinutes)
		}
		retryCount := int64(0)
		if t.RetryCountOnTaskFailure != nil {
			retryCount = int64(*t.RetryCountOnTaskFailure)
		}
		definitionType := "task"
		if t.DefinitionType != nil && *t.DefinitionType != "" {
			definitionType = *t.DefinitionType
		}
		inputsMap := map[string]attr.Value{}
		if t.Inputs != nil {
			for k, v := range *t.Inputs {
				inputsMap[k] = types.StringValue(v)
			}
		}
		inputsTF, d := types.MapValue(types.StringType, inputsMap)
		diags.Append(d...)
		environmentTF, d := releaseDefinitionTaskStringMapValue(t.Environment)
		diags.Append(d...)
		overrideInputsTF, d := releaseDefinitionTaskStringMapValue(t.OverrideInputs)
		diags.Append(d...)
		checkConfig, d := releaseDefinitionGateTaskCheckConfig(t.CheckConfig)
		diags.Append(d...)

		taskObj, d := types.ObjectValue(gateTaskAttrTypes, map[string]attr.Value{
			"task_id":                     types.StringValue(taskID),
			"display_name":                types.StringValue(displayName),
			"version_spec":                types.StringValue(versionSpec),
			"enabled":                     types.BoolValue(enabled),
			"always_run":                  types.BoolValue(alwaysRun),
			"condition":                   types.StringValue(condition),
			"timeout_in_minutes":          types.Int64Value(timeout),
			"retry_count_on_task_failure": types.Int64Value(retryCount),
			"inputs":                      inputsTF,
			"definition_type":             types.StringValue(definitionType),
			"continue_on_error":           types.BoolValue(converter.ToBool(t.ContinueOnError, false)),
			"check_config":                checkConfig,
			"ref_name":                    releaseDefinitionTaskRefNameValue(t.RefName),
			"environment":                 environmentTF,
			"override_inputs":             overrideInputsTF,
		})
		diags.Append(d...)
		taskObjs = append(taskObjs, taskObj)
	}
	taskList, d := types.ListValue(elemType, taskObjs)
	diags.Append(d...)
	return taskList, diags
}
