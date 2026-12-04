//go:build (all || resource_pipeline_authorization) && !exclude_resource_pipeline_authorization

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// Every scenario below runs in the shared standing fixture project and goes through
// pipelineAuthorizationRunScenario (apply and read back, idempotent re-plan, import, destroy).

func TestAccPipelineAuthorization_allPipeline_queue(t *testing.T) {
	pipelineAuthorizationRunScenario(t, "betterado_pipeline_authorization.test", "queue", false, hclAllPipelineAuthQueue(testutils.GenerateResourceName()))
}

func TestAccPipelineAuthorization_pipeline_queue(t *testing.T) {
	pipelineAuthorizationRunScenario(t, "betterado_pipeline_authorization.test", "queue", true, hclPipelineAuthQueue(testutils.GenerateResourceName()))
}

func TestAccPipelineAuthorization_multiPipeline_queue(t *testing.T) {
	pipelineAuthorizationRunScenario(t, "betterado_pipeline_authorization.test", "queue", true, hclMultiPipelineAuthQueue(testutils.GenerateResourceName()))
}

func TestAccPipelineAuthorization_allPipelineWithPipeline_queue(t *testing.T) {
	// "test" authorizes one pipeline, "test_all" every pipeline, on the same queue.
	pipelineAuthorizationRunScenario(t, "betterado_pipeline_authorization.test", "queue", true,
		hclAllPipelineWithPipoelineAuthQueue(testutils.GenerateResourceName()),
		pipelineAuthorizationChecks("betterado_pipeline_authorization.test_all", "queue", false))
}

func TestAccPipelineAuthorization_allPipeline_environment(t *testing.T) {
	pipelineAuthorizationRunScenario(t, "betterado_pipeline_authorization.test", "environment", false, hclAllPipelineAuthEnvironment(testutils.GenerateResourceName()))
}

func TestAccPipelineAuthorization_pipeline_environment(t *testing.T) {
	pipelineAuthorizationRunScenario(t, "betterado_pipeline_authorization.test", "environment", true, hclPipelineAuthEnvironment(testutils.GenerateResourceName()))
}

func TestAccPipelineAuthorization_allPipeline_variableGroup(t *testing.T) {
	pipelineAuthorizationRunScenario(t, "betterado_pipeline_authorization.test", "variablegroup", false, hclAllPipelineAuthVariableGroup(testutils.GenerateResourceName()))
}

func TestAccPipelineAuthorization_pipeline_variableGroup(t *testing.T) {
	pipelineAuthorizationRunScenario(t, "betterado_pipeline_authorization.test", "variablegroup", true, hclPipelineAuthVariableGroup(testutils.GenerateResourceName()))
}

func TestAccPipelineAuthorization_allPipeline_endpoint(t *testing.T) {
	pipelineAuthorizationRunScenario(t, "betterado_pipeline_authorization.test", "endpoint", false, hclAllPipelineAuthEndpoint(testutils.GenerateResourceName()))
}

func TestAccPipelineAuthorization_pipeline_endpoint(t *testing.T) {
	pipelineAuthorizationRunScenario(t, "betterado_pipeline_authorization.test", "endpoint", true, hclPipelineAuthEndpoint(testutils.GenerateResourceName()))
}

func TestAccPipelineAuthorization_allPipeline_repository(t *testing.T) {
	pipelineAuthorizationRunScenario(t, "betterado_pipeline_authorization.test", "repository", false, hclAllPipelineAuthRepository(testutils.GenerateResourceName()))
}

func TestAccPipelineAuthorization_pipeline_repository(t *testing.T) {
	pipelineAuthorizationRunScenario(t, "betterado_pipeline_authorization.test", "repository", true, hclPipelineAuthRepository(testutils.GenerateResourceName()))
}

func TestAccPipelineAuthorization_pipeline_cross_project_repository(t *testing.T) {
	pipelineAuthorizationRunScenario(t, "betterado_pipeline_authorization.test", "repository", true, hclPipelineAuthCrossProjectRepository(testutils.GenerateResourceName()))
}

func TestAccPipelineAuthorization_queue_import(t *testing.T) {
	resourceName := "betterado_pipeline_authorization.import_test"
	config := hclPipelineAuthorizationQueueConfig(testutils.GenerateResourceName())

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             pipelineAuthorizationCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  pipelineAuthorizationChecks(resourceName, "queue", false),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Import by the documented "<project_id>/<type>/<resource_id>" form.
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs, ok := s.RootModule().Resources[resourceName]
					if !ok {
						return "", fmt.Errorf("resource not found in state: %s", resourceName)
					}
					projectID := rs.Primary.Attributes["project_id"]
					resourceID := rs.Primary.Attributes["resource_id"]
					typ := rs.Primary.Attributes["type"]

					if projectID == "" || typ == "" || resourceID == "" {
						return "", fmt.Errorf("missing required attributes for import id (project_id=%q type=%q resource_id=%q)", projectID, typ, resourceID)
					}

					return fmt.Sprintf("%s/%s/%s", projectID, typ, resourceID), nil
				},
			},
		},
	})
}

// ── HCL fixtures ─────────────────────────────────────────────────────────────
//
// All fixtures use the shared standing fixture project (betterado-standing-demo)
// via a data source lookup. The org is at the 1000-project cap; creating a new
// project per test run will fail. Per-run sub-resources (agent pools, queues,
// environments, variable groups, service endpoints, build definitions) are
// created with unique names and destroyed in the test's CheckDestroy / Terraform
// destroy phase — they don't count toward the project cap.

func hclAllPipelineAuthQueue(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_agent_pool" "test" {
  name           = %[1]q
  auto_provision = false
  auto_update    = false
}

resource "betterado_agent_queue" "test" {
  project_id    = data.betterado_project.test.id
  agent_pool_id = betterado_agent_pool.test.id
}

resource "betterado_pipeline_authorization" "test" {
  project_id  = data.betterado_project.test.id
  resource_id = betterado_agent_queue.test.id
  type        = "queue"
}
`, name, SharedFixtureProjectName)
}

func hclPipelineAuthQueue(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_agent_pool" "test" {
  name           = %[1]q
  auto_provision = false
  auto_update    = false
}

resource "betterado_agent_queue" "test" {
  project_id    = data.betterado_project.test.id
  agent_pool_id = betterado_agent_pool.test.id
}

data "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
}

resource "betterado_build_definition" "test" {
  project_id = data.betterado_project.test.id
  name       = %[1]q

  repository {
    repo_type = "TfsGit"
    repo_id   = data.betterado_git_repository.test.id
    yml_path  = "azure-pipelines.yml"
  }
}

resource "betterado_pipeline_authorization" "test" {
  project_id  = data.betterado_project.test.id
  resource_id = betterado_agent_queue.test.id
  pipeline_id = betterado_build_definition.test.id
  type        = "queue"
}
`, name, SharedFixtureProjectName)
}

func hclMultiPipelineAuthQueue(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_agent_pool" "test" {
  name           = %[1]q
  auto_provision = false
  auto_update    = false
}

resource "betterado_agent_queue" "test" {
  project_id    = data.betterado_project.test.id
  agent_pool_id = betterado_agent_pool.test.id
}

data "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
}

resource "betterado_build_definition" "test" {
  project_id = data.betterado_project.test.id
  name       = %[1]q

  repository {
    repo_type = "TfsGit"
    repo_id   = data.betterado_git_repository.test.id
    yml_path  = "azure-pipelines.yml"
  }
}

resource "betterado_build_definition" "test2" {
  project_id = data.betterado_project.test.id
  name       = "%[1]s-2"

  repository {
    repo_type = "TfsGit"
    repo_id   = data.betterado_git_repository.test.id
    yml_path  = "azure-pipelines.yml"
  }
}

resource "betterado_pipeline_authorization" "test" {
  project_id  = data.betterado_project.test.id
  resource_id = betterado_agent_queue.test.id
  pipeline_id = betterado_build_definition.test.id
  type        = "queue"
}

resource "betterado_pipeline_authorization" "test2" {
  project_id  = data.betterado_project.test.id
  resource_id = betterado_agent_queue.test.id
  pipeline_id = betterado_build_definition.test2.id
  type        = "queue"
}
`, name, SharedFixtureProjectName)
}

func hclAllPipelineWithPipoelineAuthQueue(name string) string {
	{
		return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_agent_pool" "test" {
  name           = %[1]q
  auto_provision = false
  auto_update    = false
}

resource "betterado_agent_queue" "test" {
  project_id    = data.betterado_project.test.id
  agent_pool_id = betterado_agent_pool.test.id
}

data "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
}

resource "betterado_build_definition" "test" {
  project_id = data.betterado_project.test.id
  name       = %[1]q

  repository {
    repo_type = "TfsGit"
    repo_id   = data.betterado_git_repository.test.id
    yml_path  = "azure-pipelines.yml"
  }
}

resource "betterado_pipeline_authorization" "test" {
  project_id  = data.betterado_project.test.id
  resource_id = betterado_agent_queue.test.id
  pipeline_id = betterado_build_definition.test.id
  type        = "queue"
}

resource "betterado_pipeline_authorization" "test_all" {
  project_id  = data.betterado_project.test.id
  resource_id = betterado_agent_queue.test.id
  type        = "queue"
}

`, name, SharedFixtureProjectName)
	}
}

func hclAllPipelineAuthEnvironment(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_environment" "test" {
  project_id = data.betterado_project.test.id
  name       = %[1]q
}

resource "betterado_pipeline_authorization" "test" {
  project_id  = data.betterado_project.test.id
  resource_id = betterado_environment.test.id
  type        = "environment"
}
`, name, SharedFixtureProjectName)
}

func hclPipelineAuthEnvironment(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_environment" "test" {
  project_id = data.betterado_project.test.id
  name       = %[1]q
}

data "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
}

resource "betterado_build_definition" "test" {
  project_id = data.betterado_project.test.id
  name       = %[1]q

  repository {
    repo_type = "TfsGit"
    repo_id   = data.betterado_git_repository.test.id
    yml_path  = "azure-pipelines.yml"
  }
}

resource "betterado_pipeline_authorization" "test" {
  project_id  = data.betterado_project.test.id
  resource_id = betterado_environment.test.id
  type        = "environment"
  pipeline_id = betterado_build_definition.test.id
}
`, name, SharedFixtureProjectName)
}

func hclAllPipelineAuthVariableGroup(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_variable_group" "test" {
  project_id   = data.betterado_project.test.id
  name         = %[1]q
  allow_access = true

  variable = [{
    name  = "key1"
    value = "val1"
  }]
}

resource "betterado_pipeline_authorization" "test" {
  project_id  = data.betterado_project.test.id
  resource_id = betterado_variable_group.test.id
  type        = "variablegroup"
}
`, name, SharedFixtureProjectName)
}

func hclPipelineAuthVariableGroup(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_variable_group" "test" {
  project_id   = data.betterado_project.test.id
  name         = %[1]q
  allow_access = true

  variable = [{
    name  = "key1"
    value = "val1"
  }]
}

data "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
}

resource "betterado_build_definition" "test" {
  project_id = data.betterado_project.test.id
  name       = %[1]q

  repository {
    repo_type = "TfsGit"
    repo_id   = data.betterado_git_repository.test.id
    yml_path  = "azure-pipelines.yml"
  }
}

resource "betterado_pipeline_authorization" "test" {
  project_id  = data.betterado_project.test.id
  resource_id = betterado_variable_group.test.id
  type        = "variablegroup"
  pipeline_id = betterado_build_definition.test.id
}
`, name, SharedFixtureProjectName)
}

func hclAllPipelineAuthEndpoint(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_serviceendpoint_github" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q

  personal_access_token = "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
}

resource "betterado_pipeline_authorization" "test" {
  project_id  = data.betterado_project.test.id
  resource_id = betterado_serviceendpoint_github.test.id
  type        = "endpoint"
}
`, name, SharedFixtureProjectName)
}

func hclPipelineAuthEndpoint(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_serviceendpoint_github" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q

  personal_access_token = "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
}

data "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
}

resource "betterado_build_definition" "test" {
  project_id = data.betterado_project.test.id
  name       = %[1]q

  repository {
    repo_type = "TfsGit"
    repo_id   = data.betterado_git_repository.test.id
    yml_path  = "azure-pipelines.yml"
  }
}

resource "betterado_pipeline_authorization" "test" {
  project_id  = data.betterado_project.test.id
  resource_id = betterado_serviceendpoint_github.test.id
  type        = "endpoint"
  pipeline_id = betterado_build_definition.test.id
}
`, name, SharedFixtureProjectName)
}

func hclAllPipelineAuthRepository(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

data "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
}

resource "betterado_pipeline_authorization" "test" {
  project_id  = data.betterado_project.test.id
  resource_id = data.betterado_git_repository.test.id
  type        = "repository"
}
`, name, SharedFixtureProjectName)
}

func hclPipelineAuthRepository(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

data "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
}

resource "betterado_build_definition" "test" {
  project_id = data.betterado_project.test.id
  name       = %[1]q

  repository {
    repo_type = "TfsGit"
    repo_id   = data.betterado_git_repository.test.id
    yml_path  = "azure-pipelines.yml"
  }
}

resource "betterado_pipeline_authorization" "test" {
  project_id  = data.betterado_project.test.id
  resource_id = data.betterado_git_repository.test.id
  pipeline_id = betterado_build_definition.test.id
  type        = "repository"
}
`, name, SharedFixtureProjectName)
}

// hclPipelineAuthCrossProjectRepository creates a pipeline authorization that
// allows a pipeline in the standing-demo project to access a repository in
// the same standing-demo project (cross-project is simulated using the same
// project for both ends since we cannot create new projects).
func hclPipelineAuthCrossProjectRepository(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

data "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
}

resource "betterado_build_definition" "test" {
  project_id = data.betterado_project.test.id
  name       = %[1]q

  repository {
    repo_type = "TfsGit"
    repo_id   = data.betterado_git_repository.test.id
    yml_path  = "azure-pipelines.yml"
  }
}

resource "betterado_pipeline_authorization" "test" {
  project_id  = data.betterado_project.test.id
  resource_id = data.betterado_git_repository.test.id
  type        = "repository"

  pipeline_id         = betterado_build_definition.test.id
  pipeline_project_id = data.betterado_project.test.id
}
`, name, SharedFixtureProjectName)
}

// hclPipelineAuthorizationQueueConfig creates a pipeline authorization for
// a queue in the standing-demo project (no new project created).
func hclPipelineAuthorizationQueueConfig(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

data "betterado_agent_queue" "default" {
  project_id = data.betterado_project.test.id
  name       = "Default"
}

resource "betterado_pipeline_authorization" "import_test" {
  project_id  = data.betterado_project.test.id
  type        = "queue"
  resource_id = data.betterado_agent_queue.default.id
}
`, name, SharedFixtureProjectName)
}
