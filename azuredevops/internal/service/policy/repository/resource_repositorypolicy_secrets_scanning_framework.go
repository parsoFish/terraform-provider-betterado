package repository

import (
	"fmt"
	"regexp"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase"
)

// secretsScanningConfigurationIDRegexp matches the id of a policy configuration.
var secretsScanningConfigurationIDRegexp = regexp.MustCompile(`^[1-9][0-9]*$`)

// secretsScanningDataText describes the common attributes of the secrets
// scanning data sources.
var secretsScanningDataText = policybase.DataText{
	ID:                "The ID of the policy configuration.",
	ProjectID:         "The ID or name of the project the policy configuration belongs to.",
	Enabled:           "Whether the policy is enabled.",
	Blocking:          "Whether the policy is blocking.",
	EnterpriseManaged: "Whether the policy requires the Manage Enterprise Policies permission to create, edit or delete.",
	Revision:          "The revision number of the policy configuration.",
	CreatedBy:         "The display name of the identity that created the current revision of the policy.",
	CreatedDate:       "The time the current revision of the policy was created (RFC 3339, UTC).",
}

// secretsScanningTypeName is the Terraform type name shared by the resource and the data source.
const secretsScanningTypeName = "betterado_repository_policy_secrets_scanning"

// The service lists two policy types named "Secrets scanning restriction", with
// the same description (ec003f37-... and 90f9629b-...). Nothing documents which
// is current, and no difference between them can be observed: both create, both
// coexist on one scope, both take the same settings and answer the same shape.
// Only the first is modelled (rule 1 of AGENTS.md: one type per object); a
// configuration of the other is refused.
//
// secretsScanningUnmanagedTwinID is the second policy type of that name; it is
// named in the description only.
const secretsScanningUnmanagedTwinID = "90f9629b-664b-4804-a560-dd79b0c628f8"

// secretsScanningSpec describes the secrets scanning restriction policy type,
// which rejects pushes that contain credentials or secrets. The policy's only
// setting is its scope. Unlike the older repository policies it refuses a
// configuration of another policy type on every read, tolerates a delete of
// one that is already gone, and its data source takes only a positive integer
// id.
var secretsScanningSpecPrimary = policybase.Spec{
	TypeSuffix: "_repository_policy_secrets_scanning",
	TypeID:     SecretsScanning,
	Subject:    "repository policy secrets scanning",
	Description: fmt.Sprintf("Manages the secrets scanning restriction policy (policy type %s), which rejects pushes that contain credentials or secrets, for a project or for chosen repositories. "+
		"The service lists a second policy type with the same name and description (%s) that nothing documents and that behaves the same; "+
		"this resource manages the first only and refuses a configuration of the other.", SecretsScanning, secretsScanningUnmanagedTwinID),
	Layout:          repositoryLayout,
	Data:            secretsScanningDataText,
	DataDescription: fmt.Sprintf("Reads a secrets scanning restriction policy configuration (policy type %s) of a project.", SecretsScanning),
	DataIDValidators: []validator.String{
		stringvalidator.RegexMatches(secretsScanningConfigurationIDRegexp, "must be a positive integer"),
	},
	DataProjectIDValidators: []validator.String{stringvalidator.LengthAtLeast(1)},
	DataRequiresPositiveID:  true,
	DeleteToleratesGone:     true,
	RefuseOtherType: func(id int, got *uuid.UUID) (string, string) {
		gotType := "none"
		if got != nil {
			gotType = got.String()
		}
		return "Unexpected policy type",
			fmt.Sprintf("policy configuration %d is of policy type %s, expected %s (%s)", id, gotType, SecretsScanning, secretsScanningTypeName)
	},
}

// NewSecretsScanningResource returns betterado_repository_policy_secrets_scanning
// (policy type ec003f37-8db0-4e10-992a-a2895045752c).
func NewSecretsScanningResource() resource.Resource {
	return policybase.NewResource(secretsScanningSpecPrimary)
}

// NewSecretsScanningDataSource returns the betterado_repository_policy_secrets_scanning data source.
func NewSecretsScanningDataSource() datasource.DataSource {
	return policybase.NewDataSource(secretsScanningSpecPrimary)
}
