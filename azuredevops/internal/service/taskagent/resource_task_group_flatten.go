package taskagent

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/distributedtaskcommon"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// ── Flatten ───────────────────────────────────────────────────────────────────

func flattenTaskGroupFramework(ctx context.Context, model *taskGroupModel, tg *taskagent.TaskGroup) diag.Diagnostics {
	var diags diag.Diagnostics

	model.ID = types.StringValue(tg.Id.String())
	model.Name = types.StringValue(converter.ToString(tg.Name, ""))
	model.FriendlyName = types.StringValue(converter.ToString(tg.FriendlyName, ""))
	model.Description = types.StringValue(converter.ToString(tg.Description, ""))
	model.Category = types.StringValue(converter.ToString(tg.Category, ""))
	model.Author = types.StringValue(converter.ToString(tg.Author, ""))
	model.IconURL = types.StringValue(converter.ToString(tg.IconUrl, ""))
	model.InstanceNameFormat = types.StringValue(converter.ToString(tg.InstanceNameFormat, ""))
	model.DefinitionType = types.StringValue(converter.ToString(tg.DefinitionType, ""))

	if tg.Revision != nil {
		model.Revision = types.Int64Value(int64(*tg.Revision))
	} else {
		model.Revision = types.Int64Value(0)
	}

	// runs_on
	if tg.RunsOn != nil {
		elems := make([]types.String, len(*tg.RunsOn))
		for i, s := range *tg.RunsOn {
			elems[i] = types.StringValue(s)
		}
		listVal, d := types.ListValueFrom(ctx, types.StringType, elems)
		diags.Append(d...)
		model.RunsOn = listVal
	} else {
		listVal, d := types.ListValueFrom(ctx, types.StringType, []types.String{})
		diags.Append(d...)
		model.RunsOn = listVal
	}

	// version
	if tg.Version != nil {
		major := int64(converter.ToInt(tg.Version.Major, 0))
		minor := int64(converter.ToInt(tg.Version.Minor, 0))
		patch := int64(converter.ToInt(tg.Version.Patch, 0))
		isTest := converter.ToBool(tg.Version.IsTest, false)
		vObj := versionModel{
			Major:  types.Int64Value(major),
			Minor:  types.Int64Value(minor),
			Patch:  types.Int64Value(patch),
			IsTest: types.BoolValue(isTest),
		}
		listVal, d := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: versionAttrTypes()}, []versionModel{vObj})
		diags.Append(d...)
		model.Version = listVal
	} else {
		listVal, d := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: versionAttrTypes()}, []versionModel{})
		diags.Append(d...)
		model.Version = listVal
	}

	// input
	if tg.Inputs != nil && len(*tg.Inputs) > 0 {
		inputModels := make([]inputModel, len(*tg.Inputs))
		for i, inp := range *tg.Inputs {
			m := inputModel{
				Name:         types.StringValue(converter.ToString(inp.Name, "")),
				Label:        types.StringValue(converter.ToString(inp.Label, "")),
				Type:         types.StringValue(converter.ToString(inp.Type, "string")),
				DefaultValue: types.StringValue(converter.ToString(inp.DefaultValue, "")),
				Required:     types.BoolValue(converter.ToBool(inp.Required, false)),
				HelpMarkdown: types.StringValue(converter.ToString(inp.HelpMarkDown, "")),
				GroupName:    types.StringValue(converter.ToString(inp.GroupName, "")),
				VisibleRule:  types.StringValue(converter.ToString(inp.VisibleRule, "")),
			}
			if inp.Options != nil {
				optsMap, d := types.MapValueFrom(ctx, types.StringType, *inp.Options)
				diags.Append(d...)
				m.Options = optsMap
			} else {
				optsMap, d := types.MapValueFrom(ctx, types.StringType, map[string]string{})
				diags.Append(d...)
				m.Options = optsMap
			}
			if inp.Properties != nil {
				propsMap, d := types.MapValueFrom(ctx, types.StringType, *inp.Properties)
				diags.Append(d...)
				m.Properties = propsMap
			} else {
				propsMap, d := types.MapValueFrom(ctx, types.StringType, map[string]string{})
				diags.Append(d...)
				m.Properties = propsMap
			}
			if inp.Aliases != nil {
				alElems := make([]types.String, len(*inp.Aliases))
				for j, a := range *inp.Aliases {
					alElems[j] = types.StringValue(a)
				}
				alList, d := types.ListValueFrom(ctx, types.StringType, alElems)
				diags.Append(d...)
				m.Aliases = alList
			} else {
				alList, d := types.ListValueFrom(ctx, types.StringType, []types.String{})
				diags.Append(d...)
				m.Aliases = alList
			}
			validation, d := flattenTaskGroupInputValidation(ctx, inp.Validation)
			diags.Append(d...)
			m.Validation = validation
			inputModels[i] = m
		}
		listVal, d := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: inputAttrTypes()}, inputModels)
		diags.Append(d...)
		model.Input = listVal
	} else {
		listVal, d := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: inputAttrTypes()}, []inputModel{})
		diags.Append(d...)
		model.Input = listVal
	}

	// task
	if tg.Tasks != nil && len(*tg.Tasks) > 0 {
		taskModels := make([]taskStepModel, len(*tg.Tasks))
		for i, step := range *tg.Tasks {
			m := taskStepModel{
				DisplayName:             types.StringValue(converter.ToString(step.DisplayName, "")),
				Enabled:                 types.BoolValue(converter.ToBool(step.Enabled, true)),
				AlwaysRun:               types.BoolValue(converter.ToBool(step.AlwaysRun, false)),
				ContinueOnError:         types.BoolValue(converter.ToBool(step.ContinueOnError, false)),
				Condition:               types.StringValue(converter.ToString(step.Condition, "succeeded()")),
				TimeoutInMinutes:        types.Int64Value(int64(converter.ToInt(step.TimeoutInMinutes, 0))),
				RetryCountOnTaskFailure: types.Int64Value(int64(converter.ToInt(step.RetryCountOnTaskFailure, 0))),
				TaskID:                  types.StringValue(""),
				TaskVersion:             types.StringValue(""),
				TaskDefinitionType:      types.StringValue("task"),
			}
			if step.Task != nil {
				if step.Task.Id != nil {
					m.TaskID = types.StringValue(step.Task.Id.String())
				}
				m.TaskVersion = types.StringValue(converter.ToString(step.Task.VersionSpec, ""))
				m.TaskDefinitionType = types.StringValue(converter.ToString(step.Task.DefinitionType, "task"))
			}
			if step.Inputs != nil {
				inputsMap, d := types.MapValueFrom(ctx, types.StringType, *step.Inputs)
				diags.Append(d...)
				m.Inputs = inputsMap
			} else {
				inputsMap, d := types.MapValueFrom(ctx, types.StringType, map[string]string{})
				diags.Append(d...)
				m.Inputs = inputsMap
			}
			if step.Environment != nil {
				envMap, d := types.MapValueFrom(ctx, types.StringType, *step.Environment)
				diags.Append(d...)
				m.Environment = envMap
			} else {
				envMap, d := types.MapValueFrom(ctx, types.StringType, map[string]string{})
				diags.Append(d...)
				m.Environment = envMap
			}
			taskModels[i] = m
		}
		listVal, d := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: taskAttrTypes()}, taskModels)
		diags.Append(d...)
		model.Task = listVal
	} else {
		listVal, d := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: taskAttrTypes()}, []taskStepModel{})
		diags.Append(d...)
		model.Task = listVal
	}

	return diags
}

// flattenTaskGroupInputValidation maps an input's validation rule to an object, null when none is set.
func flattenTaskGroupInputValidation(ctx context.Context, v *distributedtaskcommon.TaskInputValidation) (types.Object, diag.Diagnostics) {
	if v == nil {
		return types.ObjectNull(inputValidationAttrTypes()), nil
	}
	return types.ObjectValueFrom(ctx, inputValidationAttrTypes(), inputValidationModel{
		Expression: types.StringValue(converter.ToString(v.Expression, "")),
		Message:    types.StringValue(converter.ToString(v.Message, "")),
	})
}

// flattenTaskGroupResource populates the resource model, read-only attributes included.
func flattenTaskGroupResource(ctx context.Context, model *taskGroupModel, tg *taskagent.TaskGroup) diag.Diagnostics {
	diags := flattenTaskGroupFramework(ctx, model, tg)
	extras, d := taskGroupExtrasFrom(tg)
	diags.Append(d...)
	extras.applyTo(model)
	return diags
}
