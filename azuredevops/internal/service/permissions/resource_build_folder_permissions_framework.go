package permissions

import (
	"context"
	"errors"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	datasourceschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

// buildFolderPermissionsPathDescription describes the path attribute, in the resource and the data source.
const buildFolderPermissionsPathDescription = "The path of the build folder, for example `\\Team\\Nightly`; `\\` is the root folder of the project."

// NewBuildFolderPermissionsResource returns a new framework resource for betterado_build_folder_permissions.
func NewBuildFolderPermissionsResource() resource.Resource {
	return newACLPermissionsResource(buildFolderPermissionsSpec())
}

// NewBuildFolderPermissionsDataSource returns the framework data source for betterado_build_folder_permissions.
func NewBuildFolderPermissionsDataSource() datasource.DataSource {
	return newACLPermissionsDataSource(buildFolderPermissionsSpec())
}

func buildFolderPermissionsSpec() aclPermissionsSpec {
	return aclPermissionsSpec{
		TypeSuffix:      "build_folder_permissions",
		Description:     "Manages build folder ACL permissions in Azure DevOps.",
		DataDescription: "Reads the permissions of a principal on a build folder: the ones set on the folder, the ones it inherits and the effective result.",
		Words: aclWords{
			On: "this folder", Of: "this folder's token", Parent: "token",
			DataOf: "the folder's token", DataNull: "the token", DataSetOn: "the folder",
		},
		Scope: []aclScope{
			aclProjectIDScope(true, "The ID of the project."),
			{
				Name: "path",
				Attribute: schema.StringAttribute{
					Required:      true,
					Description:   buildFolderPermissionsPathDescription,
					PlanModifiers: []planmodifier.String{ppRequiresReplaceString()},
				},
				DataAttribute: datasourceschema.StringAttribute{Required: true, Description: buildFolderPermissionsPathDescription},
			},
		},
		Namespace: func(ctx context.Context, c *client.AggregatedClient, scope map[string]string) (*securityhelper.SecurityNamespace, error) {
			return newBuildFolderPermissionsNamespace(ctx, c, scope["project_id"], scope["path"])
		},
		Gone: func(err error) bool { return errors.Is(err, errBuildFolderPermissionsFolderGone) },
		ParseImport: func(_ context.Context, _ *client.AggregatedClient, id string) (aclImportID, error) {
			token, principal, err := parseBuildFolderPermissionsID(id)
			if err != nil {
				return aclImportID{}, err
			}
			projectID, folderPath, err := buildFolderPermissionsPathFromToken(token)
			if err != nil {
				return aclImportID{}, err
			}
			return aclImportID{Scope: map[string]string{"project_id": projectID, "path": folderPath}, Principal: principal}, nil
		},
	}
}
