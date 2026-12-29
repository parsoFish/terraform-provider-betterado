package release

import (
	"context"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
)

// -------------------------------------------------------------------------
// Flatten: API objects → Terraform model
// -------------------------------------------------------------------------

// flattenReleaseDefinitionFramework writes API response fields into the model.
func flattenReleaseDefinitionFramework(ctx context.Context, def *releaseapi.ReleaseDefinition, projectID string, model *releaseDefinitionModel) diag.Diagnostics {
	var diags diag.Diagnostics

	if def.Id != nil {
		model.ID = types.StringValue(strconv.Itoa(*def.Id))
	}
	model.ProjectID = types.StringValue(projectID)
	if def.Name != nil {
		model.Name = types.StringValue(*def.Name)
	}
	if def.Path != nil {
		model.Path = types.StringValue(*def.Path)
	}
	if def.Description != nil {
		model.Description = types.StringValue(*def.Description)
	} else {
		model.Description = types.StringValue("")
	}
	if def.ReleaseNameFormat != nil {
		model.ReleaseNameFormat = types.StringValue(*def.ReleaseNameFormat)
	}
	if def.Revision != nil {
		model.Revision = types.Int64Value(int64(*def.Revision))
	}

	// Capture existing plan/prior values before overwriting — needed for
	// secret variable preservation (ADO never returns secret values on read).
	existingStages := model.Stages
	existingVars := model.Variables

	// Stages
	if def.Environments != nil {
		stagesList, d := flattenStagesFramework(ctx, *def.Environments, existingStages, flattenVariablesFramework)
		diags.Append(d...)
		model.Stages = stagesList
	} else {
		model.Stages = types.ListValueMust(types.ObjectType{AttrTypes: stageAttrTypes}, []attr.Value{})
	}

	// Definition-level variables
	defVars, d := flattenVariablesFramework(def.Variables, existingVars)
	diags.Append(d...)
	model.Variables = defVars

	// Definition-level variable_groups
	defVarGroups, d := flattenVariableGroupsFramework(def.VariableGroups)
	diags.Append(d...)
	model.VariableGroups = defVarGroups

	// Artifacts
	defArtifacts, d := flattenArtifactsFramework(def.Artifacts, model.Artifact)
	diags.Append(d...)
	model.Artifact = defArtifacts

	// Triggers
	defTriggers, d := flattenTriggersFramework(def.Triggers)
	diags.Append(d...)
	model.Triggers = defTriggers

	diags.Append(releaseDefinitionFlattenMeta(ctx, def, model)...)

	// Definition-level tags. ADO's CreateReleaseDefinition response does not echo
	// tags even though it persists them, so when the API returns none, preserve
	// the planned/prior value (the model already carries it on create and read)
	// rather than clobbering to empty — only fall back to an empty set when the
	// model has no known value (e.g. import).
	if def.Tags != nil && len(*def.Tags) > 0 {
		tagVals := make([]attr.Value, len(*def.Tags))
		for i, t := range *def.Tags {
			tagVals[i] = types.StringValue(t)
		}
		tagsSet, d := types.SetValue(types.StringType, tagVals)
		diags.Append(d...)
		model.Tags = tagsSet
	} else if model.Tags.IsNull() || model.Tags.IsUnknown() {
		model.Tags = types.SetValueMust(types.StringType, []attr.Value{})
	}

	return diags
}

// releaseDefinitionVariablesFlattener is how the variables of a stage are read; existing are those of the plan or prior state.
type releaseDefinitionVariablesFlattener func(vars *map[string]releaseapi.ConfigurationVariableValue, existing types.Map) (types.Map, diag.Diagnostics)

func flattenStagesFramework(ctx context.Context, envs []releaseapi.ReleaseDefinitionEnvironment, existingStages types.List, flattenVariables releaseDefinitionVariablesFlattener) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	stageObjects := make([]attr.Value, 0, len(envs))

	// Build a name→existing-variables lookup from the prior/plan state so we
	// can preserve secret variable values that ADO never returns on read.
	existingStageVarsByName := map[string]types.Map{}
	if !existingStages.IsNull() && !existingStages.IsUnknown() {
		for _, stageVal := range existingStages.Elements() {
			stageObj, ok := stageVal.(types.Object)
			if !ok {
				continue
			}
			attrs := stageObj.Attributes()
			nameAttr, ok := attrs["name"].(types.String)
			if !ok || nameAttr.IsNull() || nameAttr.IsUnknown() {
				continue
			}
			if varsAttr, ok := attrs["variables"].(types.Map); ok {
				existingStageVarsByName[nameAttr.ValueString()] = varsAttr
			}
		}
	}

	for _, env := range envs {
		conditions, d := flattenConditionsFramework(env.Conditions)
		diags.Append(d...)

		envOpts, d := flattenEnvironmentOptionsFramework(env.EnvironmentOptions)
		diags.Append(d...)

		retPolicy, d := flattenRetentionPolicyFramework(env.RetentionPolicy)
		diags.Append(d...)

		// pre/post deploy approvals
		preApproval, d := flattenApprovalsFramework(env.PreDeployApprovals)
		diags.Append(d...)

		postApproval, d := flattenApprovalsFramework(env.PostDeployApprovals)
		diags.Append(d...)

		// pre/post deployment gates
		preGates, d := flattenDeploymentGatesFramework(env.PreDeploymentGates)
		diags.Append(d...)

		postGates, d := flattenDeploymentGatesFramework(env.PostDeploymentGates)
		diags.Append(d...)

		deployPhases, d := flattenDeployPhasesFramework(ctx, env.DeployPhases)
		diags.Append(d...)

		// stage-level variables — pass existing stage vars for secret preservation
		stageName := ""
		if env.Name != nil {
			stageName = *env.Name
		}
		existingStageVars := existingStageVarsByName[stageName] // zero value (null map) if not found
		stageVars, d := flattenVariables(env.Variables, existingStageVars)
		diags.Append(d...)

		// stage-level variable_groups
		stageVarGroups, d := flattenVariableGroupsFramework(env.VariableGroups)
		diags.Append(d...)

		execPolicy, d := flattenExecutionPolicyFramework(env.ExecutionPolicy)
		diags.Append(d...)

		envTriggers, d := flattenEnvironmentTriggersFramework(env.EnvironmentTriggers)
		diags.Append(d...)

		// Stage-level schedules
		stageSchedules, d := flattenStageSchedulesFramework(env.Schedules)
		diags.Append(d...)

		processParams, d := flattenProcessParametersFramework(env.ProcessParameters)
		diags.Append(d...)

		// Properties — unwrap ADO's {"$type":"System.String","$value":"..."} wrapper
		stageProps, d := flattenStagePropertiesFramework(env.Properties)
		diags.Append(d...)

		ownerStr := ""
		if env.Owner != nil && env.Owner.Id != nil {
			ownerStr = *env.Owner.Id
		}

		badgeURL := types.StringNull()
		if env.BadgeUrl != nil && *env.BadgeUrl != "" {
			badgeURL = types.StringValue(*env.BadgeUrl)
		}

		stageID := int64(0)
		if env.Id != nil {
			stageID = int64(*env.Id)
		}

		rank := int64(0)
		if env.Rank != nil {
			rank = int64(*env.Rank)
		}
		name := ""
		if env.Name != nil {
			name = *env.Name
		}

		stageObj, d := types.ObjectValue(stageAttrTypes, map[string]attr.Value{
			"name":                  types.StringValue(name),
			"rank":                  types.Int64Value(rank),
			"condition":             conditions,
			"environment_options":   envOpts,
			"retention_policy":      retPolicy,
			"pre_deploy_approval":   preApproval,
			"post_deploy_approval":  postApproval,
			"pre_deployment_gates":  preGates,
			"post_deployment_gates": postGates,
			"deploy_phase":          deployPhases,
			"variables":             stageVars,
			"variable_groups":       stageVarGroups,
			"execution_policy":      execPolicy,
			"environment_trigger":   envTriggers,
			"schedule":              stageSchedules,
			"process_parameters":    processParams,
			"properties":            stageProps,
			"owner":                 types.StringValue(ownerStr),
			"id":                    types.Int64Value(stageID),
			"badge_url":             badgeURL,
			"current_release_id":    releaseDefinitionStageCurrentReleaseID(env.CurrentRelease),
			"deploy_step_id":        releaseDefinitionStageDeployStepID(env.DeployStep),
		})
		diags.Append(d...)
		stageObjects = append(stageObjects, stageObj)
	}

	// Reorder the flattened stages to match the plan/prior stage order (by name).
	// ADO's create/update response — and read — can return environments in a
	// different order than the configured `stages` list (it stores by rank, and the
	// response order is not guaranteed to equal the config order). The framework
	// compares list elements positionally, and the variable `value` attribute is
	// Sensitive, so an order mismatch surfaces as
	// "Provider produced inconsistent result after apply: .stages: inconsistent
	// values for sensitive attribute". Aligning to the plan order keeps every
	// per-stage configured attribute (including sensitive values) index-matched.
	stageObjects = reorderStagesByName(stageObjects, existingStages)

	stageElemType := types.ObjectType{AttrTypes: stageAttrTypes}
	list, d := types.ListValue(stageElemType, stageObjects)
	diags.Append(d...)
	return list, diags
}

// reorderStagesByName returns the flattened stage objects reordered to match the
// order of stages in existingStages (the plan on create/update, the prior state
// on read), matched by the stage `name` attribute. A per-name queue of original
// indices preserves stable ordering across duplicate names. Stages whose names
// are not present in existingStages — and the whole list when existingStages is
// absent (e.g. import) — are kept in their original flatten order, so a stage is
// never dropped or duplicated.
func reorderStagesByName(stageObjects []attr.Value, existingStages types.List) []attr.Value {
	if existingStages.IsNull() || existingStages.IsUnknown() || len(stageObjects) <= 1 {
		return stageObjects
	}

	nameOf := func(v attr.Value) (string, bool) {
		obj, ok := v.(types.Object)
		if !ok {
			return "", false
		}
		nameAttr, ok := obj.Attributes()["name"].(types.String)
		if !ok || nameAttr.IsNull() || nameAttr.IsUnknown() {
			return "", false
		}
		return nameAttr.ValueString(), true
	}

	idxByName := map[string][]int{}
	for i, v := range stageObjects {
		if n, ok := nameOf(v); ok {
			idxByName[n] = append(idxByName[n], i)
		}
	}

	consumed := make([]bool, len(stageObjects))
	ordered := make([]attr.Value, 0, len(stageObjects))
	for _, stageVal := range existingStages.Elements() {
		obj, ok := stageVal.(types.Object)
		if !ok {
			continue
		}
		nameAttr, ok := obj.Attributes()["name"].(types.String)
		if !ok || nameAttr.IsNull() || nameAttr.IsUnknown() {
			continue
		}
		q := idxByName[nameAttr.ValueString()]
		if len(q) == 0 {
			continue
		}
		i := q[0]
		idxByName[nameAttr.ValueString()] = q[1:]
		ordered = append(ordered, stageObjects[i])
		consumed[i] = true
	}

	// Append any stages the plan order did not match, in their original order.
	for i, v := range stageObjects {
		if !consumed[i] {
			ordered = append(ordered, v)
		}
	}
	return ordered
}
