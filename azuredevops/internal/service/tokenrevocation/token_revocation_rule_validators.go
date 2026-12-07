package tokenrevocation

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// tokenRevocationRuleTimestampValidator rejects a created_before that is not an
// RFC 3339 timestamp; an unknown or null value passes.
type tokenRevocationRuleTimestampValidator struct{}

func (tokenRevocationRuleTimestampValidator) Description(context.Context) string {
	return "value must be an RFC 3339 timestamp"
}

func (v tokenRevocationRuleTimestampValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (tokenRevocationRuleTimestampValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := time.Parse(time.RFC3339, req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid created_before", "created_before must be an RFC 3339 timestamp such as 2026-01-02T03:04:05Z: "+err.Error())
	}
}
