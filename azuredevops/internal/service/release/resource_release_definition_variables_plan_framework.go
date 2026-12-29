package release

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// releaseDefinitionVariableScope is one set of variables: those of the definition (number is 0) or of a stage.
type releaseDefinitionVariableScope struct {
	stage  types.String
	number int // of the stage, from 1; 0 for the definition
	vars   map[string]variableValueModel
}

// label names a variable of the scope in a message.
func (s releaseDefinitionVariableScope) label(name string) string {
	switch {
	case s.number == 0:
		return name
	case s.stage.IsUnknown():
		return fmt.Sprintf("%s (stage %d, whose name is not known yet)", name, s.number)
	}
	return fmt.Sprintf("%s (stage %q)", name, s.stage.ValueString())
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
	names, _ := releaseDefinitionStageNamesAndIDs(stages)
	for i, v := range stages.Elements() {
		scope := releaseDefinitionVariableScope{stage: names[i], number: i + 1}
		if stage, ok := v.(types.Object); ok {
			if stageVars, ok := stage.Attributes()["variables"].(types.Map); ok {
				scope.vars = releaseDefinitionVariableModels(stageVars)
			}
		}
		scopes = append(scopes, scope)
	}
	return scopes, diags
}

// releaseDefinitionPriorScope finds the state's variables for the planned scope at index i; ok is false for a new stage.
func releaseDefinitionPriorScope(planned, prior []releaseDefinitionVariableScope, i int) (scope releaseDefinitionVariableScope, ok bool) {
	if len(prior) == 0 {
		return scope, false
	}
	if i == 0 {
		return prior[0], true
	}
	stages := func(scopes []releaseDefinitionVariableScope) (names []types.String) {
		for _, s := range scopes[1:] {
			names = append(names, s.stage)
		}
		return names
	}
	at := releaseDefinitionPriorStage(stages(planned), stages(prior), i-1)
	if at < 0 {
		return scope, false
	}
	return prior[at+1], true
}

// releaseDefinitionWarnVariables warns about every secret that is saved without a value, saying what becomes of it, and
// about every value that is emptied only because the configuration leaves `value` out. `value` is Sensitive for every
// variable, so the plan itself hides both, and generated configuration leaves it out of every variable. isNew says that
// the definition is created, also as a replacement, and so starts without any stored secret.
func releaseDefinitionWarnVariables(ctx context.Context, req resource.ModifyPlanRequest, isNew bool) diag.Diagnostics {
	planned, diags := releaseDefinitionVariableScopes(ctx, req.Plan)
	configured, d := releaseDefinitionVariableScopes(ctx, req.Config)
	diags.Append(d...)
	var prior []releaseDefinitionVariableScope
	if !req.State.Raw.IsNull() {
		prior, d = releaseDefinitionVariableScopes(ctx, req.State)
		diags.Append(d...)
	}
	if diags.HasError() {
		return diags
	}

	var notStored, wasPlain, wasKnown, unknown, emptied []string
	unknownStage := slices.ContainsFunc(planned, func(s releaseDefinitionVariableScope) bool { return s.stage.IsUnknown() })
	for i, scope := range planned {
		before, found := releaseDefinitionPriorScope(planned, prior, i)
		for name, v := range scope.vars {
			if v.Value.IsUnknown() || v.IsSecret.IsUnknown() || v.Value.ValueString() != "" {
				continue
			}
			was, existed := before.vars[name]
			label := scope.label(name)
			switch {
			case v.IsSecret.ValueBool() && !isNew && !found && unknownStage: // it may be a stage there is, renamed
				unknown = append(unknown, label)
			case v.IsSecret.ValueBool() && (isNew || !existed):
				notStored = append(notStored, label)
			case v.IsSecret.ValueBool() && !was.IsSecret.ValueBool():
				wasPlain = append(wasPlain, label)
			case v.IsSecret.ValueBool() && was.Value.ValueString() != "":
				wasKnown = append(wasKnown, label)
			case v.IsSecret.ValueBool():
				unknown = append(unknown, label)
			case existed && (was.IsSecret.ValueBool() || was.Value.ValueString() != "") && i < len(configured):
				if c, ok := configured[i].vars[name]; ok && c.Value.IsNull() {
					emptied = append(emptied, label)
				}
			}
		}
	}

	warn := func(names []string, summary, detail string) {
		if len(names) > 0 {
			sort.Strings(names)
			diags.AddWarning(summary, fmt.Sprintf(detail, strings.Join(names, ", ")))
		}
	}
	lost := "These secret variables are new, or in a stage that is saved as a new one, and the configuration sets no `value` for them, so they have no stored secret: %s. Set `value` for each of them."
	if isNew && len(prior) > 0 {
		lost = "The release definition is replaced by a new one, which has no stored secret. The secrets of these variables are lost, " +
			"because Terraform has no `value` for them: %s. Set `value` for each of them before applying."
	}
	warn(notStored, "Secret variables will be created without a value", lost)
	warn(wasPlain, "Variables become secret without a value",
		"These variables are not secret now and become secret, and the configuration sets no `value` for them: %s. "+
			"Their present value is not sent, so assume that it is lost. Set `value` for each of them.")
	warn(wasKnown, "An empty value does not clear a stored secret",
		"The value of these secret variables goes from one that Terraform has set to none: %s.\n\n"+
			"Terraform never sends an empty secret, so this does not clear the secret that Azure DevOps has stored. To clear it, delete the "+
			"variable from the configuration or set another value. Azure DevOps kept the stored secret when this was checked after an import; "+
			"to be certain of what is stored, set `value`.")
	warn(unknown, "Secret variables will be saved without a value",
		"Terraform does not know the value of these secret variables: %s. Azure DevOps never returns secret values, so this is "+
			"the case after an import, and whenever `value` is unset or empty in the configuration.\n\n"+
			"This update saves the whole release definition and sends these secrets with no value, not with an empty one. Azure DevOps "+
			"kept the stored secrets when this was checked after an import. To be certain of what is stored, set `value` for each of them, or keep them in a variable group.")
	warn(emptied, "Variable values will be emptied",
		"These variables have a value now, and the configuration sets no `value` for them, which means an empty string: %s.\n\n"+
			"Configuration written by `terraform plan -generate-config-out` leaves out the value of every variable, because `value` is "+
			"sensitive. Set `value` to keep each one, or to \"\" to empty it without this warning.")
	return diags
}
