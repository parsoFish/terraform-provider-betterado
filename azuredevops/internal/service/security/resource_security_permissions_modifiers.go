package security

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// ── Inline plan modifiers ─────────────────────────────────────────────────────

func spRequiresReplaceString() planmodifier.String {
	return spRequiresReplaceStringModifier{}
}

type spRequiresReplaceStringModifier struct{}

func (m spRequiresReplaceStringModifier) Description(_ context.Context) string {
	return "Forces replacement when the value changes."
}

func (m spRequiresReplaceStringModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m spRequiresReplaceStringModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.StateValue.IsNull() && !req.PlanValue.Equal(req.StateValue) {
		resp.RequiresReplace = true
	}
}

func spUseStateForUnknownString() planmodifier.String {
	return spUseStateForUnknownStringModifier{}
}

type spUseStateForUnknownStringModifier struct{}

func (m spUseStateForUnknownStringModifier) Description(_ context.Context) string {
	return "Use state value when plan value is unknown."
}

func (m spUseStateForUnknownStringModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m spUseStateForUnknownStringModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

func spStaticBool(val bool) defaults.Bool {
	return spStaticBoolDefault{value: val}
}

type spStaticBoolDefault struct {
	value bool
}

func (d spStaticBoolDefault) Description(_ context.Context) string {
	return fmt.Sprintf("Defaults to %v.", d.value)
}

func (d spStaticBoolDefault) MarkdownDescription(ctx context.Context) string {
	return d.Description(ctx)
}

func (d spStaticBoolDefault) DefaultBool(_ context.Context, _ defaults.BoolRequest, resp *defaults.BoolResponse) {
	resp.PlanValue = types.BoolValue(d.value)
}
