//go:build (all || data_task_groups) && !exclude_data_task_groups

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func hclTaskGroupsDataSource(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_task_group" "test" {
  project_id    = data.betterado_project.test.id
  name          = %[1]q
  friendly_name = %[1]q
  description   = "Acceptance test task group"
  category      = "Build"

  version = [{
    major = 1
    minor = 0
    patch = 0
  }]

  input = [{
    name  = "myParam"
    label = "My Parameter"
    type  = "string"
  }]

  task = [{
    display_name = "Echo Step"
    task_id      = "d9bafed4-0b18-4f58-968d-86655b4d2ce9"
    task_version = "2.*"
  }]
}

data "betterado_task_groups" "all" {
  project_id = betterado_task_group.test.project_id
}

data "betterado_task_groups" "ordered" {
  project_id  = betterado_task_group.test.project_id
  query_order = "createdOnDescending"
  top         = 1
}

data "betterado_task_groups" "by_name" {
  project_id = betterado_task_group.test.project_id
  names      = [betterado_task_group.test.name]
}

data "betterado_task_groups" "by_id" {
  project_id = betterado_task_group.test.project_id
  ids        = [betterado_task_group.test.id]
}
`, name, SharedFixtureProjectName)
}

// TestAccTaskGroupsDataSource_basic creates a task group and finds it again
// through the list, through the list ordered newest first, and through the task
// group filters by name and by id.
func TestAccTaskGroupsDataSource_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	config := hclTaskGroupsDataSource(name)
	groupNode := "betterado_task_group.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTaskGroupDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.betterado_task_groups.all", "id", groupNode, "project_id"),
					testutils.CheckNestedKeyExistsWithValue("data.betterado_task_groups.all", "name", name),
					resource.TestCheckResourceAttr("data.betterado_task_groups.ordered", "task_groups.#", "1"),
					resource.TestCheckResourceAttr("data.betterado_task_groups.by_name", "task_groups.#", "1"),
					resource.TestCheckResourceAttr("data.betterado_task_groups.by_name", "task_groups.0.name", name),
					resource.TestCheckResourceAttrPair("data.betterado_task_groups.by_name", "task_groups.0.id", groupNode, "id"),
					resource.TestCheckResourceAttr("data.betterado_task_groups.by_name", "task_groups.0.category", "Build"),
					resource.TestCheckResourceAttr("data.betterado_task_groups.by_name", "task_groups.0.version", "1.0.0"),
					resource.TestCheckResourceAttr("data.betterado_task_groups.by_name", "task_groups.0.task_count", "1"),
					resource.TestCheckResourceAttr("data.betterado_task_groups.by_id", "task_groups.#", "1"),
					resource.TestCheckResourceAttrPair("data.betterado_task_groups.by_id", "task_groups.0.id", groupNode, "id"),
					checkTaskGroupsEvidence(groupNode),
				),
			},
			// Idempotency: no perpetual diff.
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func checkTaskGroupsEvidence(groupNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[groupNode]
		if !ok {
			return fmt.Errorf("%s is not in the state", groupNode)
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building the client: %w", err)
		}
		groups, err := clients.TaskAgentClient.GetTaskGroups(context.Background(), taskagent.GetTaskGroupsArgs{Project: &projectID})
		if err != nil || groups == nil {
			return fmt.Errorf("listing the task groups of %s: %v", projectID, err)
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		_ = testutils.CaptureLiveEvidence("acceptance-data-task-groups", fmt.Sprintf("%s/%s/_apis/distributedtask/taskgroups?api-version=7.1-preview.1", orgURL, projectID), *groups)
		return nil
	}
}
