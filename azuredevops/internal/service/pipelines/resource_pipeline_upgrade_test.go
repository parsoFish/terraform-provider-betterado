//go:build all || resource_pipeline

package pipelines

import (
	"context"
	"testing"

	adoPipelines "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelines"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/upgradetest"
	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"
)

// pipelineUpgradeCase is a 2.0.2 YAML pipeline: the state 2.0.2 wrote (it had no repo_type,
// repo_name, repo_service_connection_id or web_url) and the configuration that made it. The
// service answers with the repository type only when withRepoType is set.
func pipelineUpgradeCase(t *testing.T, withRepoType bool) upgradetest.Case {
	t.Helper()
	repo := &adoPipelines.ConfigurationRepository{Id: converter.String("repo-guid")}
	if withRepoType {
		kind := adoPipelines.RepositoryTypeValues.AzureReposGit
		repo.Type = &kind
	}
	yaml := adoPipelines.ConfigurationTypeValues.Yaml
	mock := azdosdkmocks.NewMockPipelinesClient(gomock.NewController(t))
	mock.EXPECT().GetPipeline(gomock.Any(), gomock.Any()).Return(&adoPipelines.Pipeline{
		Id: converter.Int(3454), Name: converter.String("upgraded"), Folder: converter.String(`\upgraded-folder`),
		Revision: converter.Int(1), Url: converter.String("https://x/_apis/pipelines/3454?revision=1"),
		Configuration: &adoPipelines.PipelineConfiguration{Type: &yaml, Path: converter.String("azure-pipelines.yml"), Repository: repo},
	}, nil).AnyTimes()
	return upgradetest.Case{
		NewResource: NewPipelineResource,
		Client:      &client.AggregatedClient{PipelinesClient: mock, Ctx: context.Background()},
		State: map[string]any{
			"id": "3454", "project_id": "proj-guid", "name": "upgraded", "folder": `\upgraded-folder`,
			"configuration_type": "yaml", "repo_id": "repo-guid", "yaml_path": "azure-pipelines.yml",
			"revision": 1, "url": "https://x/_apis/pipelines/3454?revision=1",
		},
		Config: map[string]any{
			"project_id": "proj-guid", "name": "upgraded", "folder": `\upgraded-folder`,
			"configuration_type": "yaml", "repo_id": "repo-guid", "yaml_path": "azure-pipelines.yml",
		},
	}
}

// repo_type changes the repository a pipeline runs from, so a different value replaces the
// pipeline. A state without one (it did not exist) must not be planned a value as a replacement.
func TestPipelineUpgrade_repoTypeTheServiceDoesNotNameIsTheDefault(t *testing.T) {
	r := upgradetest.AssertEmptyPlan(t, pipelineUpgradeCase(t, false))
	repoType, set := r.RefreshedString(t, "repo_type")
	assert.True(t, set)
	assert.Equal(t, "azureReposGit", repoType)
}

func TestPipelineUpgrade_repoTypeTheServiceNamesPlansNothing(t *testing.T) {
	upgradetest.AssertEmptyPlan(t, pipelineUpgradeCase(t, true))
}

// A pipeline that is imported has no prior state: a repository type the service does not name
// is not made up, or an imported pipeline would plan a replacement for a type nobody reported.
func TestPipelineUpgrade_importedPipelineGetsNoRepoTypeTheServiceDidNotName(t *testing.T) {
	c := pipelineUpgradeCase(t, false)
	c.State = map[string]any{"id": "3454", "project_id": "proj-guid"}
	r := upgradetest.Run(t, c)
	assert.Empty(t, r.Errors)
	_, set := r.RefreshedString(t, "repo_type")
	assert.False(t, set, "the service named no type; the import does not invent one")
}

// An imported pipeline whose service names the type reads it.
func TestPipelineUpgrade_importedPipelineReadsTheRepoTypeTheServiceNames(t *testing.T) {
	c := pipelineUpgradeCase(t, true)
	c.State = map[string]any{"id": "3454", "project_id": "proj-guid"}
	r := upgradetest.Run(t, c)
	assert.Empty(t, r.Errors)
	repoType, set := r.RefreshedString(t, "repo_type")
	assert.True(t, set)
	assert.Equal(t, "azureReposGit", repoType)
}
