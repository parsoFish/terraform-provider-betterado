//go:build (all || resource_taskboard_columns) && !exclude_resource_taskboard_columns

package acceptancetests

import (
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// Orders are set explicitly to values the service would not pick itself (it
// numbers an omitted order from 0), and the update step renumbers them.
// The team's task backlog holds Task and Bug, and the service refuses a set
// that leaves a state of either unmapped. The test is serial: the columns are a
// singleton of the team.
const (
	taskboardColumnsAccFirst = `
    { name = "To Do", order = 1, mappings = [{ work_item_type = "Task", state = "New" }, { work_item_type = "Bug", state = "New" }] },
    { name = "Doing", order = 2, mappings = [{ work_item_type = "Task", state = "Active" }, { work_item_type = "Bug", state = "Active" }, { work_item_type = "Bug", state = "Resolved" }] },
    { name = "Done", order = 3, mappings = [{ work_item_type = "Task", state = "Closed" }, { work_item_type = "Bug", state = "Closed" }] },`
	taskboardColumnsAccSecond = `
    { name = "To Do", order = 5, mappings = [{ work_item_type = "Task", state = "New" }, { work_item_type = "Bug", state = "New" }] },
    { name = "In Progress", order = 6, mappings = [{ work_item_type = "Task", state = "Active" }, { work_item_type = "Bug", state = "Active" }, { work_item_type = "Bug", state = "Resolved" }] },
    { name = "Finished", order = 7, mappings = [{ work_item_type = "Task", state = "Closed" }, { work_item_type = "Bug", state = "Closed" }] },`
)

func TestAccTaskboardColumns_basic(t *testing.T) {
	teamID := os.Getenv(taskboardColumnsAccTeamEnv)
	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testutils.PreCheck(t, nil)
			if teamID == "" {
				t.Skip(taskboardColumnsAccTeamEnv + " not set: the columns of a team cannot be reset, so the test writes only to a team the operator names")
			}
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             taskboardColumnsAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTaskboardColumnsAcc(teamID, taskboardColumnsAccFirst),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(taskboardColumnsAccNode, "id"),
					resource.TestCheckResourceAttr(taskboardColumnsAccNode, "columns.#", "3"),
					resource.TestCheckResourceAttr(taskboardColumnsAccNode, "columns.0.name", "To Do"),
					resource.TestCheckResourceAttrSet(taskboardColumnsAccNode, "columns.0.id"),
					resource.TestCheckResourceAttr(taskboardColumnsAccNode, "columns.0.order", "1"),
					resource.TestCheckResourceAttr(taskboardColumnsAccNode, "columns.1.name", "Doing"),
					resource.TestCheckResourceAttr(taskboardColumnsAccNode, "columns.1.order", "2"),
					resource.TestCheckResourceAttr(taskboardColumnsAccNode, "columns.2.name", "Done"),
					resource.TestCheckResourceAttr(taskboardColumnsAccNode, "columns.2.order", "3"),
					taskboardColumnsAccLiveOrders(taskboardColumnsAccNode, 1, 2, 3),
					resource.TestCheckTypeSetElemNestedAttrs(taskboardColumnsAccNode, "columns.1.mappings.*", map[string]string{
						"work_item_type": "Task", "state": "Active",
					}),
					resource.TestCheckResourceAttr(taskboardColumnsAccNode, "is_customized", "true"),
					resource.TestCheckResourceAttr(taskboardColumnsAccNode, "is_valid", "true"),
					taskboardColumnsAccLiveNames(taskboardColumnsAccNode, "To Do", "Doing", "Done"),
					taskboardColumnsAccLiveMapping(taskboardColumnsAccNode, "Doing", "Task", "Active"),
					taskboardColumnsAccEvidence(taskboardColumnsAccNode),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclTaskboardColumnsAcc(teamID, taskboardColumnsAccFirst),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update in place: rename two columns and renumber all three.
			{
				Config: hclTaskboardColumnsAcc(teamID, taskboardColumnsAccSecond),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(taskboardColumnsAccNode, "columns.#", "3"),
					resource.TestCheckResourceAttr(taskboardColumnsAccNode, "columns.0.order", "5"),
					resource.TestCheckResourceAttr(taskboardColumnsAccNode, "columns.1.name", "In Progress"),
					resource.TestCheckResourceAttr(taskboardColumnsAccNode, "columns.1.order", "6"),
					resource.TestCheckResourceAttr(taskboardColumnsAccNode, "columns.2.name", "Finished"),
					resource.TestCheckResourceAttr(taskboardColumnsAccNode, "columns.2.order", "7"),
					taskboardColumnsAccLiveOrders(taskboardColumnsAccNode, 5, 6, 7),
					taskboardColumnsAccLiveNames(taskboardColumnsAccNode, "To Do", "In Progress", "Finished"),
					taskboardColumnsAccLiveMapping(taskboardColumnsAccNode, "Finished", "Task", "Closed"),
				),
			},
			{
				Config:             hclTaskboardColumnsAcc(teamID, taskboardColumnsAccSecond),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Import by project_id/team_id.
			{
				ResourceName:      taskboardColumnsAccNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}
