package workitemtrackingprocess

// resource_group_plan.go — plan modifier for the inline control list of
// betterado_workitemtrackingprocess_group.

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// groupControlsRequireReplace replaces the group when the planned inline
// controls differ from the stored ones. The group update endpoints
// (UpdateGroup, MoveGroupToPage) carry no controls: an edited list could only be
// ignored and then fail the post-apply consistency check, so a changed list
// creates the group again with the new controls.
type groupControlsRequireReplace struct{}

func (groupControlsRequireReplace) Description(_ context.Context) string {
	return "changing the controls replaces the group"
}

func (groupControlsRequireReplace) MarkdownDescription(_ context.Context) string {
	return "changing the controls replaces the group"
}

func (groupControlsRequireReplace) PlanModifyList(_ context.Context, req planmodifier.ListRequest, resp *planmodifier.ListResponse) {
	// Create (no state) and destroy (no plan) never replace.
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	if !groupPlanMatchesState(req.PlanValue, req.ConfigValue, req.StateValue) {
		resp.RequiresReplace = true
	}
}

// groupPlanMatchesState reports whether the planned value equals the stored one.
// A planned value that is unknown only because it is computed (its configuration
// is known) matches: the provider fills it on apply. Unknown configuration cannot
// be judged and counts as a change, as for a stock RequiresReplace. cfg may be
// nil where the configuration has no counterpart (a default filled in the plan).
func groupPlanMatchesState(plan, cfg, state attr.Value) bool {
	if plan == nil || state == nil {
		return plan == state
	}
	if plan.IsUnknown() {
		return cfg == nil || !cfg.IsUnknown()
	}
	if plan.IsNull() {
		return state.IsNull() || groupIsEmptyCollection(state)
	}
	if state.IsNull() || state.IsUnknown() {
		return groupIsEmptyCollection(plan) && state.IsNull()
	}

	switch p := plan.(type) {
	case types.List:
		s, ok := state.(types.List)
		if !ok || len(p.Elements()) != len(s.Elements()) {
			return false
		}
		cfgElems := groupConfigElements(cfg)
		for i, pe := range p.Elements() {
			if !groupPlanMatchesState(pe, groupAt(cfgElems, i), s.Elements()[i]) {
				return false
			}
		}
		return true
	case types.Object:
		s, ok := state.(types.Object)
		if !ok {
			return false
		}
		cfgAttrs := groupConfigAttributes(cfg)
		for name, pa := range p.Attributes() {
			sa, found := s.Attributes()[name]
			if !found {
				return false
			}
			if !groupPlanMatchesState(pa, cfgAttrs[name], sa) {
				return false
			}
		}
		return true
	default:
		return plan.Equal(state)
	}
}

func groupIsEmptyCollection(v attr.Value) bool {
	switch c := v.(type) {
	case types.List:
		return !c.IsNull() && !c.IsUnknown() && len(c.Elements()) == 0
	case types.Map:
		return !c.IsNull() && !c.IsUnknown() && len(c.Elements()) == 0
	}
	return false
}

func groupConfigElements(cfg attr.Value) []attr.Value {
	if l, ok := cfg.(types.List); ok && !l.IsNull() && !l.IsUnknown() {
		return l.Elements()
	}
	return nil
}

func groupConfigAttributes(cfg attr.Value) map[string]attr.Value {
	if o, ok := cfg.(types.Object); ok && !o.IsNull() && !o.IsUnknown() {
		return o.Attributes()
	}
	return nil
}

func groupAt(elems []attr.Value, i int) attr.Value {
	if i < len(elems) {
		return elems[i]
	}
	return nil
}
