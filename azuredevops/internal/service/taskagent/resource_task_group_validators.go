package taskagent

import (
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

var taskGroupNonBlankPattern = regexp.MustCompile(`\S`)

// taskGroupNotBlank rejects an empty or whitespace-only string, as the SDKv2
// resource's validation.StringIsNotWhiteSpace did.
func taskGroupNotBlank() validator.String {
	return stringvalidator.RegexMatches(taskGroupNonBlankPattern, "must not be empty or consist only of whitespace")
}
