package wiki

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
)

// wikiRequiresReplaceModifier forces resource replacement when the string
// attribute changes (a ForceNew, as in provider 2.0.2).
type wikiRequiresReplaceModifier struct{}

func wikiRequiresReplace() planmodifier.String { return wikiRequiresReplaceModifier{} }

func (m wikiRequiresReplaceModifier) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m wikiRequiresReplaceModifier) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m wikiRequiresReplaceModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

// wikiUseStateForUnknownModifier keeps the prior state value when the plan
// value is unknown (prevents perpetual diffs for computed-only attributes).
type wikiUseStateForUnknownModifier struct{}

func wikiUseStateForUnknown() planmodifier.String { return wikiUseStateForUnknownModifier{} }

func (m wikiUseStateForUnknownModifier) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m wikiUseStateForUnknownModifier) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m wikiUseStateForUnknownModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}
