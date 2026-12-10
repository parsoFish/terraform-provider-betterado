//go:build (all || data_task_group_revisions) && !exclude_data_task_group_revisions

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/taskagentlibrary"
)

// TestAccTaskGroupRevisionsDataSource_basic creates a task group, reads its history (one `add`
// revision), changes the task group and reads the history again (an `update` revision more).
func TestAccTaskGroupRevisionsDataSource_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfRes := "betterado_task_group.test"
	tfData := "data.betterado_task_group_revisions.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTaskGroupDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTaskGroupRevisionsDataSource(name, "first description"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfData, "task_group_id", tfRes, "id"),
					resource.TestCheckResourceAttrPair(tfData, "project_id", tfRes, "project_id"),
					resource.TestCheckResourceAttr(tfData, "revisions.#", "1"),
					resource.TestCheckResourceAttr(tfData, "revisions.0.revision", "1"),
					resource.TestCheckResourceAttr(tfData, "revisions.0.major_version", "1"),
					resource.TestCheckResourceAttr(tfData, "revisions.0.change_type", "add"),
					resource.TestCheckResourceAttrSet(tfData, "revisions.0.changed_by"),
					resource.TestCheckResourceAttrSet(tfData, "revisions.0.changed_date"),
					resource.TestCheckResourceAttrSet(tfData, "revisions.0.file_id"),
					captureTaskGroupRevisionsEvidence(tfRes, 1),
				),
			},
			{
				Config:             hclTaskGroupRevisionsDataSource(name, "first description"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclTaskGroupRevisionsDataSource(name, "second description"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfRes, "description", "second description"),
					resource.TestCheckResourceAttr(tfData, "revisions.#", "2"),
					resource.TestCheckResourceAttr(tfData, "revisions.0.change_type", "add"),
					resource.TestCheckResourceAttr(tfData, "revisions.1.revision", "2"),
					resource.TestCheckResourceAttr(tfData, "revisions.1.change_type", "update"),
					resource.TestCheckResourceAttrSet(tfData, "revisions.1.changed_date"),
					captureTaskGroupRevisionsEvidence(tfRes, 2),
				),
			},
		},
	})
}

func hclTaskGroupRevisionsDataSource(name, description string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[3]q
}

resource "betterado_task_group" "test" {
  project_id    = data.betterado_project.test.id
  name          = %[1]q
  friendly_name = %[1]q
  description   = %[2]q
  category      = "Build"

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

data "betterado_task_group_revisions" "test" {
  project_id    = betterado_task_group.test.project_id
  task_group_id = betterado_task_group.test.id

  # read after the task group is changed, not before
  depends_on = [betterado_task_group.test]
}
`, name, description, SharedFixtureProjectName)
}

// captureTaskGroupRevisionsEvidence reads the history straight from the API, checks its length, and
// records it as live evidence.
func captureTaskGroupRevisionsEvidence(tfRes string, want int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfRes]
		if !ok {
			return fmt.Errorf("%s not found in the state", tfRes)
		}
		taskGroupID, err := uuid.Parse(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("task group id %q: %v", res.Primary.ID, err)
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		revisions, err := clients.TaskAgentLibraryClient.ListTaskGroupRevisions(context.Background(), &taskagentlibrary.ListTaskGroupRevisionsArgs{
			Project:     &projectID,
			TaskGroupID: &taskGroupID,
		})
		if err != nil {
			return fmt.Errorf("reading the revisions of task group %s: %v", taskGroupID, err)
		}
		if revisions == nil || len(*revisions) != want {
			return fmt.Errorf("the API lists %v revisions of task group %s, want %d", revisions, taskGroupID, want)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-task-group-revisions",
			fmt.Sprintf("%s/%s/_apis/distributedtask/taskgroups/%s/revisions?api-version=7.1-preview.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, taskGroupID), *revisions)
		return nil
	}
}
