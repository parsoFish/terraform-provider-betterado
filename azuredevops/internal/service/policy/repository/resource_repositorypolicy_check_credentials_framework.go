package repository

import (
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase"
)

// checkCredentialsSpec describes betterado_repository_policy_check_credentials.
// The service has deprecated the feature and refuses to create it; the
// resource is retained for import, read and destroy of existing policies. It
// has no data source.
var checkCredentialsSpec = policybase.Spec{
	TypeSuffix:          "_repository_policy_check_credentials",
	TypeID:              CheckCredentials,
	Subject:             "repository policy check credentials",
	MarkdownDescription: "**Deprecated**: This feature has been deprecated by Azure DevOps and cannot be created. Use this resource only for managing existing policies.",
	Layout:              repositoryLayout,
}

// NewCheckCredentialsResource returns the betterado_repository_policy_check_credentials resource.
func NewCheckCredentialsResource() resource.Resource {
	return policybase.NewResource(checkCredentialsSpec)
}
