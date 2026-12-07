package testplan

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const (
	// testVariableNameMaxLength is the service's limit on a variable name
	// ("The length of property 'Name' cannot exceed 256 characters.").
	testVariableNameMaxLength = 256

	// testVariableValueMaxLength is the longest allowed value the service accepts
	// (256 characters is stored; 257 is refused with an internal error, TF400898).
	testVariableValueMaxLength = 256
)

var (
	testVariableNonBlankPattern = regexp.MustCompile(`\S`)
	// Counted in characters: stringvalidator.LengthAtMost counts bytes, which would
	// reject a legal non-ASCII name the service accepts.
	testVariableNameMaxLengthPattern  = regexp.MustCompile(`^(?s).{0,` + strconv.Itoa(testVariableNameMaxLength) + `}$`)
	testVariableValueMaxLengthPattern = regexp.MustCompile(`^(?s).{0,` + strconv.Itoa(testVariableValueMaxLength) + `}$`)
)

// testVariableNameValidators rejects what the service rejects on create and
// update: an empty or whitespace-only name ("Property 'Name' cannot be empty.")
// and one longer than 256 characters.
func testVariableNameValidators() []validator.String {
	return []validator.String{
		stringvalidator.RegexMatches(testVariableNonBlankPattern, "must not be empty or blank"),
		stringvalidator.RegexMatches(testVariableNameMaxLengthPattern, "must not be longer than 256 characters"),
	}
}

// testVariableAllowedValuesValidators rejects what the service rejects: a value
// longer than 256 characters, and two values that differ only in case ("There is
// more than one value with the name 'a' in the test variable."). Empty and blank
// values are accepted by the service and so are accepted here.
func testVariableAllowedValuesValidators() []validator.List {
	return []validator.List{
		listvalidator.ValueStringsAre(
			stringvalidator.RegexMatches(testVariableValueMaxLengthPattern, "must not be longer than 256 characters"),
		),
		testVariableUniqueValues{},
	}
}

// testVariableUniqueValues is a list validator: the service compares the values
// of one variable case-insensitively and refuses a duplicate.
type testVariableUniqueValues struct{}

func (testVariableUniqueValues) Description(_ context.Context) string {
	return "values must be unique, ignoring case"
}

func (v testVariableUniqueValues) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (testVariableUniqueValues) ValidateList(_ context.Context, req validator.ListRequest, resp *validator.ListResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	seen := map[string]int{}
	for i, elem := range req.ConfigValue.Elements() {
		s, ok := elem.(types.String)
		if !ok || s.IsNull() || s.IsUnknown() {
			continue
		}
		key := strings.ToLower(s.ValueString())
		if first, dup := seen[key]; dup {
			resp.Diagnostics.AddAttributeError(
				req.Path,
				"Duplicate allowed value",
				fmt.Sprintf("Values %d and %d (%q and %q) are the same value ignoring case; the service refuses a test variable with duplicate values.",
					first, i, req.ConfigValue.Elements()[first].(types.String).ValueString(), s.ValueString()),
			)
			return
		}
		seen[key] = i
	}
}
