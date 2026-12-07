//go:build (all || resource_taskboard_columns) && !exclude_resource_taskboard_columns

package acceptancetests

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const (
	taskboardColumnsAccFirst = `
    { name = "To Do", mappings = [{ work_item_type = "Task", state = "New" }] },
    { name = "Doing", mappings = [{ work_item_type = "Task", state = "Active" }] },
    { name = "Done", mappings = [{ work_item_type = "Task", state = "Closed" }] },`
	taskboardColumnsAccSecond = `
    { name = "To Do", mappings = [{ work_item_type = "Task", state = "New" }] },
    { name = "In Progress", mappings = [{ work_item_type = "Task", state = "Active" }] },
    { name = "Finished", mappings = [{ work_item_type = "Task", state = "Closed" }] },`
)

func TestAccTaskboardColumns_basic(t *testing.T) {
	teamName := testutils.GenerateResourceName()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             taskboardColumnsAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTaskboardColumnsAcc(teamName, taskboardColumnsAccFirst),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(taskboardColumnsAccNode, "id"),
					resource.TestCheckResourceAttr(taskboardColumnsAccNode, "columns.#", "3"),
					resource.TestCheckResourceAttr(taskboardColumnsAccNode, "columns.0.name", "To Do"),
					resource.TestCheckResourceAttrSet(taskboardColumnsAccNode, "columns.0.id"),
					resource.TestCheckResourceAttrSet(taskboardColumnsAccNode, "columns.0.order"),
					resource.TestCheckResourceAttr(taskboardColumnsAccNode, "columns.1.name", "Doing"),
					resource.TestCheckResourceAttr(taskboardColumnsAccNode, "columns.2.name", "Done"),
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
				Config:             hclTaskboardColumnsAcc(teamName, taskboardColumnsAccFirst),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update in place: rename two columns.
			{
				Config: hclTaskboardColumnsAcc(teamName, taskboardColumnsAccSecond),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(taskboardColumnsAccNode, "columns.#", "3"),
					resource.TestCheckResourceAttr(taskboardColumnsAccNode, "columns.1.name", "In Progress"),
					resource.TestCheckResourceAttr(taskboardColumnsAccNode, "columns.2.name", "Finished"),
					taskboardColumnsAccLiveNames(taskboardColumnsAccNode, "To Do", "In Progress", "Finished"),
					taskboardColumnsAccLiveMapping(taskboardColumnsAccNode, "Finished", "Task", "Closed"),
				),
			},
			{
				Config:             hclTaskboardColumnsAcc(teamName, taskboardColumnsAccSecond),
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
