package permissions

import (
	"context"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	datasourceschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

// NewReleaseDefinitionPermissionsResource returns a new framework resource for betterado_release_definition_permissions.
func NewReleaseDefinitionPermissionsResource() resource.Resource {
	return newACLPermissionsResource(releaseDefinitionPermissionsSpec())
}

// NewReleaseDefinitionPermissionsDataSource returns the framework data source for betterado_release_definition_permissions.
func NewReleaseDefinitionPermissionsDataSource() datasource.DataSource {
	return newACLPermissionsDataSource(releaseDefinitionPermissionsSpec())
}

func releaseDefinitionPermissionsSpec() aclPermissionsSpec {
	return aclPermissionsSpec{
		TypeSuffix:      "release_definition_permissions",
		Description:     "Manages release definition ACL permissions in Azure DevOps (ReleaseManagement2 security namespace).",
		DataDescription: "Reads the permissions a principal holds on a release definition (or on the project's release definitions) in Azure DevOps (ReleaseManagement2 security namespace).",
		Words: aclWords{
			On: "this token", Of: "the token", Parent: "token",
			DataOf: "the token", DataNull: "the token", DataSetOn: "the token",
		},
		Descriptions: map[string]string{
			"project_id":          "The ID of the Azure DevOps project.",
			"principal":           "The group or user descriptor to assign permissions to.",
			"permissions":         "Map of permission bit names to `allow`, `deny`, or `notset`. The values are matched case-insensitively and kept as written.",
			"inherit_permissions": "Whether the token inherits permissions from its parent. A property of the token, not of the principal; it is changed with `betterado_security_acl`.",
		},
		DataDescriptions: map[string]string{
			"id":                    "The data source ID, formed as `<token>/<principal>`.",
			"principal":             "The group or user descriptor whose permissions are read.",
			"permissions":           "Every permission of the namespace, set explicitly for the principal on the token: `allow`, `deny` or `notset`.",
			"inherit_permissions":   "Whether the token inherits permissions from its parent.",
			"effective_permissions": "Every permission of the namespace as the principal effectively holds it on the token once inheritance is resolved: `allow`, `deny` or `notset`.",
			"inherited_permissions": "Every permission of the namespace as the principal inherits it from the parent token: `allow`, `deny` or `notset`.",
		},
		Scope: []aclScope{
			aclProjectIDScope(true, "The ID of the Azure DevOps project."),
			{
				Name: "release_definition_id",
				Attribute: schema.Int64Attribute{
					Optional:      true,
					Description:   "The ID of the release definition. If omitted, permissions apply at project level.",
					PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
				},
				DataAttribute: datasourceschema.Int64Attribute{
					Optional:    true,
					Description: "The ID of the release definition. If omitted, the permissions on the project's release definitions are read.",
				},
				NullWhenEmpty: true,
				Number:        true,
			},
		},
		Namespace: func(_ context.Context, c *client.AggregatedClient, scope map[string]string) (*securityhelper.SecurityNamespace, error) {
			return newReleaseDefinitionPermissionsNamespace(c, scope["project_id"], scope["release_definition_id"])
		},
		ParseImport: func(_ context.Context, _ *client.AggregatedClient, id string) (aclImportID, error) {
			projectID, definitionID, principal, err := releaseDefinitionPermissionsParseID(id)
			if err != nil {
				return aclImportID{}, err
			}
			scope := map[string]string{"project_id": projectID, "release_definition_id": ""}
			if definitionID != nil {
				scope["release_definition_id"] = strconv.FormatInt(*definitionID, 10)
			}
			return aclImportID{Scope: scope, Principal: principal}, nil
		},
	}
}
