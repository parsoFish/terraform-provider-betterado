package permissions

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	datasourceschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// NewGitPermissionsResource returns a new framework resource for betterado_git_permissions.
func NewGitPermissionsResource() resource.Resource {
	return newACLPermissionsResource(gitPermissionsSpec())
}

// NewGitPermissionsDataSource returns the framework data source for betterado_git_permissions.
func NewGitPermissionsDataSource() datasource.DataSource {
	return newACLPermissionsDataSource(gitPermissionsSpec())
}

func gitPermissionsSpec() aclPermissionsSpec {
	return aclPermissionsSpec{
		TypeSuffix:      "git_permissions",
		Description:     "Manages Git repository ACL permissions in Azure DevOps.",
		DataDescription: "Reads the Git permissions of a principal on a project, repository or branch: the ones set on that token, the ones it inherits and the effective result.",
		Words: aclWords{
			On: "this token", Of: "this token", Parent: "token",
			DataOf: "the token", DataNull: "the token", DataSetOn: "the token",
		},
		Scope: []aclScope{
			aclProjectIDScope(true, "The ID of the project."),
			{
				Name: "repository_id",
				Attribute: schema.StringAttribute{
					Optional:      true,
					PlanModifiers: []planmodifier.String{ppRequiresReplaceString()},
					Validators:    []validator.String{validate.UUIDStringCanonical()},
				},
				DataAttribute: datasourceschema.StringAttribute{
					Optional:    true,
					Description: "The ID of the repository. Without it the project-wide token is read.",
					Validators:  []validator.String{validate.UUIDStringCanonical()},
				},
				NullWhenEmpty: true,
			},
			{
				Name: "branch_name",
				Attribute: schema.StringAttribute{
					Optional:    true,
					Description: "The branch the permissions apply to, with or without the `refs/heads/` prefix. Requires `repository_id`.",
					PlanModifiers: []planmodifier.String{
						// "main" and "refs/heads/main" are one ACL token: an imported branch is
						// read back without the prefix and must not force a replacement.
						stringplanmodifier.RequiresReplaceIf(
							func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
								resp.RequiresReplace = gitPermissionsNormalizeBranch(req.StateValue.ValueString()) !=
									gitPermissionsNormalizeBranch(req.PlanValue.ValueString())
							},
							"Replaces the resource when the branch changes.",
							"Replaces the resource when the branch changes.",
						),
					},
					Validators: []validator.String{
						stringvalidator.RegexMatches(regexp.MustCompile(`^$|\S`), "must not consist entirely of whitespace"),
						stringvalidator.AlsoRequires(path.MatchRoot("repository_id")),
					},
				},
				DataAttribute: datasourceschema.StringAttribute{
					Optional:    true,
					Description: "The branch to read, with or without the `refs/heads/` prefix. Requires `repository_id`.",
					Validators:  []validator.String{stringvalidator.AlsoRequires(path.MatchRoot("repository_id"))},
				},
				NullWhenEmpty: true,
			},
		},
		Namespace: func(_ context.Context, c *client.AggregatedClient, scope map[string]string) (*securityhelper.SecurityNamespace, error) {
			return newGitPermissionsNamespace(c, scope["project_id"], scope["repository_id"], scope["branch_name"])
		},
		ACEGone:       utils.ResponseWasNotFound,
		ImportKeepsID: true,
		ParseImport: func(id string) (aclImportID, error) {
			token, principal, err := parseGitPermissionsID(id)
			if err != nil {
				return aclImportID{}, err
			}
			projectID, repositoryID, branchName, err := parseGitToken(token)
			if err != nil {
				return aclImportID{}, err
			}
			scope := map[string]string{"project_id": projectID, "repository_id": repositoryID, "branch_name": branchName}
			return aclImportID{Scope: scope, Principal: principal, Token: token}, nil
		},
	}
}
