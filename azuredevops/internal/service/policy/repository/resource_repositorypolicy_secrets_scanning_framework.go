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

// secretsScanningSpec describes one of the two secrets scanning restriction
// policy types, which reject pushes that contain credentials or secrets. The
// policy's only setting is its scope. Unlike the older repository policies it
// refuses a configuration of another policy type on every read, tolerates a
// delete of one that is already gone, and its data source takes only a
// positive integer id.
func secretsScanningSpec(typeSuffix, subject string, typeID uuid.UUID) policybase.Spec {
	typeName := "betterado" + typeSuffix
	return policybase.Spec{
		TypeSuffix:      typeSuffix,
		TypeID:          typeID,
		Subject:         subject,
		Description:     fmt.Sprintf("Manages the secrets scanning restriction policy (policy type %s), which rejects pushes that contain credentials or secrets, for a project or for chosen repositories.", typeID),
		Layout:          repositoryLayout,
		Data:            secretsScanningDataText,
		DataDescription: fmt.Sprintf("Reads a secrets scanning restriction policy configuration (policy type %s) of a project.", typeID),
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
				fmt.Sprintf("policy configuration %d is of policy type %s, expected %s (%s)", id, gotType, typeID, typeName)
		},
	}
}

var (
	secretsScanningSpecPrimary = secretsScanningSpec("_repository_policy_secrets_scanning", "repository policy secrets scanning", SecretsScanning)
	secretsScanningSpecAlt     = secretsScanningSpec("_repository_policy_secrets_scanning_alt", "repository policy secrets scanning (alt)", SecretsScanningAlt)
)

// NewSecretsScanningResource returns betterado_repository_policy_secrets_scanning
// (policy type ec003f37-8db0-4e10-992a-a2895045752c).
func NewSecretsScanningResource() resource.Resource {
	return policybase.NewResource(secretsScanningSpecPrimary)
}

// NewSecretsScanningAltResource returns betterado_repository_policy_secrets_scanning_alt
// (policy type 90f9629b-664b-4804-a560-dd79b0c628f8).
func NewSecretsScanningAltResource() resource.Resource {
	return policybase.NewResource(secretsScanningSpecAlt)
}

// NewSecretsScanningDataSource returns the betterado_repository_policy_secrets_scanning data source.
func NewSecretsScanningDataSource() datasource.DataSource {
	return policybase.NewDataSource(secretsScanningSpecPrimary)
}

// NewSecretsScanningAltDataSource returns the betterado_repository_policy_secrets_scanning_alt data source.
func NewSecretsScanningAltDataSource() datasource.DataSource {
	return policybase.NewDataSource(secretsScanningSpecAlt)
}
