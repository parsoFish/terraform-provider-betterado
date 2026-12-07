//go:build (all || data_pipeline_authorization) && !exclude_data_pipeline_authorization

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccPipelineAuthorizationDataSource_queue reads the authorization of a queue that has every
// pipeline and one pipeline authorized, and of a queue nothing is authorized to use.
func TestAccPipelineAuthorizationDataSource_queue(t *testing.T) {
	name := testutils.GenerateResourceName()
	config := hclPipelineAuthorizationDataSourceQueue(name)
	authorized := "data.betterado_pipeline_authorization.authorized"
	unauthorized := "data.betterado_pipeline_authorization.unauthorized"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             pipelineAuthorizationCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(authorized, "id"),
					resource.TestCheckResourceAttrPair(authorized, "resource_id", "betterado_agent_queue.authorized", "id"),
					resource.TestCheckResourceAttr(authorized, "type", "queue"),
					resource.TestCheckResourceAttr(authorized, "authorized", "true"),
					resource.TestCheckResourceAttrPair(authorized, "authorized_by", "betterado_pipeline_authorization.all", "authorized_by"),
					resource.TestCheckResourceAttrSet(authorized, "authorized_on"),
					resource.TestCheckResourceAttr(authorized, "pipelines.#", "1"),
					resource.TestCheckResourceAttrPair(authorized, "pipelines.0.id", "betterado_build_definition.test", "id"),
					resource.TestCheckResourceAttr(authorized, "pipelines.0.authorized", "true"),
					resource.TestCheckResourceAttrSet(authorized, "pipelines.0.authorized_by"),
					resource.TestCheckResourceAttrSet(authorized, "pipelines.0.authorized_on"),

					resource.TestCheckResourceAttr(unauthorized, "authorized", "false"),
					resource.TestCheckNoResourceAttr(unauthorized, "authorized_by"),
					resource.TestCheckResourceAttr(unauthorized, "pipelines.#", "0"),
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

// TestAccPipelineAuthorizationDataSource_endpoint reads the authorization of a service endpoint.
func TestAccPipelineAuthorizationDataSource_endpoint(t *testing.T) {
	config := hclPipelineAuthorizationDataSourceEndpoint(testutils.GenerateResourceName())
	node := "data.betterado_pipeline_authorization.endpoint"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             pipelineAuthorizationCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(node, "resource_id", "betterado_serviceendpoint_github.test", "id"),
					resource.TestCheckResourceAttr(node, "type", "endpoint"),
					resource.TestCheckResourceAttr(node, "authorized", "true"),
					resource.TestCheckResourceAttrSet(node, "authorized_by"),
					resource.TestCheckResourceAttr(node, "pipelines.#", "0"),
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

func hclPipelineAuthorizationDataSourceQueue(name string) string {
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

resource "betterado_agent_pool" "authorized" {
  name           = "%[1]s-a"
  auto_provision = false
  auto_update    = false
}

resource "betterado_agent_queue" "authorized" {
  project_id    = data.betterado_project.test.id
  agent_pool_id = betterado_agent_pool.authorized.id
}

resource "betterado_agent_pool" "unauthorized" {
  name           = "%[1]s-u"
  auto_provision = false
  auto_update    = false
}

resource "betterado_agent_queue" "unauthorized" {
  project_id    = data.betterado_project.test.id
  agent_pool_id = betterado_agent_pool.unauthorized.id
}

resource "betterado_pipeline_authorization" "all" {
  project_id  = data.betterado_project.test.id
  resource_id = betterado_agent_queue.authorized.id
  type        = "queue"
}

resource "betterado_pipeline_authorization" "one" {
  project_id  = data.betterado_project.test.id
  resource_id = betterado_agent_queue.authorized.id
  type        = "queue"
  pipeline_id = betterado_build_definition.test.id
}

data "betterado_pipeline_authorization" "authorized" {
  project_id  = data.betterado_project.test.id
  resource_id = betterado_agent_queue.authorized.id
  type        = "queue"

  depends_on = [
    betterado_pipeline_authorization.all,
    betterado_pipeline_authorization.one,
  ]
}

data "betterado_pipeline_authorization" "unauthorized" {
  project_id  = data.betterado_project.test.id
  resource_id = betterado_agent_queue.unauthorized.id
  type        = "queue"
}
`, name, SharedFixtureProjectName)
}

func hclPipelineAuthorizationDataSourceEndpoint(name string) string {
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

data "betterado_pipeline_authorization" "endpoint" {
  project_id  = data.betterado_project.test.id
  resource_id = betterado_serviceendpoint_github.test.id
  type        = "endpoint"

  depends_on = [betterado_pipeline_authorization.test]
}
`, name, SharedFixtureProjectName)
}
