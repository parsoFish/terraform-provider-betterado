//go:build (all || resource_pipeline) && !exclude_resource_pipeline

package acceptancetests

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// Environment the GitHub-backed pipeline test needs: a GitHub repository ("owner/name") that holds
// a YAML pipeline file at the root, and a GitHub personal access token that can read it.
const (
	pipelineGitHubRepoEnv = "AZDO_TEST_GITHUB_REPO"
	pipelineGitHubPATEnv  = "AZDO_GITHUB_SERVICE_CONNECTION_PAT"
	pipelineGitHubPathEnv = "AZDO_TEST_GITHUB_YAML_PATH"
)

// TestAccPipeline_gitHub creates a yaml pipeline whose repository is on GitHub, through a GitHub
// service connection. It skips unless the organisation owner supplies a GitHub repository.
func TestAccPipeline_gitHub(t *testing.T) {
	testutils.PreCheck(t, nil)
	repo := os.Getenv(pipelineGitHubRepoEnv)
	pat := os.Getenv(pipelineGitHubPATEnv)
	if repo == "" || pat == "" {
		t.Skipf("%s and %s not set: a GitHub repository with a YAML file and a token are needed", pipelineGitHubRepoEnv, pipelineGitHubPATEnv)
	}
	yamlPath := os.Getenv(pipelineGitHubPathEnv)
	if yamlPath == "" {
		yamlPath = "azure-pipelines.yml"
	}
	name := testutils.GenerateResourceName()
	tfNode := "betterado_pipeline.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkPipelineDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclPipelineGitHub(name, repo, pat, yamlPath),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "repo_type", "gitHub"),
					resource.TestCheckResourceAttr(tfNode, "repo_name", repo),
					resource.TestCheckResourceAttr(tfNode, "yaml_path", yamlPath),
					resource.TestCheckResourceAttrPair(tfNode, "repo_service_connection_id", "betterado_serviceendpoint_github.test", "id"),
					resource.TestCheckResourceAttrSet(tfNode, "web_url"),
				),
			},
			{
				Config:             hclPipelineGitHub(name, repo, pat, yamlPath),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// hclPipelineGitHub is a GitHub-backed yaml pipeline with the service connection it needs.
func hclPipelineGitHub(name, repo, pat, yamlPath string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[5]q
}

resource "betterado_serviceendpoint_github" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  personal_access_token = %[3]q
}

resource "betterado_pipeline" "test" {
  project_id                 = data.betterado_project.test.id
  name                       = %[1]q
  repo_type                  = "gitHub"
  repo_name                  = %[2]q
  repo_service_connection_id = betterado_serviceendpoint_github.test.id
  yaml_path                  = %[4]q
}
`, name, repo, pat, yamlPath, SharedFixtureProjectName)
}
