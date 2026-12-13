//go:build (all || resource_pipeline_authorization) && !exclude_resource_pipeline_authorization

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccPipelineAuthorization_movedFromResourceAuthorization authorizes an agent queue for all
// pipelines with betterado_resource_authorization of the released provider 2.0.2, then moves it
// to betterado_pipeline_authorization with a `moved` block under the built provider: the plan is a
// move with no replacement and no change, the authorization stays on the service, and the next plan
// is empty.
func TestAccPipelineAuthorization_movedFromResourceAuthorization(t *testing.T) {
	testutils.LockSharedObjects(t)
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
// plan is empty. The build definition is made through the API by the test (2.0.2 cannot create one
// with its repository attribute) and removed when the test ends.
func TestAccPipelineAuthorization_movedFromResourceAuthorization_onePipeline(t *testing.T) {
	testutils.LockSharedObjects(t)
	statemoveUseRegistryAddress(t)
	name := testutils.GenerateResourceName()
	definitionID := pipelineAuthorizationMoveCreateDefinition(t)
	oldNode := "betterado_resource_authorization.test"
	newNode := "betterado_pipeline_authorization.test"
	moved := hclPipelineAuthorizationOnePipeline(name, definitionID) + statemoveBlock("betterado_resource_authorization", "betterado_pipeline_authorization", "test")

	resource.Test(t, resource.TestCase{
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_8_0)},
		PreCheck:               func() { testutils.PreCheck(t, nil) },
		CheckDestroy:           pipelineAuthorizationCheckDestroyed,
		Steps: []resource.TestStep{
			{
				ExternalProviders: statemoveReleasedProvider(),
				Config:            hclResourceAuthorizationRelease202OnePipeline(name, definitionID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(oldNode, "type", "queue"),
					resource.TestCheckResourceAttr(oldNode, "definition_id", fmt.Sprint(definitionID)),
				),
			},
			{
				ProtoV6ProviderFactories: testutils.GetProviderFactories(),
				Config:                   moved,
				ConfigPlanChecks:         statemoveMovedPlanChecks("betterado_resource_authorization", "betterado_pipeline_authorization", "test"),
				Check: resource.ComposeTestCheckFunc(
					statemoveHasNoResourceOfType("betterado_resource_authorization"),
					pipelineAuthorizationChecks(newNode, "queue", true),
					resource.TestCheckResourceAttr(newNode, "pipeline_id", fmt.Sprint(definitionID)),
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

// pipelineAuthorizationMoveCreateDefinition makes a build definition in the shared fixture project
// through the API and removes it when the test ends; one already gone is fine.
func pipelineAuthorizationMoveCreateDefinition(t *testing.T) int {
	t.Helper()
	clients, err := testutils.GetDirectClient()
	if err != nil {
		t.Fatalf("direct client: %v", err)
	}
	project, err := clients.CoreClient.GetProject(context.Background(), core.GetProjectArgs{ProjectId: converter.String(SharedFixtureProjectName)})
	if err != nil || project == nil || project.Id == nil {
		t.Fatalf("looking up the shared fixture project: %v", err)
	}
	projectID := project.Id.String()
	repo, err := clients.GitReposClient.GetRepository(context.Background(), git.GetRepositoryArgs{
		Project: converter.String(projectID), RepositoryId: converter.String(SharedFixtureProjectName),
	})
	if err != nil || repo == nil || repo.Id == nil {
		t.Fatalf("looking up the shared fixture repository: %v", err)
	}
	created := createFixtureBuildDefinition(t, clients, projectID, repo.Id.String(), testutils.GenerateResourceName())
	if created == nil || created.Id == nil {
		t.Fatalf("the build definition has no id")
	}
	definitionID := *created.Id
	t.Cleanup(func() {
		err := clients.BuildClient.DeleteDefinition(context.Background(), build.DeleteDefinitionArgs{
			Project: converter.String(projectID), DefinitionId: converter.Int(definitionID),
		})
		if err != nil && !utils.ResponseWasNotFound(err) {
			t.Errorf("deleting build definition %d: %v", definitionID, err)
		}
	})
	return definitionID
}

// hclPipelineAuthorizationOnePipelineBase is the queue both configurations authorize.
func hclPipelineAuthorizationOnePipelineBase(name string) string {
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
`, name, SharedFixtureProjectName)
}

// hclResourceAuthorizationRelease202OnePipeline is the configuration of the removed
// betterado_resource_authorization with a definition_id, as 2.0.2 accepts it.
func hclResourceAuthorizationRelease202OnePipeline(name string, definitionID int) string {
	return hclPipelineAuthorizationOnePipelineBase(name) + fmt.Sprintf(`
resource "betterado_resource_authorization" "test" {
  project_id    = data.betterado_project.test.id
  resource_id   = betterado_agent_queue.test.id
  definition_id = %d
  type          = "queue"
  authorized    = true
}
`, definitionID)
}

// hclPipelineAuthorizationOnePipeline is the configuration the same authorization has under the built provider.
func hclPipelineAuthorizationOnePipeline(name string, definitionID int) string {
	return hclPipelineAuthorizationOnePipelineBase(name) + fmt.Sprintf(`
resource "betterado_pipeline_authorization" "test" {
  project_id  = data.betterado_project.test.id
  resource_id = betterado_agent_queue.test.id
  pipeline_id = %d
  type        = "queue"
}
`, definitionID)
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
