package repository

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase"
)

// reservedNamesSpec describes betterado_repository_policy_reserved_names: a
// policy whose only setting is its scope.
var reservedNamesSpec = policybase.Spec{
	TypeSuffix:      "_repository_policy_reserved_names",
	TypeID:          ReservedNames,
	Subject:         "repository policy reserved names",
	Layout:          repositoryLayout,
	Data:            repositoryDataText,
	DataDescription: "Reads one Reserved names restriction repository policy configuration.",
	Noun:            "reserved names restriction",
}

// NewReservedNamesResource returns the betterado_repository_policy_reserved_names resource.
func NewReservedNamesResource() resource.Resource { return policybase.NewResource(reservedNamesSpec) }

// NewReservedNamesDataSource returns the betterado_repository_policy_reserved_names data source.
func NewReservedNamesDataSource() datasource.DataSource {
	return policybase.NewDataSource(reservedNamesSpec)
}
