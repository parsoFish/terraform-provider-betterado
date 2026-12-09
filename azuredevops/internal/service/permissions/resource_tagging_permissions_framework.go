package permissions

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

// NewTaggingPermissionsResource returns a new framework resource for betterado_tagging_permissions.
func NewTaggingPermissionsResource() resource.Resource {
	return newACLPermissionsResource(taggingPermissionsSpec())
}

// NewTaggingPermissionsDataSource returns the framework data source for betterado_tagging_permissions.
func NewTaggingPermissionsDataSource() datasource.DataSource {
	return newACLPermissionsDataSource(taggingPermissionsSpec())
}

func taggingPermissionsSpec() aclPermissionsSpec {
	return aclPermissionsSpec{
		TypeSuffix:      "tagging_permissions",
		Description:     "Manages the tagging permissions of one principal on a project (or the organisation root) in Azure DevOps.",
		DataDescription: "Reads the tagging permissions one principal holds on a project, or on the organisation root when `project_id` is unset.",
		Words: aclWords{
			On: "this token", Of: "the token", Parent: "token",
			DataOf: "the token", DataNull: "the token", DataSetOn: "the token",
		},
		Descriptions: map[string]string{
			"permissions":           "Map of tagging action name to `allow`, `deny` or `notset` (any letter case; the value reads back as written).",
			"inherit_permissions":   "Whether the token inherits permissions from its parent. A property of the token, not of the principal; managed with `betterado_security_acl`.",
			"effective_permissions": "Every tagging action the principal effectively holds on the token after inheritance is resolved: `allow`, `deny` or `notset`.",
			"inherited_permissions": "Every tagging action the principal inherits on the token: `allow`, `deny` or `notset`.",
		},
		DataDescriptions: map[string]string{
			"id":                    "`<token>/<principal>`, the id `betterado_tagging_permissions` is imported with.",
			"principal":             "The subject descriptor of the group or user.",
			"permissions":           "Every tagging action the principal sets explicitly on the token: `allow`, `deny` or `notset`.",
			"inherit_permissions":   "Whether the token inherits permissions from its parent.",
			"effective_permissions": "Every tagging action the principal effectively holds after inheritance is resolved.",
			"inherited_permissions": "Every tagging action the principal inherits on the token.",
		},
		Scope: []aclScope{aclProjectIDScope(false, "The id of the project whose tagging token is read. Unset reads the organisation root token.")},
		Namespace: func(_ context.Context, c *client.AggregatedClient, scope map[string]string) (*securityhelper.SecurityNamespace, error) {
			return newTaggingPermissionsNamespace(c, scope["project_id"])
		},
		ParseImport: func(_ context.Context, _ *client.AggregatedClient, id string) (aclImportID, error) {
			projectID, principal, err := taggingParseImportID(id)
			if err != nil {
				return aclImportID{}, err
			}
			return aclImportID{Scope: map[string]string{"project_id": projectID}, Principal: principal}, nil
		},
	}
}
