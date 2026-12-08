package taskagent

import (
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var (
	taskGroupNonBlankPattern = regexp.MustCompile(`\S`)
)

// taskGroupNotBlank rejects an empty or whitespace-only string, as the SDKv2
// resource's validation.StringIsNotWhiteSpace did.
func taskGroupNotBlank() validator.String {
	return stringvalidator.RegexMatches(taskGroupNonBlankPattern, "must not be empty or consist only of whitespace")
}

// taskGroupUUIDString rejects a string that is not a UUID, as validation.IsUUID did.
func taskGroupUUIDString() validator.String {
	return validate.UUIDStringCanonical()
}
