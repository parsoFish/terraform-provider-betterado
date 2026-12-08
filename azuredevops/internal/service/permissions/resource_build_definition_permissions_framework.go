package permissions

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	datasourceschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// NewBuildDefinitionPermissionsResource returns a new framework resource for betterado_build_definition_permissions.
func NewBuildDefinitionPermissionsResource() resource.Resource {
	return newACLPermissionsResource(buildDefinitionPermissionsSpec())
}

// NewBuildDefinitionPermissionsDataSource returns the framework data source for betterado_build_definition_permissions.
func NewBuildDefinitionPermissionsDataSource() datasource.DataSource {
	return newACLPermissionsDataSource(buildDefinitionPermissionsSpec())
}

func buildDefinitionPermissionsSpec() aclPermissionsSpec {
	return aclPermissionsSpec{
		TypeSuffix:      "build_definition_permissions",
		Description:     "Manages build definition ACL permissions in Azure DevOps.",
		DataDescription: "Reads the permissions of a principal on a build definition: the ones set on its token, the ones it inherits and the effective result.",
		IDDescription:   "`<acl token>/<principal>`; the token is `<project id>/[<folder>/]<build definition id>`.",
		// The token holds the folder of the definition, so the ID changes when the definition moves to another folder.
		IDVolatile: true,
		Words: aclWords{
			On: "this token", Of: "this token", Parent: "token",
			DataOf: "the token", DataNull: "the token", DataSetOn: "the token",
		},
		Scope: []aclScope{
			aclProjectIDScope(true, "The ID of the project."),
			{
				Name: "build_definition_id",
				Attribute: schema.StringAttribute{
					Required:      true,
					PlanModifiers: []planmodifier.String{ppRequiresReplaceString()},
				},
				DataAttribute: datasourceschema.StringAttribute{Required: true, Description: "The ID of the build definition."},
			},
		},
		Namespace: func(ctx context.Context, c *client.AggregatedClient, scope map[string]string) (*securityhelper.SecurityNamespace, error) {
			token, err := buildDefinitionPermissionsToken(ctx, c, scope["project_id"], scope["build_definition_id"])
			if err != nil {
				return nil, err
			}
			return newBuildDefinitionPermissionsNamespace(c, token)
		},
		ResolveError: "getting build definition",
		WriteNamespace: func(ctx context.Context, c *client.AggregatedClient, scope map[string]string, timeout time.Duration) (*securityhelper.SecurityNamespace, error) {
			token, err := waitForBuildDefinitionPermissionsToken(ctx, c, scope["project_id"], scope["build_definition_id"], timeout, aclPermissionsPollInterval)
			if err != nil {
				return nil, err
			}
			return newBuildDefinitionPermissionsNamespace(c, token)
		},
		Gone:    utils.ResponseWasNotFound,
		ACEGone: utils.ResponseWasNotFound,
		ParseImport: func(id string) (aclImportID, error) {
			projectID, buildDefinitionID, principal, err := parseBuildDefinitionPermissionsID(id)
			if err != nil {
				return aclImportID{}, err
			}
			return aclImportID{Scope: map[string]string{"project_id": projectID, "build_definition_id": buildDefinitionID}, Principal: principal}, nil
		},
	}
}
