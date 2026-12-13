package permissions

// permissions_plan_modifiers.go names the plan modifiers and defaults the typed permissions resources share:
// the framework's own, so that every scope attribute replaces the resource when it changes from null as well.

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// ppRequiresReplaceString forces replacement when a string attribute changes, from null too.
func ppRequiresReplaceString() planmodifier.String {
	return stringplanmodifier.RequiresReplace()
}

// ppUseStateForUnknownString keeps the prior state value when the plan value is unknown (computed).
func ppUseStateForUnknownString() planmodifier.String {
	return stringplanmodifier.UseStateForUnknown()
}

// ppStaticBool provides a schema default value for a bool attribute.
func ppStaticBool(val bool) defaults.Bool {
	return booldefault.StaticBool(val)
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
