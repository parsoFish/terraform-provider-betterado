package permissions

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

// NewProjectPermissionsResource returns a new framework resource for betterado_project_permissions.
func NewProjectPermissionsResource() resource.Resource {
	return newACLPermissionsResource(projectPermissionsSpec())
}

// NewProjectPermissionsDataSource returns the framework data source for betterado_project_permissions.
func NewProjectPermissionsDataSource() datasource.DataSource {
	return newACLPermissionsDataSource(projectPermissionsSpec())
}

func projectPermissionsSpec() aclPermissionsSpec {
	return aclPermissionsSpec{
		TypeSuffix:      "project_permissions",
		Description:     "Manages project-level ACL permissions in Azure DevOps (Project security namespace).",
		DataDescription: "Reads the permissions a group or user holds on an Azure DevOps project (Project security namespace): the entry set explicitly on the project, what is inherited, and the effective result.",
		Words: aclWords{
			On: "this project", Of: "the project token", Parent: "token",
			DataOf: "the project token", DataNull: "the token", DataSetOn: "the project token",
		},
		Descriptions: map[string]string{
			"project_id":          "The ID of the Azure DevOps project.",
			"principal":           "The group or user descriptor to assign permissions to.",
			"permissions":         "Map of permission bit names to `allow`, `deny` or `notset`. The values are matched ignoring case and keep the spelling of the configuration.",
			"inherit_permissions": "Whether the project token inherits permissions from its parent. A property of the token, shared by every principal; it is changed with `betterado_security_acl`, not here.",
		},
		DataDescriptions: map[string]string{
			"id":                    "The id, formed as `<token>/<principal>`.",
			"principal":             "The subject descriptor of the group or user.",
			"permissions":           "Every permission of the Project namespace mapped to what the principal's own entry on the project sets: `allow`, `deny` or `notset`.",
			"inherit_permissions":   "Whether the project token inherits permissions from its parent.",
			"effective_permissions": "Every permission mapped to the inheritance-resolved result the principal holds on the project.",
			"inherited_permissions": "Every permission mapped to what the principal inherits from parent tokens.",
		},
		Scope: []aclScope{aclProjectIDScope(true, "The ID of the Azure DevOps project.")},
		Namespace: func(_ context.Context, c *client.AggregatedClient, scope map[string]string) (*securityhelper.SecurityNamespace, error) {
			return newProjectPermissionsNamespace(c, scope["project_id"])
		},
		ParseImport: func(_ context.Context, _ *client.AggregatedClient, id string) (aclImportID, error) {
			projectID, principal, err := projectPermissionsParseID(id)
			if err != nil {
				return aclImportID{}, err
			}
			return aclImportID{Scope: map[string]string{"project_id": projectID}, Principal: principal}, nil
		},
	}
}
