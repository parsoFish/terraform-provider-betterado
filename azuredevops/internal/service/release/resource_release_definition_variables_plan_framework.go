package release

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// releaseDefinitionVariableScope is one set of variables: those of the definition (stage is "") or of a stage.
type releaseDefinitionVariableScope struct {
	stage string
	vars  map[string]variableValueModel
}

// label names a variable of the scope in a message.
func (s releaseDefinitionVariableScope) label(name string) string {
	if s.stage == "" {
		return name
	}
	return fmt.Sprintf("%s (stage %q)", name, s.stage)
}

// attributeGetter is what a plan, a state and a configuration have in common.
type attributeGetter interface {
	GetAttribute(ctx context.Context, p path.Path, target any) diag.Diagnostics
}

// releaseDefinitionVariableScopes lists the variables of the definition, then those of each stage in order.
func releaseDefinitionVariableScopes(ctx context.Context, from attributeGetter) ([]releaseDefinitionVariableScope, diag.Diagnostics) {
	var vars types.Map
	var stages types.List
	diags := from.GetAttribute(ctx, path.Root("variables"), &vars)
	diags.Append(from.GetAttribute(ctx, path.Root("stages"), &stages)...)
	if diags.HasError() {
		return nil, diags
	}
	scopes := []releaseDefinitionVariableScope{{vars: releaseDefinitionVariableModels(vars)}}
	for _, v := range stages.Elements() {
		var scope releaseDefinitionVariableScope
		if stage, ok := v.(types.Object); ok {
			if name, ok := stage.Attributes()["name"].(types.String); ok {
				scope.stage = name.ValueString()
			}
			if stageVars, ok := stage.Attributes()["variables"].(types.Map); ok {
				scope.vars = releaseDefinitionVariableModels(stageVars)
			}
		}
		scopes = append(scopes, scope)
	}
	return scopes, diags
}

// releaseDefinitionPriorScope finds the state's variables for the planned scope at index i: the stage of the same name,
// else the stage at the same place when its name is gone from the plan (a renamed stage).
func releaseDefinitionPriorScope(planned, prior []releaseDefinitionVariableScope, i int) releaseDefinitionVariableScope {
	if i == 0 {
		return prior[0]
	}
	for _, s := range prior[1:] {
		if s.stage == planned[i].stage {
			return s
		}
	}
	if i < len(prior) {
		for _, s := range planned[1:] {
			if s.stage == prior[i].stage {
				return releaseDefinitionVariableScope{}
			}
		}
		return prior[i]
	}
	return releaseDefinitionVariableScope{}
}

// releaseDefinitionWarnVariables warns when the update being planned saves secrets whose value Terraform does not know,
// and when it empties a value only because the configuration leaves `value` out. `value` is Sensitive for every
// variable, so the plan itself hides both, and generated configuration leaves it out of every variable.
func releaseDefinitionWarnVariables(ctx context.Context, req resource.ModifyPlanRequest) diag.Diagnostics {
	planned, diags := releaseDefinitionVariableScopes(ctx, req.Plan)
	prior, d := releaseDefinitionVariableScopes(ctx, req.State)
	diags.Append(d...)
	configured, d := releaseDefinitionVariableScopes(ctx, req.Config)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}

	var unknown, emptied []string
	for i, scope := range planned {
		before := releaseDefinitionPriorScope(planned, prior, i)
		for name, v := range scope.vars {
			if v.Value.IsUnknown() || v.IsSecret.IsUnknown() || v.Value.ValueString() != "" {
				continue
			}
			if v.IsSecret.ValueBool() {
				unknown = append(unknown, scope.label(name))
				continue
			}
			if i >= len(configured) {
				continue
			}
			if c, ok := configured[i].vars[name]; !ok || !c.Value.IsNull() {
				continue
			}
			if was, ok := before.vars[name]; ok && (was.IsSecret.ValueBool() || was.Value.ValueString() != "") {
				emptied = append(emptied, scope.label(name))
			}
		}
	}
	sort.Strings(unknown)
	sort.Strings(emptied)

	if len(unknown) > 0 {
		diags.AddWarning("Secret variables will be saved without a value",
			fmt.Sprintf("Terraform does not know the value of these secret variables: %s. Azure DevOps never returns secret values, so this is "+
				"the case after an import, and whenever `value` is unset or empty in the configuration.\n\n"+
				"This update saves the whole release definition and sends these secrets with no value, not with an empty one. Azure DevOps is expected "+
				"to keep the secret it has stored. To be certain, set `value` for each of them, or keep them in a variable group.",
				strings.Join(unknown, ", ")))
	}
	if len(emptied) > 0 {
		diags.AddWarning("Variable values will be emptied",
			fmt.Sprintf("These variables have a value now, and the configuration sets no `value` for them, which means an empty string: %s.\n\n"+
				"Configuration written by `terraform plan -generate-config-out` leaves out the value of every variable, because `value` is "+
				"sensitive. Set `value` to keep each one, or to \"\" to empty it without this warning.",
				strings.Join(emptied, ", ")))
	}
	return diags
}
