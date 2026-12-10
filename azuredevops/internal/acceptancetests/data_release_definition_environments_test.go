//go:build (all || data_release_definition_environments) && !exclude_data_release_definition_environments

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releasereads"
)

// TestAccDataReleaseDefinitionEnvironments_Basic creates a task group and a release definition whose
// stage runs it, then reads the where-used listing of the task group: the stage reads back with its
// release definition. A second task group no definition uses lists nothing.
func TestAccDataReleaseDefinitionEnvironments_Basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	node := "data.betterado_release_definition_environments.test"
	unusedNode := "data.betterado_release_definition_environments.unused"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkReleaseDefinitionEnvironmentsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclDataReleaseDefinitionEnvironments(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(node, "task_group_id", "betterado_task_group.test", "id"),
					resource.TestCheckResourceAttr(node, "environments.#", "1"),
					resource.TestCheckResourceAttr(node, "environments.0.definition_environment_name", "Production"),
					resource.TestCheckResourceAttrSet(node, "environments.0.definition_environment_id"),
					resource.TestCheckResourceAttr(node, "environments.0.release_definition_name", name),
					resource.TestCheckResourceAttrPair(node, "environments.0.release_definition_id", "betterado_release_definition.test", "id"),
					resource.TestCheckResourceAttr(unusedNode, "environments.#", "0"),
					captureReleaseDefinitionEnvironmentsEvidence(node),
				),
			},
			// Idempotency.
			{
				Config:             hclDataReleaseDefinitionEnvironments(name),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclDataReleaseDefinitionEnvironments(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[2]q
}

resource "betterado_task_group" "test" {
  project_id    = data.betterado_project.project.id
  name          = %[1]q
  friendly_name = %[1]q
  description   = "Release definition environments acceptance test"
  category      = "Deploy"

  version = [{
    major = 1
    minor = 0
    patch = 0
  }]

  task = [{
    display_name = "Echo Step"
    task_id      = "d9bafed4-0b18-4f58-968d-86655b4d2ce9"
    task_version = "2.*"
  }]
}

resource "betterado_release_definition" "test" {
  name       = %[1]q
  project_id = data.betterado_project.project.id

  stages = [{
    name = "Production"
    rank = 1

    deploy_phase = [{
      name       = "Agent job"
      rank       = 1
      phase_type = "agentBasedDeployment"

      workflow_task = [{
        display_name    = "Task group"
        task_id         = betterado_task_group.test.id
        version_spec    = "1.*"
        enabled         = true
        definition_type = "metaTask"
      }]
    }]

    retention_policy = [{
      days_to_keep     = 30
      releases_to_keep = 3
      retain_build     = true
    }]

    pre_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]

    post_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]
  }]
}

data "betterado_release_definition_environments" "test" {
  project_id    = data.betterado_project.project.id
  task_group_id = betterado_task_group.test.id

  depends_on = [betterado_release_definition.test]
}

data "betterado_release_definition_environments" "unused" {
  project_id    = data.betterado_project.project.id
  task_group_id = %[3]q
}
`, name, SharedFixtureProjectName, uuid.NewString())
}

// captureReleaseDefinitionEnvironmentsEvidence records the live API response the data source was read from.
func captureReleaseDefinitionEnvironmentsEvidence(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return nil
		}
		projectID := res.Primary.Attributes["project_id"]
		taskGroupID, err := uuid.Parse(res.Primary.Attributes["task_group_id"])
		if err != nil {
			return nil
		}
		clients, err := getDirectClient()
		if err != nil {
			return nil // best-effort evidence
		}
		got, err := clients.ReleaseReadsClient.GetDefinitionEnvironments(context.Background(), releasereads.GetDefinitionEnvironmentsArgs{Project: &projectID, TaskGroupID: &taskGroupID})
		if err != nil || got == nil {
			return nil
		}
		url := fmt.Sprintf("%s/%s/_apis/release/definitionEnvironments?taskGroupId=%s&api-version=7.1", releaseReadsAccReleaseHostURL(), projectID, taskGroupID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-release-definition-environments", url, *got)
		return nil
	}
}

// checkReleaseDefinitionEnvironmentsDestroyed asserts the release definition and the task group of the
// test are gone.
func checkReleaseDefinitionEnvironmentsDestroyed(s *terraform.State) error {
	if err := releaseReadsAccCheckDefinitionsGone(s); err != nil {
		return err
	}
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("building the client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_task_group" {
			continue
		}
		projectID := res.Primary.Attributes["project_id"]
		tgID, err := uuid.Parse(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("task group ID %q cannot be parsed: %w", res.Primary.ID, err)
		}
		if err := testutils.EventuallyGone(func() error {
			groups, err := clients.TaskAgentClient.GetTaskGroups(context.Background(), taskagent.GetTaskGroupsArgs{Project: &projectID, TaskGroupId: &tgID})
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return fmt.Errorf("reading task group %s after destroy: %w", tgID, err)
			}
			if groups != nil && len(*groups) > 0 {
				return fmt.Errorf("task group %s still exists after destroy", tgID)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}
