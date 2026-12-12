package graph

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
)

// ── Plan modifier helpers ─────────────────────────────────────────────────────

// groupRequiresReplaceModifier marks a string attribute for replacement when
// its value changes (a ForceNew, as in provider 2.0.2).
type groupRequiresReplaceModifier struct{}

func groupRequiresReplace() planmodifier.String { return groupRequiresReplaceModifier{} }
func (m groupRequiresReplaceModifier) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m groupRequiresReplaceModifier) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m groupRequiresReplaceModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	// A computed value the framework marked unknown because another attribute
	// changed is not a change of this one; an unknown value that comes from
	// configuration (a reference to a resource being replaced) is.
	if req.PlanValue.IsUnknown() && req.ConfigValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

// groupUseStateForUnknownModifier copies the prior state string value when the
// plan value is unknown (prevents perpetual diffs for computed-only attributes).
type groupUseStateForUnknownModifier struct{}

func groupUseStateForUnknown() planmodifier.String { return groupUseStateForUnknownModifier{} }
func (m groupUseStateForUnknownModifier) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m groupUseStateForUnknownModifier) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m groupUseStateForUnknownModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// groupSetUseStateForUnknownModifier copies the prior state set value when the
// plan value is unknown.
type groupSetUseStateForUnknownModifier struct{}

func groupSetUseStateForUnknown() planmodifier.Set { return groupSetUseStateForUnknownModifier{} }
func (m groupSetUseStateForUnknownModifier) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m groupSetUseStateForUnknownModifier) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m groupSetUseStateForUnknownModifier) PlanModifySet(_ context.Context, req planmodifier.SetRequest, resp *planmodifier.SetResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}
