package workitemtrackingprocess

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// behaviorNameMaxLength and behaviorNameForbidden are the service's rule for a
// behavior name (error VS402800): not empty, at most 128 characters, not a
// number, and none of the listed characters.
const (
	behaviorNameMaxLength = 128
	behaviorNameForbidden = `.,;~:/\*|?"&%$!+=()[]{}<>-`
)

// behaviorNameProblem returns why the service rejects name, or "" when it
// accepts it.
func behaviorNameProblem(name string) string {
	if strings.TrimSpace(name) == "" {
		return "the name cannot be empty"
	}
	if utf8.RuneCountInString(name) > behaviorNameMaxLength {
		return fmt.Sprintf("the name cannot exceed %d characters", behaviorNameMaxLength)
	}
	if strings.Trim(name, "0123456789") == "" {
		return "the name cannot be a number"
	}
	if i := strings.IndexAny(name, behaviorNameForbidden); i >= 0 {
		return fmt.Sprintf("the name cannot contain %q (none of %s is allowed)", name[i], behaviorNameForbidden)
	}
	return ""
}

// behaviorNameValidator rejects at plan time a name the service would reject on
// create.
type behaviorNameValidator struct{}

func (behaviorNameValidator) Description(_ context.Context) string {
	return fmt.Sprintf("Must not be empty, longer than %d characters, a number, or contain any of %s", behaviorNameMaxLength, behaviorNameForbidden)
}

func (v behaviorNameValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (behaviorNameValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if problem := behaviorNameProblem(req.ConfigValue.ValueString()); problem != "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid behavior name", problem)
	}
}
