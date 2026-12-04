package git

import (
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// parentRepositoryAttrTypes is the shape of the computed parent_repository object
// exposed by the git repository resource and data source (git.GitRepositoryRef).
var parentRepositoryAttrTypes = map[string]attr.Type{
	"id":           types.StringType,
	"name":         types.StringType,
	"project_id":   types.StringType,
	"project_name": types.StringType,
	"remote_url":   types.StringType,
	"ssh_url":      types.StringType,
	"url":          types.StringType,
	"is_fork":      types.BoolType,
}

// parentRepositoryDescriptions documents each parent_repository attribute once for
// the resource and the data source schemas.
var parentRepositoryDescriptions = map[string]string{
	"id":           "The ID of the parent repository.",
	"name":         "The name of the parent repository.",
	"project_id":   "The ID of the project that holds the parent repository.",
	"project_name": "The name of the project that holds the parent repository.",
	"remote_url":   "Git HTTPS clone URL of the parent repository.",
	"ssh_url":      "Git SSH clone URL of the parent repository.",
	"url":          "REST API URL of the parent repository.",
	"is_fork":      "True if the parent repository is itself a fork.",
}

const parentRepositoryDescription = "The repository this repository was forked from. Null when the repository is not a fork."

// flattenParentRepository maps the API parent reference to the computed object. A
// repository without a parent (or a reference without an id) yields a null object.
func flattenParentRepository(ref *git.GitRepositoryRef) types.Object {
	if ref == nil || ref.Id == nil {
		return types.ObjectNull(parentRepositoryAttrTypes)
	}
	projectID, projectName := "", ""
	if ref.Project != nil {
		if ref.Project.Id != nil {
			projectID = ref.Project.Id.String()
		}
		projectName = converter.ToString(ref.Project.Name, "")
	}
	return types.ObjectValueMust(parentRepositoryAttrTypes, map[string]attr.Value{
		"id":           types.StringValue(ref.Id.String()),
		"name":         types.StringValue(converter.ToString(ref.Name, "")),
		"project_id":   types.StringValue(projectID),
		"project_name": types.StringValue(projectName),
		"remote_url":   types.StringValue(converter.ToString(ref.RemoteUrl, "")),
		"ssh_url":      types.StringValue(converter.ToString(ref.SshUrl, "")),
		"url":          types.StringValue(converter.ToString(ref.Url, "")),
		"is_fork":      types.BoolValue(converter.ToBool(ref.IsFork, false)),
	})
}

// flattenValidRemoteURLs maps the API list of valid clone URLs; an absent list is empty.
func flattenValidRemoteURLs(urls *[]string) types.List {
	values := []attr.Value{}
	if urls != nil {
		for _, u := range *urls {
			values = append(values, types.StringValue(u))
		}
	}
	return types.ListValueMust(types.StringType, values)
}

// repositoryProjectName returns the name of the project a repository belongs to.
func repositoryProjectName(repo *git.GitRepository) types.String {
	if repo.Project == nil {
		return types.StringValue("")
	}
	return types.StringValue(converter.ToString(repo.Project.Name, ""))
}
