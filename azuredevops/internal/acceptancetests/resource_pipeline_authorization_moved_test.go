//go:build (all || resource_pipeline_authorization) && !exclude_resource_pipeline_authorization

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccPipelineAuthorization_movedFromResourceAuthorization authorizes an agent queue for all
// pipelines with betterado_resource_authorization of the released provider 2.0.2, then moves it
// to betterado_pipeline_authorization with a `moved` block under the built provider: the plan is a
// move with no replacement and no change, the authorization stays on the service, and the next plan
// is empty.
func TestAccPipelineAuthorization_movedFromResourceAuthorization(t *testing.T) {
	statemoveUseRegistryAddress(t)
	name := testutils.GenerateResourceName()
	oldNode := "betterado_resource_authorization.test"
	newNode := "betterado_pipeline_authorization.test"
	moved := hclAllPipelineAuthQueue(name) + statemoveBlock("betterado_resource_authorization", "betterado_pipeline_authorization", "test")

	resource.Test(t, resource.TestCase{
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_8_0)},
		PreCheck:               func() { testutils.PreCheck(t, nil) },
		CheckDestroy:           pipelineAuthorizationCheckDestroyed,
		Steps: []resource.TestStep{
			{
				ExternalProviders: statemoveReleasedProvider(),
				Config:            hclResourceAuthorizationRelease202(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(oldNode, "type", "queue"),
					resource.TestCheckResourceAttr(oldNode, "authorized", "true"),
				),
			},
			{
				ProtoV6ProviderFactories: testutils.GetProviderFactories(),
				Config:                   moved,
				ConfigPlanChecks:         statemoveMovedPlanChecks("betterado_resource_authorization", "betterado_pipeline_authorization", "test"),
				Check: resource.ComposeTestCheckFunc(
					statemoveHasNoResourceOfType("betterado_resource_authorization"),
					pipelineAuthorizationChecks(newNode, "queue", false),
				),
			},
			{
				ProtoV6ProviderFactories: testutils.GetProviderFactories(),
				Config:                   moved,
				PlanOnly:                 true,
				ExpectNonEmptyPlan:       false,
			},
		},
	})
}

// TestAccPipelineAuthorization_movedFromResourceAuthorization_onePipeline authorizes an agent queue for
// one pipeline with betterado_resource_authorization (definition_id) of the released provider 2.0.2,
// which writes through the build authorization routes, then moves it to
// betterado_pipeline_authorization (pipeline_id), which reads the pipeline permissions route: the
// plan is a move with no replacement and no change, so the two routes share one store, and the next
// plan is empty. The build definition is created by 2.0.2 and read by the built provider.
func TestAccPipelineAuthorization_movedFromResourceAuthorization_onePipeline(t *testing.T) {
	statemoveUseRegistryAddress(t)
	name := testutils.GenerateResourceName()
	oldNode := "betterado_resource_authorization.test"
	newNode := "betterado_pipeline_authorization.test"
	moved := hclPipelineAuthorizationOnePipeline(name) + statemoveBlock("betterado_resource_authorization", "betterado_pipeline_authorization", "test")

	resource.Test(t, resource.TestCase{
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_8_0)},
		PreCheck:               func() { testutils.PreCheck(t, nil) },
		CheckDestroy:           pipelineAuthorizationCheckDestroyed,
		Steps: []resource.TestStep{
			{
				ExternalProviders: statemoveReleasedProvider(),
				Config:            hclResourceAuthorizationRelease202OnePipeline(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(oldNode, "type", "queue"),
					resource.TestCheckResourceAttrSet(oldNode, "definition_id"),
				),
			},
			{
				ProtoV6ProviderFactories: testutils.GetProviderFactories(),
				Config:                   moved,
				ConfigPlanChecks:         statemoveMovedPlanChecks("betterado_resource_authorization", "betterado_pipeline_authorization", "test"),
				Check: resource.ComposeTestCheckFunc(
					statemoveHasNoResourceOfType("betterado_resource_authorization"),
					pipelineAuthorizationChecks(newNode, "queue", true),
				),
			},
			{
				ProtoV6ProviderFactories: testutils.GetProviderFactories(),
				Config:                   moved,
				PlanOnly:                 true,
				ExpectNonEmptyPlan:       false,
			},
		},
	})
}

// hclResourceAuthorizationRelease202OnePipeline is the configuration of the removed
// betterado_resource_authorization with a definition_id, as 2.0.2 accepts it: the build definition is
// declared with 2.0.2's attribute syntax for repository.
func hclResourceAuthorizationRelease202OnePipeline(name string) string {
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

  repository = [{
    repo_type = "TfsGit"
    repo_id   = data.betterado_git_repository.test.id
    yml_path  = "azure-pipelines.yml"
  }]
}

resource "betterado_resource_authorization" "test" {
  project_id    = data.betterado_project.test.id
  resource_id   = betterado_agent_queue.test.id
  definition_id = betterado_build_definition.test.id
  type          = "queue"
  authorized    = true
}
`, name, SharedFixtureProjectName)
}

// hclPipelineAuthorizationOnePipeline is the configuration the same objects have under the built provider.
func hclPipelineAuthorizationOnePipeline(name string) string {
	return hclPipelineAuthQueue(name)
}

// hclResourceAuthorizationRelease202 is the configuration of the removed betterado_resource_authorization,
// as 2.0.2 accepts it, over the queue of hclAllPipelineAuthQueue.
func hclResourceAuthorizationRelease202(name string) string {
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

resource "betterado_resource_authorization" "test" {
  project_id  = data.betterado_project.test.id
  resource_id = betterado_agent_queue.test.id
  type        = "queue"
  authorized  = true
}
`, name, SharedFixtureProjectName)
}
