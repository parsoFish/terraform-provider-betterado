package permissions

// permissions_plan_modifiers.go holds the plan modifiers and defaults the typed permissions
// resources share.

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// ppRequiresReplaceString forces resource replacement when a string attribute changes.
func ppRequiresReplaceString() planmodifier.String {
	return ppRequiresReplaceStringModifier{}
}

type ppRequiresReplaceStringModifier struct{}

func (m ppRequiresReplaceStringModifier) Description(_ context.Context) string {
	return "Forces replacement when the value changes."
}

func (m ppRequiresReplaceStringModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m ppRequiresReplaceStringModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.StateValue.IsNull() && !req.PlanValue.Equal(req.StateValue) {
		resp.RequiresReplace = true
	}
}

// ppUseStateForUnknownString keeps the prior state value when the plan value is unknown (computed).
func ppUseStateForUnknownString() planmodifier.String {
	return ppUseStateForUnknownStringModifier{}
}

type ppUseStateForUnknownStringModifier struct{}

func (m ppUseStateForUnknownStringModifier) Description(_ context.Context) string {
	return "Use state value when plan value is unknown."
}

func (m ppUseStateForUnknownStringModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m ppUseStateForUnknownStringModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// ppStaticBool provides a schema default value for a bool attribute.
func ppStaticBool(val bool) defaults.Bool {
	return ppStaticBoolDefault{value: val}
}

type ppStaticBoolDefault struct {
	value bool
}

func (d ppStaticBoolDefault) Description(_ context.Context) string {
	return fmt.Sprintf("Defaults to %v.", d.value)
}

func (d ppStaticBoolDefault) MarkdownDescription(ctx context.Context) string {
	return d.Description(ctx)
}

func (d ppStaticBoolDefault) DefaultBool(_ context.Context, _ defaults.BoolRequest, resp *defaults.BoolResponse) {
	resp.PlanValue = types.BoolValue(d.value)
}

// ppStaticStringDefault provides a schema default value for a string attribute.
func ppStaticStringDefault(val string) defaults.String {
	return ppStaticStringDefaultVal{value: val}
}

type ppStaticStringDefaultVal struct {
	value string
}

func (d ppStaticStringDefaultVal) Description(_ context.Context) string {
	return fmt.Sprintf("Defaults to %q.", d.value)
}

func (d ppStaticStringDefaultVal) MarkdownDescription(ctx context.Context) string {
	return d.Description(ctx)
}

func (d ppStaticStringDefaultVal) DefaultString(_ context.Context, _ defaults.StringRequest, resp *defaults.StringResponse) {
	resp.PlanValue = types.StringValue(d.value)
}
