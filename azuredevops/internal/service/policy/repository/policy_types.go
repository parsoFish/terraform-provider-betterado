package repository

import (
	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase"
)

// Policy type IDs of the repository policies.
// https://learn.microsoft.com/en-us/rest/api/azure/devops/policy/types/list
var (
	AuthorEmailPattern = uuid.MustParse("77ed4bd3-b063-4689-934a-175e4d0a78d7")
	FilePathPattern    = uuid.MustParse("51c78909-e838-41a2-9496-c647091e3c61")
	CaseEnforcement    = uuid.MustParse("7ed39669-655c-494e-b4a0-a08b4da0fcce")
	ReservedNames      = uuid.MustParse("db2b9b4c-180d-4529-9701-01541d19f36b")
	PathLength         = uuid.MustParse("001a79cf-fda1-4c4e-9e7c-bac40ee5ead8")
	FileSize           = uuid.MustParse("2e26e725-8201-4edd-8bf5-978563c34a80")
	CheckCredentials   = uuid.MustParse("e67ae10f-cf9a-40bc-8e66-6b3a8216956e")

	// The service lists two policy types named "Secrets scanning restriction",
	// with the same description; which one is current is not documented, so
	// both are modelled, each as its own resource and data source.
	SecretsScanning    = uuid.MustParse("ec003f37-8db0-4e10-992a-a2895045752c")
	SecretsScanningAlt = uuid.MustParse("90f9629b-664b-4804-a560-dd79b0c628f8")
)

// repositoryLayout is the layout of a repository policy: the type's fields are
// attributes of the resource, next to repository_ids.
var repositoryLayout = policybase.RepositoryIDs{
	DataDescription: "The repositories the policy applies to; empty for a project-wide policy.",
}

// repositoryDataText describes the common attributes of a repository policy
// data source.
var repositoryDataText = policybase.DataText{
	ID:                "The ID of the policy configuration.",
	ProjectID:         "The ID or name of the project that holds the policy.",
	Enabled:           "Whether the policy is enabled.",
	Blocking:          "Whether the policy blocks a push that breaks it.",
	EnterpriseManaged: "Whether the policy requires the Manage Enterprise Policies permission to edit.",
	Revision:          "The revision number of the policy configuration.",
	CreatedBy:         "The display name of the identity that created the current revision of the policy.",
	CreatedDate:       "The time the current revision of the policy was created (RFC 3339, UTC).",
}

// requiredStringList is a required list of strings.
func requiredStringList() schema.ListAttribute {
	return schema.ListAttribute{ElementType: types.StringType, Required: true}
}
