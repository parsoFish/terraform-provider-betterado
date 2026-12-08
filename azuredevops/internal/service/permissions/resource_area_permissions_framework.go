package permissions

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

// NewAreaPermissionsResource returns a new framework resource for betterado_area_permissions.
func NewAreaPermissionsResource() resource.Resource {
	return newACLPermissionsResource(areaPermissionsSpec())
}

// NewAreaPermissionsDataSource returns the framework data source for betterado_area_permissions.
func NewAreaPermissionsDataSource() datasource.DataSource {
	return newACLPermissionsDataSource(areaPermissionsSpec())
}

func areaPermissionsSpec() aclPermissionsSpec {
	return classificationPermissionsSpec(classificationPermissionsKind{
		Noun:            "area",
		Description:     "Manages area (classification node) ACL permissions in Azure DevOps.",
		DataDescription: "Reads the permissions of a principal on an area: the ones set on that area, the ones it inherits and the effective result.",
		Namespace:       securityhelper.SecurityNamespaceIDValues.CSS,
		Tree:            workitemtracking.TreeStructureGroupValues.Areas,
	})
}
