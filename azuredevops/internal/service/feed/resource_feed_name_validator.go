package feed

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

const (
	// feedNameMaxLength is the longest feed name the Artifacts service accepts.
	feedNameMaxLength = 64
	// feedNameIllegalChars are the characters the Artifacts service rejects in a feed name.
	feedNameIllegalChars = `@~;{}\+=<>|/?:&$*"#[]`
)

// feedNameRuleValidator enforces the documented Feed.Name rules at plan time:
// at most 64 characters, no whitespace, no leading underscore or period, no
// trailing period and none of the illegal characters.
type feedNameRuleValidator struct{}

func feedNameRules() validator.String { return feedNameRuleValidator{} }

func (feedNameRuleValidator) Description(_ context.Context) string {
	return "feed names must not exceed 64 characters, contain whitespace, start with an underscore or a period, end with a period, or contain any of " + feedNameIllegalChars
}

func (v feedNameRuleValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

// feedNameViolation returns a description of the first rule the name breaks,
// or "" when the name is acceptable.
func feedNameViolation(name string) string {
	switch {
	case len(name) > feedNameMaxLength:
		return fmt.Sprintf("must not exceed %d characters (got %d)", feedNameMaxLength, len(name))
	case strings.IndexFunc(name, unicode.IsSpace) >= 0:
		return "must not contain whitespace"
	case strings.HasPrefix(name, "_") || strings.HasPrefix(name, "."):
		return "must not start with an underscore or a period"
	case strings.HasSuffix(name, "."):
		return "must not end with a period"
	}
	if i := strings.IndexAny(name, feedNameIllegalChars); i >= 0 {
		return fmt.Sprintf("must not contain %q", name[i])
	}
	return ""
}

func (feedNameRuleValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if violation := feedNameViolation(req.ConfigValue.ValueString()); violation != "" {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid feed name",
			fmt.Sprintf("Attribute %s %s, got: %q", req.Path, violation, req.ConfigValue.ValueString()),
		)
	}
}
