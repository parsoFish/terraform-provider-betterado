package permissions

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

// NewLibraryPermissionsResource returns a new framework resource for betterado_library_permissions.
func NewLibraryPermissionsResource() resource.Resource {
	return newACLPermissionsResource(libraryPermissionsSpec())
}

// NewLibraryPermissionsDataSource returns the framework data source for betterado_library_permissions.
func NewLibraryPermissionsDataSource() datasource.DataSource {
	return newACLPermissionsDataSource(libraryPermissionsSpec())
}

func libraryPermissionsSpec() aclPermissionsSpec {
	return aclPermissionsSpec{
		TypeSuffix:      "library_permissions",
		Description:     "Manages library ACL permissions in Azure DevOps.",
		DataDescription: "Reads the permissions of a principal on a project's library: the ones set on the library token, the ones it inherits and the effective result.",
		Words: aclWords{
			On: "the library", Of: "the library token", Parent: "token",
			DataOf: "the library token", DataNull: "the token", DataSetOn: "the library token",
		},
		Scope: []aclScope{aclProjectIDScope(true, "The ID of the project.")},
		Namespace: func(ctx context.Context, c *client.AggregatedClient, scope map[string]string) (*securityhelper.SecurityNamespace, error) {
			return newLibraryPermissionsNamespace(ctx, c, scope["project_id"])
		},
		ParseImport: func(_ context.Context, _ *client.AggregatedClient, id string) (aclImportID, error) {
			token, principal, err := parseLibraryPermissionsID(id)
			if err != nil {
				return aclImportID{}, err
			}
			projectID, err := libraryPermissionsProjectFromToken(token)
			if err != nil {
				return aclImportID{}, err
			}
			return aclImportID{Scope: map[string]string{"project_id": projectID}, Principal: principal}, nil
		},
	}
}
