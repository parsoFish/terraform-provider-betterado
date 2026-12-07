package approvalsandchecks

import (
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

var (
	requiredTemplateUUIDPattern     = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	requiredTemplateNonBlankPattern = regexp.MustCompile(`\S`)

	// requiredTemplateTargetResourceTypes are the resource types a check can be configured on.
	requiredTemplateTargetResourceTypes = []string{"endpoint", "environment", "queue", "repository", "securefile", "variablegroup"}
	// requiredTemplateRepositoryTypes are the repository kinds a required template can live in.
	requiredTemplateRepositoryTypes = []string{"azuregit", "github", "githubenterprise", "bitbucket"}
)

func requiredTemplateProjectIDValidators() []validator.String {
	return []validator.String{stringvalidator.RegexMatches(requiredTemplateUUIDPattern, "must be a valid UUID")}
}

func requiredTemplateNonBlankValidators() []validator.String {
	return []validator.String{stringvalidator.RegexMatches(requiredTemplateNonBlankPattern, "must not be empty or blank")}
}

func requiredTemplateNonEmptyValidators() []validator.String {
	return []validator.String{stringvalidator.LengthAtLeast(1)}
}

func requiredTemplateTargetResourceTypeValidators() []validator.String {
	return []validator.String{stringvalidator.OneOf(requiredTemplateTargetResourceTypes...)}
}

func requiredTemplateRepositoryTypeValidators() []validator.String {
	return []validator.String{stringvalidator.OneOf(requiredTemplateRepositoryTypes...)}
}

func requiredTemplateBlockValidators() []validator.List {
	return []validator.List{listvalidator.SizeAtLeast(1)}
}

var requiredTemplateDigitsPattern = regexp.MustCompile(`^[0-9]+$`)

func requiredTemplateDigitsValidators() []validator.String {
	return []validator.String{stringvalidator.RegexMatches(requiredTemplateDigitsPattern, "must be a whole number")}
}
