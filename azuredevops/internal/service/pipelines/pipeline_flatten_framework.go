package pipelines

import (
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/types"
	adoPipelines "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelines"
)

// pipelineRepositoryTypeAzureRepos is the repository type of an Azure Repos Git repository,
// the default of the resource's repo_type.
var pipelineRepositoryTypeAzureRepos = string(adoPipelines.RepositoryTypeValues.AzureReposGit)

// pipelineConfigurationTypeYAML is the default configuration type.
var pipelineConfigurationTypeYAML = string(adoPipelines.ConfigurationTypeValues.Yaml)

// pipelineRepositoryTypes are the repository types the service accepts on a pipeline configuration.
var pipelineRepositoryTypes = []string{
	string(adoPipelines.RepositoryTypeValues.AzureReposGit),
	string(adoPipelines.RepositoryTypeValues.AzureReposGitHyphenated),
	string(adoPipelines.RepositoryTypeValues.GitHub),
	string(adoPipelines.RepositoryTypeValues.GitHubEnterprise),
	string(adoPipelines.RepositoryTypeValues.BitBucket),
}

// pipelineConfigurationTypes are the values of the service's ConfigurationType enum.
var pipelineConfigurationTypes = []string{
	string(adoPipelines.ConfigurationTypeValues.Yaml),
	string(adoPipelines.ConfigurationTypeValues.DesignerJson),
	string(adoPipelines.ConfigurationTypeValues.JustInTime),
	string(adoPipelines.ConfigurationTypeValues.DesignerHyphenJson),
	string(adoPipelines.ConfigurationTypeValues.Unknown),
}

// pipelineWebURL extracts _links.web.href from a pipeline response.
func pipelineWebURL(p *adoPipelines.Pipeline) (string, bool) {
	links, ok := p.Links.(map[string]interface{})
	if !ok {
		return "", false
	}
	web, ok := links["web"].(map[string]interface{})
	if !ok {
		return "", false
	}
	href, ok := web["href"].(string)
	if !ok || href == "" {
		return "", false
	}
	return href, true
}

// pipelineConfiguredPath returns the YAML path of the pipeline configuration, if the service returned one.
func pipelineConfiguredPath(p *adoPipelines.Pipeline) (string, bool) {
	if p.Configuration == nil || p.Configuration.Path == nil || *p.Configuration.Path == "" {
		return "", false
	}
	return *p.Configuration.Path, true
}

// pipelineConfiguredRepository returns the repository of the pipeline configuration, if any.
func pipelineConfiguredRepository(p *adoPipelines.Pipeline) *adoPipelines.ConfigurationRepository {
	if p.Configuration == nil {
		return nil
	}
	return p.Configuration.Repository
}

// pipelineRepositoryID returns the configured repository id, if the service returned one.
func pipelineRepositoryID(p *adoPipelines.Pipeline) (string, bool) {
	repo := pipelineConfiguredRepository(p)
	if repo == nil || repo.Id == nil || *repo.Id == "" {
		return "", false
	}
	return *repo.Id, true
}

// pipelineRepositoryType returns the configured repository type, if the service returned one.
func pipelineRepositoryType(p *adoPipelines.Pipeline) (string, bool) {
	repo := pipelineConfiguredRepository(p)
	if repo == nil || repo.Type == nil || *repo.Type == "" {
		return "", false
	}
	return string(*repo.Type), true
}

// pipelineRepositoryName returns the repository's full name (or name), if the service returned one.
func pipelineRepositoryName(p *adoPipelines.Pipeline) (string, bool) {
	repo := pipelineConfiguredRepository(p)
	if repo == nil {
		return "", false
	}
	if repo.FullName != nil && *repo.FullName != "" {
		return *repo.FullName, true
	}
	if repo.Name != nil && *repo.Name != "" {
		return *repo.Name, true
	}
	return "", false
}

// pipelineConnectionID returns the service connection id of the repository, if the service returned one.
func pipelineConnectionID(p *adoPipelines.Pipeline) (string, bool) {
	repo := pipelineConfiguredRepository(p)
	if repo == nil || repo.Connection == nil || repo.Connection.Id == nil || *repo.Connection.Id == "" {
		return "", false
	}
	return *repo.Connection.Id, true
}

// pipelinePathsEquivalent reports whether two repository paths name the same file: the service
// stores "azure-pipelines.yml" and "/azure-pipelines.yml" alike.
func pipelinePathsEquivalent(a, b string) bool {
	return strings.TrimPrefix(a, "/") == strings.TrimPrefix(b, "/")
}

// pipelineValueOrPrior chooses the state value of an attribute the service may not echo back.
// A value the service returned wins, except that one equivalent to the prior value keeps the
// prior spelling (so the planned value is the applied value). Without a returned value the
// prior value stays; an unknown prior (a computed attribute at create time) becomes null.
func pipelineValueOrPrior(apiValue string, returned bool, prior types.String, equivalent func(a, b string) bool) types.String {
	if returned {
		if !prior.IsNull() && !prior.IsUnknown() && equivalent(apiValue, prior.ValueString()) {
			return prior
		}
		return types.StringValue(apiValue)
	}
	if prior.IsUnknown() {
		return types.StringNull()
	}
	return prior
}

// pipelineSameString is the strict equivalence of two strings.
func pipelineSameString(a, b string) bool { return a == b }

// pipelineSameFold is the case-insensitive equivalence of two identifiers.
func pipelineSameFold(a, b string) bool { return strings.EqualFold(a, b) }

// flattenPipeline returns the Terraform state for a pipeline response, starting from prior,
// which supplies what the service does not echo back.
func flattenPipeline(p *adoPipelines.Pipeline, prior pipelineModel) pipelineModel {
	model := prior
	if p.Id != nil {
		model.ID = types.StringValue(strconv.Itoa(*p.Id))
	}
	if p.Name != nil {
		model.Name = types.StringValue(*p.Name)
	}
	if p.Folder != nil {
		model.Folder = types.StringValue(*p.Folder)
	}
	if p.Revision != nil {
		model.Revision = types.Int64Value(int64(*p.Revision))
	}
	if p.Url != nil {
		model.URL = types.StringValue(*p.Url)
	}
	if p.Configuration != nil && p.Configuration.Type != nil {
		model.ConfigurationType = types.StringValue(string(*p.Configuration.Type))
	}

	path, hasPath := pipelineConfiguredPath(p)
	model.YAMLPath = pipelineValueOrPrior(path, hasPath, prior.YAMLPath, pipelinePathsEquivalent)
	repoID, hasRepoID := pipelineRepositoryID(p)
	model.RepoID = pipelineValueOrPrior(repoID, hasRepoID, prior.RepoID, pipelineSameFold)
	repoType, hasRepoType := pipelineRepositoryType(p)
	model.RepoType = pipelineValueOrPrior(repoType, hasRepoType, prior.RepoType, pipelineSameString)
	repoName, hasRepoName := pipelineRepositoryName(p)
	model.RepoName = pipelineValueOrPrior(repoName, hasRepoName, prior.RepoName, pipelineSameFold)
	connectionID, hasConnection := pipelineConnectionID(p)
	model.RepoServiceConnectionID = pipelineValueOrPrior(connectionID, hasConnection, prior.RepoServiceConnectionID, pipelineSameFold)

	webURL, hasWebURL := pipelineWebURL(p)
	model.WebURL = pipelineValueOrPrior(webURL, hasWebURL, prior.WebURL, pipelineSameString)
	return model
}

// expandPipelineConfiguration builds the configuration parameters of a create or update from the plan.
func expandPipelineConfiguration(model pipelineModel) *adoPipelines.CreatePipelineConfigurationParameters {
	configType := adoPipelines.ConfigurationType(model.ConfigurationType.ValueString())
	configuration := &adoPipelines.CreatePipelineConfigurationParameters{Type: &configType}

	if path := model.YAMLPath.ValueString(); path != "" {
		configuration.Path = &path
	}

	repo := &adoPipelines.ConfigurationRepository{}
	hasRepo := false
	if id := model.RepoID.ValueString(); id != "" {
		repo.Id = &id
		hasRepo = true
	}
	if name := model.RepoName.ValueString(); name != "" {
		repo.FullName = &name
		hasRepo = true
	}
	if connectionID := model.RepoServiceConnectionID.ValueString(); connectionID != "" {
		repo.Connection = &adoPipelines.ConfigurationRepositoryConnection{Id: &connectionID}
		hasRepo = true
	}
	if hasRepo {
		repoType := adoPipelines.RepositoryType(pipelineRepositoryTypeOrDefault(model.RepoType))
		repo.Type = &repoType
		configuration.Repository = repo
	}
	return configuration
}

// pipelineRepositoryTypeOrDefault is the repository type of the plan, azureReposGit when unset.
func pipelineRepositoryTypeOrDefault(repoType types.String) string {
	if repoType.IsNull() || repoType.IsUnknown() || repoType.ValueString() == "" {
		return pipelineRepositoryTypeAzureRepos
	}
	return repoType.ValueString()
}
