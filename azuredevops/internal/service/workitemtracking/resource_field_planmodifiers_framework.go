package workitemtracking

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// ── Plan modifiers ─────────────────────────────────────────────────────────────

// fieldRequiresReplace is a bool plan modifier that forces replacement when the value changes.
type fieldBoolRequiresReplace struct{}

func (m fieldBoolRequiresReplace) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m fieldBoolRequiresReplace) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m fieldBoolRequiresReplace) PlanModifyBool(_ context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

// fieldStringRequiresReplace is a String plan modifier that forces replacement when value changes.
type fieldStringRequiresReplace struct{}

func (m fieldStringRequiresReplace) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m fieldStringRequiresReplace) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m fieldStringRequiresReplace) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

// fieldBoolUseStateForUnknown copies the prior state value when the plan value is unknown.
type fieldBoolUseStateForUnknown struct{}

func (m fieldBoolUseStateForUnknown) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m fieldBoolUseStateForUnknown) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m fieldBoolUseStateForUnknown) PlanModifyBool(_ context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// fieldStringUseStateForUnknown copies the prior state value when the plan value is unknown.
type fieldStringUseStateForUnknown struct{}

func (m fieldStringUseStateForUnknown) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m fieldStringUseStateForUnknown) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m fieldStringUseStateForUnknown) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// fieldListUseStateForUnknown copies the prior state list value when the plan value is unknown.
type fieldListUseStateForUnknown struct{}

func (m fieldListUseStateForUnknown) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m fieldListUseStateForUnknown) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m fieldListUseStateForUnknown) PlanModifyList(_ context.Context, req planmodifier.ListRequest, resp *planmodifier.ListResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// fieldIsDeletedPlanModifier keeps is_deleted at its prior value, except that a field
// found soft-deleted is planned back to false so the next apply restores it.
type fieldIsDeletedPlanModifier struct{}

func (m fieldIsDeletedPlanModifier) Description(_ context.Context) string {
	return "plans a restore when the field is found deleted, otherwise uses the prior state value"
}

func (m fieldIsDeletedPlanModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m fieldIsDeletedPlanModifier) PlanModifyBool(_ context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if req.State.Raw.IsNull() || req.StateValue.IsNull() || req.StateValue.IsUnknown() {
		return
	}
	if req.StateValue.ValueBool() {
		resp.PlanValue = types.BoolValue(false)
		return
	}
	if req.PlanValue.IsUnknown() {
		resp.PlanValue = req.StateValue
	}
}
