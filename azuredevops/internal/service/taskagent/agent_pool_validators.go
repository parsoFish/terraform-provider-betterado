package taskagent

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// agentPoolNameNotBlank rejects a name that is empty or only whitespace
// (the SDKv2 StringIsNotWhiteSpace behaviour).
type agentPoolNameNotBlank struct{}

func (agentPoolNameNotBlank) Description(_ context.Context) string {
	return "value must not be empty or whitespace"
}

func (v agentPoolNameNotBlank) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (agentPoolNameNotBlank) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if strings.TrimFunc(req.ConfigValue.ValueString(), unicode.IsSpace) == "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid value",
			fmt.Sprintf("Attribute %s must not be empty or whitespace, got: %q", req.Path, req.ConfigValue.ValueString()))
	}
}

// requiresReplaceFoldModifier forces replacement when the value changes in
// more than letter case. The API reads pool types back in lower case, so
// "Automation" and "automation" are the same pool type.
type requiresReplaceFoldModifier struct{}

func requiresReplaceFold() planmodifier.String { return requiresReplaceFoldModifier{} }

func (requiresReplaceFoldModifier) Description(_ context.Context) string {
	return "forces replacement when the value changes, ignoring letter case"
}

func (m requiresReplaceFoldModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (requiresReplaceFoldModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() || req.PlanValue.IsUnknown() {
		return
	}
	if strings.EqualFold(req.PlanValue.ValueString(), req.StateValue.ValueString()) {
		return
	}
	resp.RequiresReplace = true
}
