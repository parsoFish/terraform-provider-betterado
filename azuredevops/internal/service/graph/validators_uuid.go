package graph

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// uuidStringValidator rejects a string that is not a UUID in a form
// uuid.Parse accepts, so an invalid value fails at plan instead of apply.
type uuidStringValidator struct{}

// uuidString returns a validator.String that requires a UUID.
func uuidString() validator.String { return uuidStringValidator{} }

func (uuidStringValidator) Description(_ context.Context) string {
	return "value must be a UUID"
}

func (v uuidStringValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (uuidStringValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := uuid.Parse(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid UUID",
			fmt.Sprintf("%q is not a valid UUID: %s", req.ConfigValue.ValueString(), err),
		)
	}
}
