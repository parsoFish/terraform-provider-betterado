package testplan

import (
	"regexp"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

const (
	// testConfigurationNameMaxLength is the service's limit on a configuration name
	// ("The length of property 'Name' cannot exceed 256 characters.").
	testConfigurationNameMaxLength = 256

	testConfigurationStateActive   = "active"
	testConfigurationStateInactive = "inactive"
)

var (
	testConfigurationNonBlankPattern = regexp.MustCompile(`\S`)
	// Counted in characters: stringvalidator.LengthAtMost counts bytes, which would
	// reject a legal non-ASCII name the service accepts.
	testConfigurationMaxLengthPattern = regexp.MustCompile(`^(?s).{0,` + strconv.Itoa(testConfigurationNameMaxLength) + `}$`)
)

// testConfigurationNameValidators rejects what the service rejects on create and
// update: an empty or whitespace-only name ("Property 'Name' cannot be empty.")
// and one longer than 256 characters (counted in characters, not bytes).
func testConfigurationNameValidators() []validator.String {
	return []validator.String{
		stringvalidator.RegexMatches(testConfigurationNonBlankPattern, "must not be empty or blank"),
		stringvalidator.RegexMatches(testConfigurationMaxLengthPattern, "must not be longer than 256 characters"),
	}
}
