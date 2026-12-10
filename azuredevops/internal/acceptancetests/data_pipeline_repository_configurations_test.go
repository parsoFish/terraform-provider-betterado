//go:build (all || data_pipeline_repository_configurations) && !exclude_data_pipeline_repository_configurations

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/cix"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const pipelineRepositoryConfigurationsNode = "data.betterado_pipeline_repository_configurations.test"

// TestAccDataPipelineRepositoryConfigurations_basic reads the candidate pipeline configurations of a repository
// that holds one YAML file, and compares them with what the service reports.
func TestAccDataPipelineRepositoryConfigurations_basic(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	config := pipelineRepoAnalysisRepoHCL(repoName) + fmt.Sprintf(`
data "betterado_pipeline_repository_configurations" "test" {
  project_id      = data.betterado_project.test.id
  repository_type = "TfsGit"
  repository_id   = betterado_git_repository.test.id
  branch          = %q
  depends_on      = [betterado_git_repository_file.package]
}
`, pipelineRepoAnalysisBranch)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(pipelineRepositoryConfigurationsNode, "id"),
					resource.TestCheckResourceAttr(pipelineRepositoryConfigurationsNode, "configurations.#", "1"),
					resource.TestCheckResourceAttr(pipelineRepositoryConfigurationsNode, "configurations.0.path", "/azure-pipelines.yml"),
					resource.TestCheckResourceAttr(pipelineRepositoryConfigurationsNode, "configurations.0.content", pipelineRepoAnalysisYAML),
					resource.TestCheckResourceAttr(pipelineRepositoryConfigurationsNode, "configurations.0.is_base64_encoded", "false"),
					checkPipelineRepositoryConfigurationsAgainstTheService,
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkPipelineRepositoryConfigurationsAgainstTheService reads the configurations straight from the API and
// compares them with the data source, file by file.
func checkPipelineRepositoryConfigurationsAgainstTheService(s *terraform.State) error {
	ds, ok := s.RootModule().Resources[pipelineRepositoryConfigurationsNode]
	if !ok {
		return fmt.Errorf("%s is not in the state", pipelineRepositoryConfigurationsNode)
	}
	attrs := ds.Primary.Attributes
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("building the direct client: %w", err)
	}
	repositoryType, branch := attrs["repository_type"], attrs["branch"]
	files, err := clients.CixClient.GetConfigurations(context.Background(), cix.GetConfigurationsArgs{
		Project: pipelineRepoAnalysisStringPtr(attrs["project_id"]), RepositoryType: &repositoryType, RepositoryId: pipelineRepoAnalysisStringPtr(attrs["repository_id"]), Branch: &branch,
	})
	if err != nil {
		return fmt.Errorf("reading the configurations: %w", err)
	}
	if files == nil || attrs["configurations.#"] != strconv.Itoa(len(*files)) {
		return fmt.Errorf("the data source has %s configurations, the service %v", attrs["configurations.#"], files)
	}
	for i, file := range *files {
		prefix := fmt.Sprintf("configurations.%d.", i)
		if file.Path == nil || attrs[prefix+"path"] != *file.Path || file.Content == nil || attrs[prefix+"content"] != *file.Content {
			return fmt.Errorf("configuration %d differs: data source %q, service %v", i, attrs[prefix+"path"], file.Path)
		}
	}
	_ = testutils.CaptureLiveEvidence("acceptance-data-pipeline_repository_configurations",
		pipelineRepoAnalysisEvidenceURL(attrs["project_id"], "configurations", attrs["repository_id"]), files)
	return nil
}
