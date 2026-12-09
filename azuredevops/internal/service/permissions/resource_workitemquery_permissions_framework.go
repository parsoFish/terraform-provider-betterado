package permissions

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	datasourceschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

// NewWorkItemQueryPermissionsResource returns a new framework resource for betterado_workitemquery_permissions.
func NewWorkItemQueryPermissionsResource() resource.Resource {
	return newACLPermissionsResource(workitemqueryPermissionsSpec())
}

// NewWorkItemQueryPermissionsDataSource returns the framework data source for betterado_workitemquery_permissions.
func NewWorkItemQueryPermissionsDataSource() datasource.DataSource {
	return newACLPermissionsDataSource(workitemqueryPermissionsSpec())
}

func workitemqueryPermissionsSpec() aclPermissionsSpec {
	return aclPermissionsSpec{
		TypeSuffix:      "workitemquery_permissions",
		Description:     "Manages the permissions of one principal on a work item query folder (or on the project's query root) in Azure DevOps.",
		DataDescription: "Reads the permissions of a principal on a work item query folder (or on the project's query root): the ones set on the folder, the ones it inherits and the effective result.",
		Words: aclWords{
			On: "this query folder", Of: "the query folder", Parent: "folder",
			DataOf: "the folder", DataNull: "the folder", DataSetOn: "the folder",
		},
		Descriptions: map[string]string{
			"project_id":            "The ID of the project.",
			"principal":             "The subject descriptor of the user or group.",
			"permissions":           "The permissions to set, by name: each is `allow`, `deny` or `notset` (any case; the case written in the configuration is kept).",
			"inherit_permissions":   "Whether the ACL of the query folder inherits permissions from its parent. It is a property of the folder, not of the principal; `betterado_security_acl` changes it. Null when the folder has no ACL.",
			"effective_permissions": "The explicit and inherited permissions combined, as the service resolves them: every permission of the namespace mapped to `allow`, `deny` or `notset`. Null when the service sends no extended information.",
			"inherited_permissions": "The permissions the principal inherits from parent folders: every permission of the namespace mapped to `allow`, `deny` or `notset`. Null when the service sends no extended information.",
		},
		DataDescriptions: map[string]string{
			"principal":             "The subject descriptor of the user or group.",
			"permissions":           "The permissions set on the folder itself: every permission of the namespace mapped to `allow`, `deny` or `notset`.",
			"inherit_permissions":   "Whether the ACL of the folder inherits permissions from its parent. Null when the folder has no ACL.",
			"effective_permissions": "The explicit and inherited permissions combined. Null when the service sends no extended information.",
			"inherited_permissions": "The permissions inherited from parent folders. Null when the service sends no extended information.",
		},
		Scope: []aclScope{
			aclProjectIDScope(true, "The ID of the project."),
			{
				Name: "path",
				Attribute: schema.StringAttribute{
					Optional:      true,
					Description:   "The path of the query folder below `Shared Queries` (`/` is `Shared Queries` itself). Without it the permissions are set on the project's query root.",
					PlanModifiers: []planmodifier.String{ppRequiresReplaceString()},
					Validators: []validator.String{
						stringvalidator.RegexMatches(workitemqueryPermissionsPathPattern, "must not consist entirely of whitespace"),
					},
				},
				DataAttribute: datasourceschema.StringAttribute{
					Optional:    true,
					Description: "The path of the query folder below `Shared Queries` (`/` is `Shared Queries` itself). Without it the project's query root is read.",
					Validators: []validator.String{
						stringvalidator.RegexMatches(workitemqueryPermissionsPathPattern, "must not consist entirely of whitespace"),
					},
				},
				NullWhenEmpty: true,
			},
		},
		Namespace: func(ctx context.Context, c *client.AggregatedClient, scope map[string]string) (*securityhelper.SecurityNamespace, error) {
			return newWorkItemQueryPermissionsNamespaceForPath(ctx, c, scope["project_id"], scope["path"])
		},
		Gone: workitemqueryPermissionsGone,
		ParseImport: func(ctx context.Context, c *client.AggregatedClient, id string) (aclImportID, error) {
			parsed, err := workitemqueryPermissionsParseImportID(id)
			if err != nil {
				return aclImportID{}, err
			}
			queryPath, err := workitemqueryPermissionsImportPath(ctx, c, parsed)
			if err != nil {
				return aclImportID{}, err
			}
			return aclImportID{
				Scope:     map[string]string{"project_id": parsed.ProjectID, "path": queryPath},
				Principal: parsed.Principal,
				Token:     workitemqueryPermissionsImportToken(parsed),
			}, nil
		},
		ImportCheck: func(_ map[string]string, id aclImportID, sn *securityhelper.SecurityNamespace) error {
			// A resource ID names the folders by id: the folders its names resolve to must be those.
			if id.Token != "" && !strings.EqualFold(sn.GetToken(), id.Token) {
				return fmt.Errorf("the ACL token of the query folder is %q, not %q", sn.GetToken(), id.Token)
			}
			return nil
		},
	}
}
