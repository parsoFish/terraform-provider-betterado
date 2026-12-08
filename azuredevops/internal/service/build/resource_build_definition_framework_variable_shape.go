package build

// resource_build_definition_framework_variable_shape.go — a state written by 2.0.2 spells every
// attribute of a `variable` block out (`is_secret = false`, `allow_override = true`, `value = ""`,
// `secret_value = ""`), while a configuration names only what it means. A set element cannot
// carry a schema default, so the plan would show the variable set as changed. The change is in
// spelling only, so ModifyPlan plans the state itself: no write of the whole definition (a new
// revision) to a service that already holds exactly that, and nothing "known after apply".

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// ModifyPlan plans nothing when the configuration differs from state only in how the variable
// blocks are spelled: the plan is the state, so the service is not written to and nothing shows
// as "known after apply".
func (r *BuildDefinitionResource) ModifyPlan(_ context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	if bdFwOnlyVariableSpellingChanged(req.Plan.Raw, req.State.Raw) && !req.Plan.Raw.Equal(req.State.Raw) {
		resp.Plan.Raw = req.State.Raw.Copy()
	}
}

const bdFwVariableAttr = "variable"

// bdFwOnlyVariableSpellingChanged reports whether the plan differs from the state in nothing but
// the way the variable blocks are written: every other attribute is equal or still to be
// computed, and the variables mean the same (same names, secrecy, override flag and value).
func bdFwOnlyVariableSpellingChanged(plan, state tftypes.Value) bool {
	planAttrs, stateAttrs := map[string]tftypes.Value{}, map[string]tftypes.Value{}
	if plan.As(&planAttrs) != nil || state.As(&stateAttrs) != nil {
		return false
	}
	for name, p := range planAttrs {
		if name == bdFwVariableAttr {
			continue
		}
		s, ok := stateAttrs[name]
		if !ok || !bdFwEqualOrComputed(p, s) {
			return false
		}
	}
	planVars, ok := bdFwEffectiveVariables(planAttrs[bdFwVariableAttr])
	if !ok {
		return false
	}
	stateVars, ok := bdFwEffectiveVariables(stateAttrs[bdFwVariableAttr])
	if !ok || len(planVars) != len(stateVars) {
		return false
	}
	for name, p := range planVars {
		if s, found := stateVars[name]; !found || s != p {
			return false
		}
	}
	return true
}

// bdFwEqualOrComputed reports whether a planned value equals the stored one, or differs from it
// only where the plan says "known after apply".
func bdFwEqualOrComputed(plan, state tftypes.Value) bool {
	if plan.Equal(state) {
		return true
	}
	if !plan.IsKnown() {
		return true
	}
	diffs, err := plan.Diff(state)
	if err != nil || len(diffs) == 0 {
		return err == nil
	}
	for _, d := range diffs {
		if d.Value1 == nil || d.Value1.IsKnown() {
			return false
		}
	}
	return true
}

// bdFwEffectiveVariable is what a variable block means to the service.
type bdFwEffectiveVariable struct {
	isSecret      bool
	allowOverride bool
	value         string
}

// bdFwEffectiveVariables reads the variable blocks of a value as the service would receive
// them, by name. It reports false when a value is not yet known or the shape is unexpected.
func bdFwEffectiveVariables(v tftypes.Value) (map[string]bdFwEffectiveVariable, bool) {
	out := map[string]bdFwEffectiveVariable{}
	if v.IsNull() {
		return out, true
	}
	if !v.IsFullyKnown() {
		return nil, false
	}
	var elems []tftypes.Value
	if v.As(&elems) != nil {
		return nil, false
	}
	for _, e := range elems {
		var attrs map[string]tftypes.Value
		if e.As(&attrs) != nil {
			return nil, false
		}
		var name string
		if attrs["name"].As(&name) != nil {
			return nil, false
		}
		ev := bdFwEffectiveVariable{allowOverride: true}
		if !bdFwVariableBoolOr(attrs["is_secret"], &ev.isSecret) || !bdFwVariableBoolOr(attrs["allow_override"], &ev.allowOverride) {
			return nil, false
		}
		valueAttr := "value"
		if ev.isSecret {
			valueAttr = "secret_value"
		}
		if !bdFwVariableStringOr(attrs[valueAttr], &ev.value) {
			return nil, false
		}
		out[name] = ev
	}
	return out, true
}

// bdFwVariableBoolOr and bdFwVariableStringOr leave dst alone when the value is null; they report
// false when the value is not of the type.
func bdFwVariableBoolOr(v tftypes.Value, dst *bool) bool {
	return v.IsNull() || v.As(dst) == nil
}

func bdFwVariableStringOr(v tftypes.Value, dst *string) bool {
	return v.IsNull() || v.As(dst) == nil
}
