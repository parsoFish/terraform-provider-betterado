package policybase

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// ── Static defaults ──────────────────────────────────────────────────────────

type staticBoolDefault struct{ value bool }

// StaticBool is the default of a bool attribute.
func StaticBool(v bool) defaults.Bool { return staticBoolDefault{value: v} }

func (d staticBoolDefault) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %v", d.value)
}

func (d staticBoolDefault) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("defaults to `%v`", d.value)
}

func (d staticBoolDefault) DefaultBool(_ context.Context, _ defaults.BoolRequest, resp *defaults.BoolResponse) {
	resp.PlanValue = types.BoolValue(d.value)
}

type staticInt64Default struct{ value int64 }

// StaticInt64 is the default of an int64 attribute.
func StaticInt64(v int64) defaults.Int64 { return staticInt64Default{value: v} }

func (d staticInt64Default) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %d", d.value)
}

func (d staticInt64Default) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("defaults to `%d`", d.value)
}

func (d staticInt64Default) DefaultInt64(_ context.Context, _ defaults.Int64Request, resp *defaults.Int64Response) {
	resp.PlanValue = types.Int64Value(d.value)
}

type staticStringDefault struct{ value string }

// StaticString is the default of a string attribute.
func StaticString(v string) defaults.String { return staticStringDefault{value: v} }

func (d staticStringDefault) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %q", d.value)
}

func (d staticStringDefault) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("defaults to `%q`", d.value)
}

func (d staticStringDefault) DefaultString(_ context.Context, _ defaults.StringRequest, resp *defaults.StringResponse) {
	resp.PlanValue = types.StringValue(d.value)
}

type emptyStringListDefault struct{ description string }

// EmptyStringList is the default of a list of strings attribute: the empty
// list. Without it, omitting the attribute from the configuration marks the
// planned value unknown, which a read of the plan cannot handle.
func EmptyStringList(description string) defaults.List {
	return emptyStringListDefault{description: description}
}

func (d emptyStringListDefault) Description(_ context.Context) string { return d.description }

func (d emptyStringListDefault) MarkdownDescription(_ context.Context) string { return d.description }

func (emptyStringListDefault) DefaultList(ctx context.Context, _ defaults.ListRequest, resp *defaults.ListResponse) {
	listVal, diags := types.ListValueFrom(ctx, types.StringType, []string{})
	resp.Diagnostics.Append(diags...)
	resp.PlanValue = listVal
}

// ── Plan modifiers ───────────────────────────────────────────────────────────

// useStateForUnknownModifier uses the prior state value when the plan value is
// unknown.
type useStateForUnknownModifier struct{}

func (useStateForUnknownModifier) Description(_ context.Context) string {
	return "use prior state value when unknown"
}

func (useStateForUnknownModifier) MarkdownDescription(_ context.Context) string {
	return "use prior state value when unknown"
}

func (useStateForUnknownModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// requiresReplaceModifier marks the resource for replacement when the
// attribute changes.
type requiresReplaceModifier struct{}

func (requiresReplaceModifier) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (requiresReplaceModifier) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (requiresReplaceModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

// ── Coercions of decoded JSON ────────────────────────────────────────────────

// boolCoerce converts a decoded JSON value to a bool; anything else is false.
func boolCoerce(v interface{}) bool {
	switch b := v.(type) {
	case bool:
		return b
	case float64:
		return b != 0
	}
	return false
}

// int64Coerce converts a decoded JSON number to an int64; anything else is 0.
func int64Coerce(v interface{}) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int:
		return int64(n)
	case int64:
		return n
	}
	return 0
}

// stringCoerce renders a decoded JSON value as a string; nil is empty.
func stringCoerce(v interface{}) string {
	if v == nil {
		return ""
	}
	return fmt.Sprintf("%v", v)
}

// BoolCoerce, Int64Coerce and StringCoerce expose the coercions to the types'
// own Decode functions.
func BoolCoerce(v interface{}) bool { return boolCoerce(v) }

// Int64Coerce converts a decoded JSON number to an int64; anything else is 0.
func Int64Coerce(v interface{}) int64 { return int64Coerce(v) }

// StringCoerce renders a decoded JSON value as a string; nil is empty.
func StringCoerce(v interface{}) string { return stringCoerce(v) }
