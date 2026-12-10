package core

// resource_project_timeouts.go — the configurable timeouts block of betterado_project.
//
// The block keeps the shape provider 2.0.2 exposed:
//
//	timeouts {
//	  create = "30m"
//	}
//
// It is a small hand-written block rather than the terraform-plugin-framework-timeouts
// module, which would be a new dependency for four optional strings.

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Operation names of the timeouts block.
const (
	projectTimeoutCreate = "create"
	projectTimeoutRead   = "read"
	projectTimeoutUpdate = "update"
	projectTimeoutDelete = "delete"
)

// Default durations of each operation. Create, update and delete keep the one hour
// the resource has always waited for a long-running project operation.
const (
	defaultProjectCreateTimeout = time.Hour
	defaultProjectReadTimeout   = 5 * time.Minute
	defaultProjectUpdateTimeout = time.Hour
	defaultProjectDeleteTimeout = time.Hour
)

var projectTimeoutNames = []string{
	projectTimeoutCreate, projectTimeoutRead, projectTimeoutUpdate, projectTimeoutDelete,
}

// projectTimeoutsAttrTypes is the object type of the timeouts block.
func projectTimeoutsAttrTypes() map[string]attr.Type {
	attrTypes := make(map[string]attr.Type, len(projectTimeoutNames))
	for _, name := range projectTimeoutNames {
		attrTypes[name] = types.StringType
	}
	return attrTypes
}

// projectTimeoutsBlock is the schema of the timeouts block.
func projectTimeoutsBlock() schema.Block {
	attributes := make(map[string]schema.Attribute, len(projectTimeoutNames))
	for _, name := range projectTimeoutNames {
		attributes[name] = schema.StringAttribute{
			Optional: true,
			Description: fmt.Sprintf(
				"How long to wait for the %s operation, as a duration such as \"30m\" or \"1h\".", name,
			),
			Validators: []validator.String{positiveDurationValidator{}},
		}
	}
	return schema.SingleNestedBlock{
		Description: "Configurable timeouts for the long-running project operations.",
		Attributes:  attributes,
	}
}

// projectTimeout returns the configured duration of one operation, or def when the
// block or the operation's attribute is unset.
func projectTimeout(timeouts types.Object, operation string, def time.Duration) (time.Duration, diag.Diagnostics) {
	var diags diag.Diagnostics
	if timeouts.IsNull() || timeouts.IsUnknown() {
		return def, diags
	}
	raw, ok := timeouts.Attributes()[operation].(types.String)
	if !ok || raw.IsNull() || raw.IsUnknown() {
		return def, diags
	}
	d, err := parsePositiveDuration(raw.ValueString())
	if err != nil {
		diags.AddAttributeError(path.Root("timeouts").AtName(operation), "invalid timeout", err.Error())
		return def, diags
	}
	return d, diags
}

func parsePositiveDuration(s string) (time.Duration, error) {
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("%q is not a duration such as \"30m\": %w", s, err)
	}
	if d <= 0 {
		return 0, fmt.Errorf("%q must be a positive duration", s)
	}
	return d, nil
}

// positiveDurationValidator rejects a string that is not a positive Go duration.
type positiveDurationValidator struct{}

func (positiveDurationValidator) Description(_ context.Context) string {
	return "value must be a positive duration such as \"30m\" or \"1h\""
}

func (v positiveDurationValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (positiveDurationValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := parsePositiveDuration(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "invalid timeout", err.Error())
	}
}

// projectOperationContext bounds ctx by the timeout of operation, once, at the top
// of the operation: every API call the operation makes shares that deadline, and a
// cancelled apply stops them. The duration is returned for the polls that take one.
// The caller must call the returned cancel function.
func projectOperationContext(ctx context.Context, timeouts types.Object, operation string, def time.Duration) (context.Context, context.CancelFunc, time.Duration, diag.Diagnostics) {
	timeout, diags := projectTimeout(timeouts, operation, def)
	if diags.HasError() {
		return ctx, func() {}, timeout, diags
	}
	bounded, cancel := context.WithTimeout(ctx, timeout)
	return bounded, cancel, timeout, diags
}
