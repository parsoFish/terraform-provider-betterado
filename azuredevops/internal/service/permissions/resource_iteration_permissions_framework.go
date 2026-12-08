package permissions

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

// NewIterationPermissionsResource returns a new framework resource for betterado_iteration_permissions.
func NewIterationPermissionsResource() resource.Resource {
	return newACLPermissionsResource(iterationPermissionsSpec())
}

// NewIterationPermissionsDataSource returns the framework data source for betterado_iteration_permissions.
func NewIterationPermissionsDataSource() datasource.DataSource {
	return newACLPermissionsDataSource(iterationPermissionsSpec())
}

func iterationPermissionsSpec() aclPermissionsSpec {
	return classificationPermissionsSpec(classificationPermissionsKind{
		Noun:            "iteration",
		Description:     "Manages iteration (classification node) ACL permissions in Azure DevOps.",
		DataDescription: "Reads the permissions of a principal on an iteration: the ones set on that iteration, the ones it inherits and the effective result.",
		Namespace:       securityhelper.SecurityNamespaceIDValues.Iteration,
		Tree:            workitemtracking.TreeStructureGroupValues.Iterations,
	})
}
