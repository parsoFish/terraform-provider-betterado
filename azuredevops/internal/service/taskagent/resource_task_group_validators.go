package taskagent

import (
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

var (
	taskGroupNonBlankPattern = regexp.MustCompile(`\S`)
	taskGroupUUIDPattern     = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

// taskGroupNotBlank rejects an empty or whitespace-only string, as the SDKv2
// resource's validation.StringIsNotWhiteSpace did.
func taskGroupNotBlank() validator.String {
	return stringvalidator.RegexMatches(taskGroupNonBlankPattern, "must not be empty or consist only of whitespace")
}

// taskGroupUUIDString rejects a string that is not a UUID, as validation.IsUUID did.
func taskGroupUUIDString() validator.String {
	return stringvalidator.RegexMatches(taskGroupUUIDPattern, "must be a valid UUID")
}
