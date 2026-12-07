package taskagent

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/distributedtaskcommon"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// ── Nested state models ───────────────────────────────────────────────────────

// versionModel is the state model for the version block.
type versionModel struct {
	Major  types.Int64 `tfsdk:"major"`
	Minor  types.Int64 `tfsdk:"minor"`
	Patch  types.Int64 `tfsdk:"patch"`
	IsTest types.Bool  `tfsdk:"is_test"`
}

// inputModel is the state model for an input block.
type inputModel struct {
	Name         types.String `tfsdk:"name"`
	Label        types.String `tfsdk:"label"`
	Type         types.String `tfsdk:"type"`
	DefaultValue types.String `tfsdk:"default_value"`
	Required     types.Bool   `tfsdk:"required"`
	HelpMarkdown types.String `tfsdk:"help_markdown"`
	GroupName    types.String `tfsdk:"group_name"`
	Options      types.Map    `tfsdk:"options"`
	VisibleRule  types.String `tfsdk:"visible_rule"`
	Properties   types.Map    `tfsdk:"properties"`
	Aliases      types.List   `tfsdk:"aliases"`
	Validation   types.Object `tfsdk:"validation"`
}

// inputValidationModel is the state model for an input's validation block.
type inputValidationModel struct {
	Expression types.String `tfsdk:"expression"`
	Message    types.String `tfsdk:"message"`
}

func inputValidationAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"expression": types.StringType,
		"message":    types.StringType,
	}
}

// taskStepModel is the state model for a task step block.
type taskStepModel struct {
	DisplayName             types.String `tfsdk:"display_name"`
	TaskID                  types.String `tfsdk:"task_id"`
	TaskVersion             types.String `tfsdk:"task_version"`
	TaskDefinitionType      types.String `tfsdk:"task_definition_type"`
	Enabled                 types.Bool   `tfsdk:"enabled"`
	AlwaysRun               types.Bool   `tfsdk:"always_run"`
	ContinueOnError         types.Bool   `tfsdk:"continue_on_error"`
	Condition               types.String `tfsdk:"condition"`
	TimeoutInMinutes        types.Int64  `tfsdk:"timeout_in_minutes"`
	RetryCountOnTaskFailure types.Int64  `tfsdk:"retry_count_on_task_failure"`
	Inputs                  types.Map    `tfsdk:"inputs"`
	Environment             types.Map    `tfsdk:"environment"`
}

// ── AttrType maps ─────────────────────────────────────────────────────────────

func versionAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"major":   types.Int64Type,
		"minor":   types.Int64Type,
		"patch":   types.Int64Type,
		"is_test": types.BoolType,
	}
}

func inputAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"name":          types.StringType,
		"label":         types.StringType,
		"type":          types.StringType,
		"default_value": types.StringType,
		"required":      types.BoolType,
		"help_markdown": types.StringType,
		"group_name":    types.StringType,
		"options":       types.MapType{ElemType: types.StringType},
		"visible_rule":  types.StringType,
		"properties":    types.MapType{ElemType: types.StringType},
		"aliases":       types.ListType{ElemType: types.StringType},
		"validation":    types.ObjectType{AttrTypes: inputValidationAttrTypes()},
	}
}

func taskAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"display_name":                types.StringType,
		"task_id":                     types.StringType,
		"task_version":                types.StringType,
		"task_definition_type":        types.StringType,
		"enabled":                     types.BoolType,
		"always_run":                  types.BoolType,
		"continue_on_error":           types.BoolType,
		"condition":                   types.StringType,
		"timeout_in_minutes":          types.Int64Type,
		"retry_count_on_task_failure": types.Int64Type,
		"inputs":                      types.MapType{ElemType: types.StringType},
		"environment":                 types.MapType{ElemType: types.StringType},
	}
}

// ── Expand ────────────────────────────────────────────────────────────────────

func expandTaskGroupFrameworkCreate(ctx context.Context, model *taskGroupModel) (*taskagent.TaskGroupCreateParameter, diag.Diagnostics) {
	var diags diag.Diagnostics

	param := &taskagent.TaskGroupCreateParameter{
		Name:               converter.String(model.Name.ValueString()),
		FriendlyName:       converter.String(model.FriendlyName.ValueString()),
		Category:           converter.String(model.Category.ValueString()),
		Description:        converter.String(model.Description.ValueString()),
		Author:             converter.String(model.Author.ValueString()),
		IconUrl:            converter.String(model.IconURL.ValueString()),
		InstanceNameFormat: converter.String(model.InstanceNameFormat.ValueString()),
	}
	parent, d := taskGroupParentID(model.ParentDefinitionID)
	diags.Append(d...)
	param.ParentDefinitionId = parent

	if !model.RunsOn.IsNull() && !model.RunsOn.IsUnknown() {
		var runsOnList []types.String
		diags.Append(model.RunsOn.ElementsAs(ctx, &runsOnList, false)...)
		runsOn := make([]string, len(runsOnList))
		for i, s := range runsOnList {
			runsOn[i] = s.ValueString()
		}
		param.RunsOn = &runsOn
	}

	if !model.Version.IsNull() && !model.Version.IsUnknown() {
		versionParam, d := expandVersionFramework(ctx, model.Version)
		diags.Append(d...)
		param.Version = versionParam
	}

	if !model.Input.IsNull() && !model.Input.IsUnknown() {
		inputs, d := expandInputsFramework(ctx, model.Input)
		diags.Append(d...)
		param.Inputs = &inputs
	}

	if !model.Task.IsNull() && !model.Task.IsUnknown() {
		tasks, d := expandTasksFramework(ctx, model.Task)
		diags.Append(d...)
		param.Tasks = &tasks
	}

	return param, diags
}

// taskGroupParentID is the parent definition id of a draft, nil when the group is no draft.
func taskGroupParentID(v types.String) (*uuid.UUID, diag.Diagnostics) {
	var diags diag.Diagnostics
	if v.IsNull() || v.IsUnknown() || v.ValueString() == "" {
		return nil, diags
	}
	id, err := uuid.Parse(v.ValueString())
	if err != nil {
		diags.AddError("Invalid parent_definition_id", fmt.Sprintf("%q is not a UUID: %s", v.ValueString(), err))
		return nil, diags
	}
	return &id, diags
}

func expandTaskGroupFrameworkUpdate(ctx context.Context, model *taskGroupModel) (*taskagent.TaskGroupUpdateParameter, diag.Diagnostics) {
	var diags diag.Diagnostics

	param := &taskagent.TaskGroupUpdateParameter{
		Name:               converter.String(model.Name.ValueString()),
		FriendlyName:       converter.String(model.FriendlyName.ValueString()),
		Category:           converter.String(model.Category.ValueString()),
		Description:        converter.String(model.Description.ValueString()),
		Author:             converter.String(model.Author.ValueString()),
		IconUrl:            converter.String(model.IconURL.ValueString()),
		InstanceNameFormat: converter.String(model.InstanceNameFormat.ValueString()),
	}
	if taskGroupHasComment(model.Comment) {
		param.Comment = converter.String(model.Comment.ValueString())
	}
	parent, d := taskGroupParentID(model.ParentDefinitionID)
	diags.Append(d...)
	param.ParentDefinitionId = parent

	if !model.RunsOn.IsNull() && !model.RunsOn.IsUnknown() {
		var runsOnList []types.String
		diags.Append(model.RunsOn.ElementsAs(ctx, &runsOnList, false)...)
		runsOn := make([]string, len(runsOnList))
		for i, s := range runsOnList {
			runsOn[i] = s.ValueString()
		}
		param.RunsOn = &runsOn
	}

	if !model.Version.IsNull() && !model.Version.IsUnknown() {
		versionParam, d := expandVersionFramework(ctx, model.Version)
		diags.Append(d...)
		param.Version = versionParam
	}

	if !model.Input.IsNull() && !model.Input.IsUnknown() {
		inputs, d := expandInputsFramework(ctx, model.Input)
		diags.Append(d...)
		param.Inputs = &inputs
	}

	if !model.Task.IsNull() && !model.Task.IsUnknown() {
		tasks, d := expandTasksFramework(ctx, model.Task)
		diags.Append(d...)
		param.Tasks = &tasks
	}

	return param, diags
}

func expandVersionFramework(ctx context.Context, vList types.List) (*taskagent.TaskVersion, diag.Diagnostics) {
	var diags diag.Diagnostics
	var versions []versionModel
	diags.Append(vList.ElementsAs(ctx, &versions, false)...)
	if diags.HasError() || len(versions) == 0 {
		return nil, diags
	}
	v := versions[0]
	major := int(v.Major.ValueInt64())
	minor := int(v.Minor.ValueInt64())
	patch := int(v.Patch.ValueInt64())
	return &taskagent.TaskVersion{
		Major:  &major,
		Minor:  &minor,
		Patch:  &patch,
		IsTest: converter.Bool(v.IsTest.ValueBool()),
	}, diags
}

func expandInputsFramework(ctx context.Context, iList types.List) ([]taskagent.TaskInputDefinition, diag.Diagnostics) {
	var diags diag.Diagnostics
	var models []inputModel
	diags.Append(iList.ElementsAs(ctx, &models, false)...)

	result := make([]taskagent.TaskInputDefinition, len(models))
	for i, m := range models {
		inp := taskagent.TaskInputDefinition{
			Name:         converter.String(m.Name.ValueString()),
			Label:        converter.String(m.Label.ValueString()),
			Type:         converter.String(m.Type.ValueString()),
			DefaultValue: converter.String(m.DefaultValue.ValueString()),
			Required:     converter.Bool(m.Required.ValueBool()),
			HelpMarkDown: converter.String(m.HelpMarkdown.ValueString()),
			GroupName:    converter.String(m.GroupName.ValueString()),
			VisibleRule:  converter.String(m.VisibleRule.ValueString()),
		}

		if !m.Options.IsNull() && !m.Options.IsUnknown() {
			var opts map[string]string
			diags.Append(m.Options.ElementsAs(ctx, &opts, false)...)
			inp.Options = &opts
		}
		if !m.Properties.IsNull() && !m.Properties.IsUnknown() {
			var props map[string]string
			diags.Append(m.Properties.ElementsAs(ctx, &props, false)...)
			inp.Properties = &props
		}
		if !m.Aliases.IsNull() && !m.Aliases.IsUnknown() {
			var aliases []types.String
			diags.Append(m.Aliases.ElementsAs(ctx, &aliases, false)...)
			al := make([]string, len(aliases))
			for j, a := range aliases {
				al[j] = a.ValueString()
			}
			inp.Aliases = &al
		}
		if !m.Validation.IsNull() && !m.Validation.IsUnknown() {
			var v inputValidationModel
			diags.Append(m.Validation.As(ctx, &v, basetypes.ObjectAsOptions{})...)
			inp.Validation = &distributedtaskcommon.TaskInputValidation{
				Expression: converter.String(v.Expression.ValueString()),
				Message:    converter.String(v.Message.ValueString()),
			}
		}

		result[i] = inp
	}
	return result, diags
}

func expandTasksFramework(ctx context.Context, tList types.List) ([]taskagent.TaskGroupStep, diag.Diagnostics) {
	var diags diag.Diagnostics
	var models []taskStepModel
	diags.Append(tList.ElementsAs(ctx, &models, false)...)

	result := make([]taskagent.TaskGroupStep, len(models))
	for i, m := range models {
		taskID, err := uuid.Parse(m.TaskID.ValueString())
		if err != nil {
			diags.AddError("Invalid task_id", fmt.Sprintf("task[%d].task_id is not a valid UUID: %s", i, err.Error()))
			continue
		}
		timeout := int(m.TimeoutInMinutes.ValueInt64())
		retry := int(m.RetryCountOnTaskFailure.ValueInt64())

		step := taskagent.TaskGroupStep{
			DisplayName:     converter.String(m.DisplayName.ValueString()),
			Enabled:         converter.Bool(m.Enabled.ValueBool()),
			AlwaysRun:       converter.Bool(m.AlwaysRun.ValueBool()),
			ContinueOnError: converter.Bool(m.ContinueOnError.ValueBool()),
			Condition:       converter.String(m.Condition.ValueString()),
			Task: &taskagent.TaskDefinitionReference{
				Id:             &taskID,
				VersionSpec:    converter.String(m.TaskVersion.ValueString()),
				DefinitionType: converter.String(m.TaskDefinitionType.ValueString()),
			},
		}
		if timeout > 0 {
			step.TimeoutInMinutes = &timeout
		}
		if retry > 0 {
			step.RetryCountOnTaskFailure = &retry
		}

		if !m.Inputs.IsNull() && !m.Inputs.IsUnknown() {
			var inputs map[string]string
			diags.Append(m.Inputs.ElementsAs(ctx, &inputs, false)...)
			step.Inputs = &inputs
		}
		if !m.Environment.IsNull() && !m.Environment.IsUnknown() {
			var env map[string]string
			diags.Append(m.Environment.ElementsAs(ctx, &env, false)...)
			step.Environment = &env
		}

		result[i] = step
	}
	return result, diags
}
