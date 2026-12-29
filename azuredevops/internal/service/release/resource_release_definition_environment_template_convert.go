package release

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// releaseEnvTemplateModel is the Terraform state model of
// betterado_release_definition_environment_template.
type releaseEnvTemplateModel struct {
	ID          types.String `tfsdk:"id"`
	ProjectID   types.String `tfsdk:"project_id"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	Category    types.String `tfsdk:"category"`
	IconTaskID  types.String `tfsdk:"icon_task_id"`
	IconURI     types.String `tfsdk:"icon_uri"`
	CanDelete   types.Bool   `tfsdk:"can_delete"`
	IsDeleted   types.Bool   `tfsdk:"is_deleted"`
	Environment types.Object `tfsdk:"environment"`
}

// releaseEnvTemplateEnvironmentType is the object type of the template's
// `environment` attribute: exactly one release definition stage.
func releaseEnvTemplateEnvironmentType() types.ObjectType {
	return types.ObjectType{AttrTypes: stageAttrTypes}
}

// releaseEnvTemplateEnvironmentAsList wraps the single `environment` object as the
// one-element stage list the release definition's stage expand and flatten code
// works on. A null or unknown environment becomes a null list.
func releaseEnvTemplateEnvironmentAsList(env types.Object) types.List {
	elem := releaseEnvTemplateEnvironmentType()
	if env.IsNull() || env.IsUnknown() {
		return types.ListNull(elem)
	}
	return types.ListValueMust(elem, []attr.Value{env})
}

// releaseEnvTemplateEnvironmentFromList unwraps the single stage a flatten
// produced back into the `environment` object.
func releaseEnvTemplateEnvironmentFromList(stages types.List) (types.Object, diag.Diagnostics) {
	elems := stages.Elements()
	if len(elems) != 1 {
		var diags diag.Diagnostics
		diags.AddError("Unexpected environment", fmt.Sprintf("expected exactly one environment, got %d", len(elems)))
		return types.ObjectNull(stageAttrTypes), diags
	}
	obj, ok := elems[0].(types.Object)
	if !ok {
		var diags diag.Diagnostics
		diags.AddError("Unexpected environment", fmt.Sprintf("expected an object, got %T", elems[0]))
		return types.ObjectNull(stageAttrTypes), diags
	}
	return obj, nil
}

// expandReleaseEnvTemplate turns the model into the API template. The stage body
// reuses the release definition's stage expansion. category, icon_task_id and the
// stage's name are not sent: the service sets them itself.
func expandReleaseEnvTemplate(ctx context.Context, model *releaseEnvTemplateModel) (*releaseapi.ReleaseDefinitionEnvironmentTemplate, error) {
	envs, err := expandStagesFramework(ctx, releaseEnvTemplateEnvironmentAsList(model.Environment))
	if err != nil {
		return nil, fmt.Errorf("expanding environment: %w", err)
	}
	if len(envs) != 1 {
		return nil, fmt.Errorf("the environment of a template must be known and set")
	}

	// The expansion leaves out the value of a secret that has none, to keep the one an existing definition has
	// stored. A template is always created, so there is none to keep and the empty value is sent as configured.
	if envs[0].Variables != nil {
		for name, v := range *envs[0].Variables {
			if v.Value == nil {
				v.Value = converter.String("")
				(*envs[0].Variables)[name] = v
			}
		}
	}

	tpl := &releaseapi.ReleaseDefinitionEnvironmentTemplate{
		Name:        converter.String(model.Name.ValueString()),
		Description: converter.String(model.Description.ValueString()),
		Environment: &envs[0],
	}
	return tpl, nil
}

// releaseEnvTemplateFlattenVariables reads the variables of a template: the value in existing wins, for a secret and a
// plain variable alike. A template cannot be edited, only replaced, so a value the service shows in another way than it
// was written must not become a difference.
func releaseEnvTemplateFlattenVariables(vars *map[string]releaseapi.ConfigurationVariableValue, existing types.Map) (types.Map, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: variableValueAttrTypes}
	objs := map[string]attr.Value{}
	var diags diag.Diagnostics
	if vars != nil {
		prior := releaseDefinitionVariableModels(existing)
		for name, v := range *vars {
			value := converter.ToString(v.Value, "")
			if p, ok := prior[name]; ok && !p.Value.IsNull() && !p.Value.IsUnknown() {
				value = p.Value.ValueString()
			}
			obj, d := types.ObjectValue(variableValueAttrTypes, map[string]attr.Value{
				"value":          types.StringValue(value),
				"is_secret":      types.BoolValue(converter.ToBool(v.IsSecret, false)),
				"allow_override": types.BoolValue(converter.ToBool(v.AllowOverride, false)),
			})
			diags.Append(d...)
			objs[name] = obj
		}
	}
	result, d := types.MapValue(elemType, objs)
	diags.Append(d...)
	return result, diags
}

func releaseEnvTemplateKnown(s types.String) bool { return !s.IsNull() && !s.IsUnknown() }

// flattenReleaseEnvTemplate maps an API template onto the model. prior carries the
// planned (or prior-state) environment, which the stage flatten uses to keep
// secret variable values the service never returns.
func flattenReleaseEnvTemplate(ctx context.Context, tpl *releaseapi.ReleaseDefinitionEnvironmentTemplate, projectID string, prior types.Object) (releaseEnvTemplateModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	model := releaseEnvTemplateModel{
		ProjectID:   types.StringValue(projectID),
		Name:        types.StringValue(releaseEnvTemplateStringOrEmpty(tpl.Name)),
		Description: types.StringValue(releaseEnvTemplateStringOrEmpty(tpl.Description)),
		Category:    types.StringValue(releaseEnvTemplateStringOrEmpty(tpl.Category)),
		IconURI:     types.StringValue(releaseEnvTemplateStringOrEmpty(tpl.IconUri)),
		CanDelete:   types.BoolValue(tpl.CanDelete != nil && *tpl.CanDelete),
		IsDeleted:   types.BoolValue(tpl.IsDeleted != nil && *tpl.IsDeleted),
		ID:          types.StringValue(""),
		IconTaskID:  types.StringValue(""),
		Environment: types.ObjectNull(stageAttrTypes),
	}
	if tpl.Id != nil {
		model.ID = types.StringValue(tpl.Id.String())
	}
	if tpl.IconTaskId != nil {
		model.IconTaskID = types.StringValue(tpl.IconTaskId.String())
	}
	if tpl.Environment != nil {
		stages, d := flattenStagesFramework(ctx, []releaseapi.ReleaseDefinitionEnvironment{*tpl.Environment}, releaseEnvTemplateEnvironmentAsList(prior), releaseEnvTemplateFlattenVariables)
		diags.Append(d...)
		if !diags.HasError() {
			env, d := releaseEnvTemplateEnvironmentFromList(stages)
			diags.Append(d...)
			model.Environment = env
		}
	}
	return model, diags
}

func releaseEnvTemplateStringOrEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
