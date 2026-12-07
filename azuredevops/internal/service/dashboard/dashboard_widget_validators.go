package dashboard

import (
	"context"
	"encoding/json"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// dashboardWidgetUUIDPattern is the canonical 8-4-4-4-12 hexadecimal UUID form.
var dashboardWidgetUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func dashboardWidgetUUIDValidator() validator.String {
	return stringvalidator.RegexMatches(dashboardWidgetUUIDPattern, "must be a valid UUID")
}

// dashboardWidgetJSONValidatorImpl rejects a settings value that is not a JSON document.
type dashboardWidgetJSONValidatorImpl struct{}

func dashboardWidgetJSONValidator() validator.String { return dashboardWidgetJSONValidatorImpl{} }

func (dashboardWidgetJSONValidatorImpl) Description(_ context.Context) string {
	return "value must be a valid JSON document"
}

func (v dashboardWidgetJSONValidatorImpl) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (dashboardWidgetJSONValidatorImpl) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if !json.Valid([]byte(req.ConfigValue.ValueString())) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid JSON", "settings must be a valid JSON document")
	}
}
