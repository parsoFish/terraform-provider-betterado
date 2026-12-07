package testplan

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// testPlanRFC3339Validator rejects a string that is not an RFC 3339 timestamp
// (for example 2026-01-31T00:00:00Z), the only form the Test Plans API
// accepts for a plan's start and end date.
type testPlanRFC3339Validator struct{}

func (testPlanRFC3339Validator) Description(_ context.Context) string {
	return "value must be an RFC 3339 timestamp, for example 2026-01-31T00:00:00Z"
}

func (v testPlanRFC3339Validator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (testPlanRFC3339Validator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := time.Parse(time.RFC3339, req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid timestamp",
			fmt.Sprintf("%q is not an RFC 3339 timestamp (for example 2026-01-31T00:00:00Z): %s", req.ConfigValue.ValueString(), err),
		)
	}
}
