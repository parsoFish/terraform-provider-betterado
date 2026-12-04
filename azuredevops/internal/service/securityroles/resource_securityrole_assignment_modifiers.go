package securityroles

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
)

// ── Inline plan modifiers ─────────────────────────────────────────────────────

// sraRequiresReplace forces replacement when a non-null prior value changes.
func sraRequiresReplace() planmodifier.String {
	return sraRequiresReplaceModifier{fold: false}
}

// sraRequiresReplaceFold is sraRequiresReplace but ignores letter case, for
// UUID attributes the API returns in a different case than the configuration.
func sraRequiresReplaceFold() planmodifier.String {
	return sraRequiresReplaceModifier{fold: true}
}

type sraRequiresReplaceModifier struct {
	fold bool
}

func (m sraRequiresReplaceModifier) Description(_ context.Context) string {
	return "Forces replacement when the value changes."
}

func (m sraRequiresReplaceModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m sraRequiresReplaceModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	// An unknown plan value (a dependency being replaced) also replaces.
	if m.fold && !req.PlanValue.IsUnknown() {
		if !strings.EqualFold(req.PlanValue.ValueString(), req.StateValue.ValueString()) {
			resp.RequiresReplace = true
		}
		return
	}
	if !req.PlanValue.Equal(req.StateValue) {
		resp.RequiresReplace = true
	}
}

func sraUseStateForUnknown() planmodifier.String {
	return sraUseStateForUnknownModifier{}
}

type sraUseStateForUnknownModifier struct{}

func (m sraUseStateForUnknownModifier) Description(_ context.Context) string {
	return "Use state value when plan value is unknown."
}

func (m sraUseStateForUnknownModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m sraUseStateForUnknownModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}
