package repository

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase"
)

// enforceConsistentCaseSpec describes betterado_repository_policy_case_enforcement,
// the "Git repository settings" policy type: a typed settings bag whose one
// required flag is enforce_consistent_case (see
// resource_repositorypolicy_enforce_consistent_case_settings.go for the rest).
var enforceConsistentCaseSpec = policybase.Spec{
	TypeSuffix:      "_repository_policy_case_enforcement",
	TypeID:          CaseEnforcement,
	Subject:         "repository policy case enforcement",
	Description:     "Manages the Git repository settings policy (case enforcement) of a project or of chosen repositories.",
	Layout:          repositoryLayout,
	Data:            repositoryDataText,
	DataDescription: "Reads one Git repository settings (case enforcement) repository policy configuration.",
	Noun:            "Git repository settings (case enforcement)",
	Fields: append([]policybase.Field{{
		Attr: "enforce_consistent_case", Key: "enforceConsistentCase",
		Schema:          schema.BoolAttribute{Required: true},
		DataDescription: "Whether a push that adds a file or folder whose name differs from an existing one only by case is refused.",
	}}, caseEnforceSettingFields()...),
}

// NewEnforceConsistentCaseResource returns the betterado_repository_policy_case_enforcement resource.
func NewEnforceConsistentCaseResource() resource.Resource {
	return policybase.NewResource(enforceConsistentCaseSpec)
}

// NewEnforceConsistentCaseDataSource returns the betterado_repository_policy_case_enforcement data source.
func NewEnforceConsistentCaseDataSource() datasource.DataSource {
	return policybase.NewDataSource(enforceConsistentCaseSpec)
}
