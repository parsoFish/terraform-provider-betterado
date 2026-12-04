package git

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// ---- plan-modifier / default helpers ----------------------------------------

type gitStringDefault struct{ value string }

func gitDefaultString(v string) defaults.String { return gitStringDefault{v} }
func (d gitStringDefault) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %q", d.value)
}

func (d gitStringDefault) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("defaults to %q", d.value)
}

func (d gitStringDefault) DefaultString(_ context.Context, _ defaults.StringRequest, resp *defaults.StringResponse) {
	resp.PlanValue = types.StringValue(d.value)
}

type gitBoolDefault struct{ value bool }

func gitDefaultBool(v bool) defaults.Bool { return gitBoolDefault{v} }
func (d gitBoolDefault) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %v", d.value)
}

func (d gitBoolDefault) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("defaults to %v", d.value)
}

func (d gitBoolDefault) DefaultBool(_ context.Context, _ defaults.BoolRequest, resp *defaults.BoolResponse) {
	resp.PlanValue = types.BoolValue(d.value)
}

type gitUseStateString struct{}

func gitStateString() planmodifier.String { return gitUseStateString{} }
func (m gitUseStateString) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m gitUseStateString) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m gitUseStateString) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() || req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

type gitUseStateBoolMod struct{}

func gitStateBool() planmodifier.Bool { return gitUseStateBoolMod{} }
func (m gitUseStateBoolMod) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m gitUseStateBoolMod) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m gitUseStateBoolMod) PlanModifyBool(_ context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if !req.PlanValue.IsUnknown() || req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

type gitUseStateInt64Mod struct{}

func gitStateInt64() planmodifier.Int64 { return gitUseStateInt64Mod{} }
func (m gitUseStateInt64Mod) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m gitUseStateInt64Mod) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m gitUseStateInt64Mod) PlanModifyInt64(_ context.Context, req planmodifier.Int64Request, resp *planmodifier.Int64Response) {
	if !req.PlanValue.IsUnknown() || req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

type gitRequiresReplaceMod struct{}

func gitRequiresReplace() planmodifier.String { return gitRequiresReplaceMod{} }
func (m gitRequiresReplaceMod) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m gitRequiresReplaceMod) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m gitRequiresReplaceMod) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() || req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

type gitRequiresReplaceBoolMod struct{}

func gitRequiresReplaceBool() planmodifier.Bool { return gitRequiresReplaceBoolMod{} }
func (m gitRequiresReplaceBoolMod) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m gitRequiresReplaceBoolMod) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m gitRequiresReplaceBoolMod) PlanModifyBool(_ context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if req.StateValue.IsNull() || req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

type gitRequiresReplaceInt64Mod struct{}

func gitRequiresReplaceInt64() planmodifier.Int64 { return gitRequiresReplaceInt64Mod{} }
func (m gitRequiresReplaceInt64Mod) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m gitRequiresReplaceInt64Mod) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m gitRequiresReplaceInt64Mod) PlanModifyInt64(_ context.Context, req planmodifier.Int64Request, resp *planmodifier.Int64Response) {
	if req.StateValue.IsNull() || req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}
