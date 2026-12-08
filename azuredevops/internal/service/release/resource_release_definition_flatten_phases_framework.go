package release

import (
	"context"
	"encoding/json"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// -------------------------------------------------------------------------
// Flatten: deploy_phase
// -------------------------------------------------------------------------

// flattenDeployPhasesFramework converts the ADO API deploy phases ([]interface{}) into
// a framework types.List of deploy_phase objects.
func flattenDeployPhasesFramework(ctx context.Context, phases *[]interface{}) (types.List, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: deployPhaseAttrTypes}
	if phases == nil || len(*phases) == 0 {
		return types.ListValueMust(elemType, []attr.Value{}), nil
	}

	var diags diag.Diagnostics
	phaseObjs := make([]attr.Value, 0, len(*phases))

	for _, phase := range *phases {
		// ADO API returns deploy phases as generic interface{} — marshal/unmarshal to normalise.
		phaseData, err := json.Marshal(phase)
		if err != nil {
			diags.AddError("Deploy phase marshal error", err.Error())
			continue
		}
		var phaseMap map[string]interface{}
		if err := json.Unmarshal(phaseData, &phaseMap); err != nil {
			diags.AddError("Deploy phase unmarshal error", err.Error())
			continue
		}

		name := ""
		if v, ok := phaseMap["name"].(string); ok {
			name = v
		}
		rank := int64(1)
		if v, ok := phaseMap["rank"].(float64); ok {
			rank = int64(v)
		}
		phaseType := "agentBasedDeployment"
		if v, ok := phaseMap["phaseType"].(string); ok {
			phaseType = v
		}

		// deployment_input
		deploymentInput, d := flattenDeploymentInputFramework(ctx, phaseMap["deploymentInput"])
		diags.Append(d...)

		// workflow_task (workflowTasks in ADO API)
		workflowTasks, d := flattenWorkflowTasksFramework(ctx, phaseMap["workflowTasks"])
		diags.Append(d...)

		refName := types.StringNull()
		if v, ok := phaseMap["refName"].(string); ok && v != "" {
			refName = types.StringValue(v)
		}

		phaseObj, d := types.ObjectValue(deployPhaseAttrTypes, map[string]attr.Value{
			"name":             types.StringValue(name),
			"rank":             types.Int64Value(rank),
			"phase_type":       types.StringValue(phaseType),
			"deployment_input": deploymentInput,
			"workflow_task":    workflowTasks,
			"ref_name":         refName,
		})
		diags.Append(d...)
		phaseObjs = append(phaseObjs, phaseObj)
	}

	list, d := types.ListValue(elemType, phaseObjs)
	diags.Append(d...)
	return list, diags
}

// flattenDeploymentInputFramework converts the ADO API deploymentInput map to a framework types.List.
func flattenDeploymentInputFramework(_ context.Context, raw interface{}) (types.List, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: deploymentInputAttrTypes}
	if raw == nil {
		return types.ListValueMust(elemType, []attr.Value{}), nil
	}

	diMap, ok := raw.(map[string]interface{})
	if !ok {
		return types.ListValueMust(elemType, []attr.Value{}), nil
	}

	queueID := int64(0)
	if v, ok := diMap["queueId"].(float64); ok {
		queueID = int64(v)
	}
	condition := "succeeded()"
	if v, ok := diMap["condition"].(string); ok {
		condition = v
	}
	timeout := int64(0)
	if v, ok := diMap["timeoutInMinutes"].(float64); ok {
		timeout = int64(v)
	}
	jobCancelTimeout := int64(1)
	if v, ok := diMap["jobCancelTimeoutInMinutes"].(float64); ok {
		jobCancelTimeout = int64(v)
	}
	skipDownload := false
	if v, ok := diMap["skipArtifactsDownload"].(bool); ok {
		skipDownload = v
	}
	enableToken := false
	if v, ok := diMap["enableAccessToken"].(bool); ok {
		enableToken = v
	}
	agentSpec := ""
	if v, ok := diMap["agentSpecification"].(map[string]interface{}); ok {
		if id, ok := v["identifier"].(string); ok {
			agentSpec = id
		}
	}

	// override_inputs
	var diags diag.Diagnostics
	overrideInputsMap := map[string]attr.Value{}
	if oi, ok := diMap["overrideInputs"].(map[string]interface{}); ok {
		for k, v := range oi {
			if s, ok := v.(string); ok {
				overrideInputsMap[k] = types.StringValue(s)
			}
		}
	}
	overrideInputsTF, d := types.MapValue(types.StringType, overrideInputsMap)
	diags.Append(d...)

	// demands
	var demandStrs []attr.Value
	if demands, ok := diMap["demands"].([]interface{}); ok {
		for _, d := range demands {
			if s, ok := d.(string); ok {
				demandStrs = append(demandStrs, types.StringValue(s))
			}
		}
	}
	demandsList, d := types.ListValue(types.StringType, demandStrs)
	diags.Append(d...)

	// parallel_execution
	parallelExec, d := flattenParallelExecutionFramework(diMap["parallelExecution"])
	diags.Append(d...)

	extras, d := releaseDefinitionFlattenDeploymentInputExtras(diMap)
	diags.Append(d...)
	diValues := map[string]attr.Value{
		"queue_id":                      types.Int64Value(queueID),
		"condition":                     types.StringValue(condition),
		"timeout_in_minutes":            types.Int64Value(timeout),
		"job_cancel_timeout_in_minutes": types.Int64Value(jobCancelTimeout),
		"skip_artifacts_download":       types.BoolValue(skipDownload),
		"enable_access_token":           types.BoolValue(enableToken),
		"agent_specification":           types.StringValue(agentSpec),
		"override_inputs":               overrideInputsTF,
		"demands":                       demandsList,
		"parallel_execution":            parallelExec,
	}
	for k, v := range extras {
		diValues[k] = v
	}
	diObj, d := types.ObjectValue(deploymentInputAttrTypes, diValues)
	diags.Append(d...)

	diList, d := types.ListValue(elemType, []attr.Value{diObj})
	diags.Append(d...)
	return diList, diags
}

// flattenParallelExecutionFramework converts the ADO parallelExecution map to a framework types.List.
func flattenParallelExecutionFramework(raw interface{}) (types.List, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: parallelExecutionAttrTypes}
	var diags diag.Diagnostics

	if raw == nil {
		return types.ListValueMust(elemType, []attr.Value{}), nil
	}
	peMap, ok := raw.(map[string]interface{})
	if !ok {
		return types.ListValueMust(elemType, []attr.Value{}), nil
	}

	peType := ""
	if v, ok := peMap["parallelExecutionType"].(string); ok {
		peType = v
	}
	// Suppress "none" type — emit empty list so state matches HCL's absence.
	if peType == "none" || peType == "" {
		return types.ListValueMust(elemType, []attr.Value{}), nil
	}

	maxAgents := int64(1)
	if v, ok := peMap["maxNumberOfAgents"].(float64); ok {
		maxAgents = int64(v)
	}

	// ADO stores multipliers as comma-joined string.
	var multiplierVals []attr.Value
	switch v := peMap["multipliers"].(type) {
	case string:
		for _, part := range rdSplitComma(v) {
			if part != "" {
				multiplierVals = append(multiplierVals, types.StringValue(part))
			}
		}
	case []interface{}:
		for _, m := range v {
			if s, ok := m.(string); ok {
				multiplierVals = append(multiplierVals, types.StringValue(s))
			}
		}
	}
	multipliersList, d := types.ListValue(types.StringType, multiplierVals)
	diags.Append(d...)

	continueOnError, _ := peMap["continueOnError"].(bool)

	peObj, d := types.ObjectValue(parallelExecutionAttrTypes, map[string]attr.Value{
		"type":                 types.StringValue(peType),
		"max_number_of_agents": types.Int64Value(maxAgents),
		"multipliers":          multipliersList,
		"continue_on_error":    types.BoolValue(continueOnError),
	})
	diags.Append(d...)

	peList, d := types.ListValue(elemType, []attr.Value{peObj})
	diags.Append(d...)
	return peList, diags
}

// flattenWorkflowTasksFramework converts ADO workflowTasks (raw interface{} slice) to a framework types.List.
func flattenWorkflowTasksFramework(_ context.Context, raw interface{}) (types.List, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: workflowTaskAttrTypes}
	var diags diag.Diagnostics

	if raw == nil {
		return types.ListValueMust(elemType, []attr.Value{}), nil
	}

	tasksRaw, ok := raw.([]interface{})
	if !ok {
		return types.ListValueMust(elemType, []attr.Value{}), nil
	}

	taskObjs := make([]attr.Value, 0, len(tasksRaw))
	for _, t := range tasksRaw {
		taskMap, ok := t.(map[string]interface{})
		if !ok {
			continue
		}

		taskID := ""
		if v, ok := taskMap["taskId"].(string); ok {
			taskID = v
		}
		// Also check nested task.id form (some ADO versions).
		if taskID == "" {
			if taskRef, ok := taskMap["task"].(map[string]interface{}); ok {
				if id, ok := taskRef["id"].(string); ok {
					taskID = id
				}
			}
		}

		displayName := ""
		if v, ok := taskMap["name"].(string); ok {
			displayName = v
		}
		versionSpec := "0.*"
		if v, ok := taskMap["version"].(string); ok {
			versionSpec = v
		}
		enabled := true
		if v, ok := taskMap["enabled"].(bool); ok {
			enabled = v
		}
		alwaysRun := false
		if v, ok := taskMap["alwaysRun"].(bool); ok {
			alwaysRun = v
		}
		condition := "succeeded()"
		if v, ok := taskMap["condition"].(string); ok {
			condition = v
		}
		timeout := int64(0)
		if v, ok := taskMap["timeoutInMinutes"].(float64); ok {
			timeout = int64(v)
		}
		retryCount := int64(0)
		if v, ok := taskMap["retryCountOnTaskFailure"].(float64); ok {
			retryCount = int64(v)
		}

		// definition_type
		definitionType := "task"
		if v, ok := taskMap["definitionType"].(string); ok && v != "" {
			definitionType = v
		}

		// inputs map
		inputsMap := map[string]attr.Value{}
		if inputs, ok := taskMap["inputs"].(map[string]interface{}); ok {
			for k, v := range inputs {
				if s, ok := v.(string); ok {
					inputsMap[k] = types.StringValue(s)
				}
			}
		}
		inputsTF, d := types.MapValue(types.StringType, inputsMap)
		diags.Append(d...)

		continueOnError, _ := taskMap["continueOnError"].(bool)
		checkConfig, d := releaseDefinitionFlattenCheckConfig(taskMap["checkConfig"])
		diags.Append(d...)
		refName := types.StringNull()
		if v, ok := taskMap["refName"].(string); ok && v != "" {
			refName = types.StringValue(v)
		}
		environmentTF, d := releaseDefinitionTaskRawStringMapValue(taskMap["environment"])
		diags.Append(d...)
		overrideInputsTF, d := releaseDefinitionTaskRawStringMapValue(taskMap["overrideInputs"])
		diags.Append(d...)

		taskObj, d := types.ObjectValue(workflowTaskAttrTypes, map[string]attr.Value{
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
			"continue_on_error":           types.BoolValue(continueOnError),
			"check_config":                checkConfig,
			"ref_name":                    refName,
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

// rdSplitComma splits a comma-separated string into trimmed parts.
func rdSplitComma(s string) []string {
	if s == "" {
		return nil
	}
	var parts []string
	start := 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || s[i] == ',' {
			part := s[start:i]
			// trim spaces
			for len(part) > 0 && part[0] == ' ' {
				part = part[1:]
			}
			for len(part) > 0 && part[len(part)-1] == ' ' {
				part = part[:len(part)-1]
			}
			parts = append(parts, part)
			start = i + 1
		}
	}
	return parts
}
