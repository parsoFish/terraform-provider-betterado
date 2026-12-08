//go:build (all || resource_pipeline_authorization) && !exclude_resource_pipeline_authorization

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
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
		PreCheck:     func() { testutils.PreCheck(t, nil) },
		CheckDestroy: pipelineAuthorizationCheckDestroyed,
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
