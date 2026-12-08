package permissions

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// NewServiceHookPermissionsResource returns a new framework resource for betterado_servicehook_permissions.
func NewServiceHookPermissionsResource() resource.Resource {
	return newACLPermissionsResource(servicehookPermissionsSpec())
}

// NewServiceHookPermissionsDataSource returns the framework data source for betterado_servicehook_permissions.
func NewServiceHookPermissionsDataSource() datasource.DataSource {
	return newACLPermissionsDataSource(servicehookPermissionsSpec())
}

func servicehookPermissionsSpec() aclPermissionsSpec {
	return aclPermissionsSpec{
		TypeSuffix:      "servicehook_permissions",
		Description:     "Manages service hook ACL permissions in Azure DevOps.",
		DataDescription: "Reads the service hook permissions of a principal on a project or on the whole organisation: the ones set on that token, the ones it inherits and the effective result.",
		Words: aclWords{
			On: "this token", Of: "this token", Parent: "token",
			DataOf: "the token", DataNull: "the token", DataSetOn: "the token",
		},
		Scope: []aclScope{aclProjectIDScope(false, "The ID of the project. Without it the organisation-wide token is read.")},
		Namespace: func(_ context.Context, c *client.AggregatedClient, scope map[string]string) (*securityhelper.SecurityNamespace, error) {
			return newServicehookPermissionsNamespace(c, scope["project_id"])
		},
		ACEGone:       utils.ResponseWasNotFound,
		ImportKeepsID: true,
		ParseImport: func(id string) (aclImportID, error) {
			projectID, principal, err := servicehookPermissionsParseID(id)
			if err != nil {
				return aclImportID{}, err
			}
			return aclImportID{Scope: map[string]string{"project_id": projectID}, Principal: principal}, nil
		},
	}
}
