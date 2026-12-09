//go:build (all || resource_board_columns) && !exclude_resource_board_columns

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// A board needs every state of its work item types mapped: the Stories board of
// a team holds User Story (and Bug, for a team that keeps bugs with stories).
const (
	boardColumnsAccFirst = `
    { name = "New", column_type = "incoming", state_mappings = { "User Story" = "New" } },
    { name = "Active", column_type = "inProgress", item_limit = 3, is_split = true, description = "done means reviewed", state_mappings = { "User Story" = "Active" } },
    { name = "Resolved", column_type = "inProgress", item_limit = 4, state_mappings = { "User Story" = "Resolved" } },
    { name = "Closed", column_type = "outgoing", state_mappings = { "User Story" = "Closed" } },`
	boardColumnsAccSecond = `
    { name = "New", column_type = "incoming", state_mappings = { "User Story" = "New" } },
    { name = "Doing", column_type = "inProgress", item_limit = 2, is_split = false, description = "done means merged", state_mappings = { "User Story" = "Active" } },
    { name = "Resolved", column_type = "inProgress", item_limit = 6, state_mappings = { "User Story" = "Resolved" } },
    { name = "Closed", column_type = "outgoing", state_mappings = { "User Story" = "Closed" } },`
	boardColumnsAccBadLayout = `
    { name = "Closed", column_type = "outgoing", state_mappings = { "User Story" = "Closed" } },
    { name = "New", column_type = "incoming", state_mappings = { "User Story" = "New" } },`
)

// boardColumnsAccRememberID records the id of the column at index into *dst.
func boardColumnsAccRememberID(index int, dst *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[boardColumnsAccNode]
		if !ok {
			return fmt.Errorf("%s not found in state", boardColumnsAccNode)
		}
		*dst = res.Primary.Attributes[fmt.Sprintf("columns.%d.id", index)]
		return nil
	}
}

// boardColumnsAccIDUnchanged asserts the column at index still has the remembered id.
func boardColumnsAccIDUnchanged(index int, want *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[boardColumnsAccNode]
		if !ok {
			return fmt.Errorf("%s not found in state", boardColumnsAccNode)
		}
		if got := res.Primary.Attributes[fmt.Sprintf("columns.%d.id", index)]; got == "" || got != *want {
			return fmt.Errorf("column %d has id %q, want the id %q it had before the rename", index, got, *want)
		}
		return nil
	}
}

// The columns are one singleton of the default team's Stories board: the test is
// serial, and destroying the resource puts back the columns the board held before
// (the destroy check reads them through the API; the test also restores them when it ends).
func TestAccBoardColumns_basic(t *testing.T) {
	prior := boardColumnsAccRestore(t, boardColumnsAccBoard)
	var activeID string
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             boardColumnsAccCheckRestored(prior),
		Steps: []resource.TestStep{
			{
				Config: boardColumnsAccConfig(boardColumnsAccFirst),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(boardColumnsAccNode, "id"),
					resource.TestCheckResourceAttr(boardColumnsAccNode, "board", boardColumnsAccBoard),
					resource.TestCheckResourceAttr(boardColumnsAccNode, "columns.#", "4"),
					resource.TestCheckResourceAttrSet(boardColumnsAccNode, "columns.0.id"),
					resource.TestCheckResourceAttr(boardColumnsAccNode, "columns.0.name", "New"),
					resource.TestCheckResourceAttr(boardColumnsAccNode, "columns.0.column_type", "incoming"),
					resource.TestCheckResourceAttr(boardColumnsAccNode, "columns.1.name", "Active"),
					resource.TestCheckResourceAttr(boardColumnsAccNode, "columns.1.column_type", "inProgress"),
					resource.TestCheckResourceAttr(boardColumnsAccNode, "columns.1.item_limit", "3"),
					resource.TestCheckResourceAttr(boardColumnsAccNode, "columns.1.is_split", "true"),
					resource.TestCheckResourceAttr(boardColumnsAccNode, "columns.1.description", "done means reviewed"),
					resource.TestCheckResourceAttr(boardColumnsAccNode, "columns.1.state_mappings.User Story", "Active"),
					resource.TestCheckResourceAttr(boardColumnsAccNode, "columns.2.item_limit", "4"),
					resource.TestCheckResourceAttr(boardColumnsAccNode, "columns.3.column_type", "outgoing"),
					boardColumnsAccLiveColumn(boardColumnsAccNode, 1, "Active", "inProgress", 3, true, "done means reviewed", map[string]string{"User Story": "Active"}),
					boardColumnsAccLiveColumn(boardColumnsAccNode, 3, "Closed", "outgoing", 0, false, "", map[string]string{"User Story": "Closed"}),
					boardColumnsAccRememberID(1, &activeID),
					boardColumnsAccEvidence(boardColumnsAccNode),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             boardColumnsAccConfig(boardColumnsAccFirst),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update in place: rename a column, change its limit, split flag and
			// definition of done, and another column's limit. The renamed column
			// keeps its id.
			{
				Config: boardColumnsAccConfig(boardColumnsAccSecond),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(boardColumnsAccNode, "columns.#", "4"),
					resource.TestCheckResourceAttr(boardColumnsAccNode, "columns.1.name", "Doing"),
					resource.TestCheckResourceAttr(boardColumnsAccNode, "columns.1.item_limit", "2"),
					resource.TestCheckResourceAttr(boardColumnsAccNode, "columns.1.is_split", "false"),
					resource.TestCheckResourceAttr(boardColumnsAccNode, "columns.1.description", "done means merged"),
					resource.TestCheckResourceAttr(boardColumnsAccNode, "columns.2.item_limit", "6"),
					boardColumnsAccLiveColumn(boardColumnsAccNode, 1, "Doing", "inProgress", 2, false, "done means merged", map[string]string{"User Story": "Active"}),
					boardColumnsAccLiveColumn(boardColumnsAccNode, 2, "Resolved", "inProgress", 6, false, "", map[string]string{"User Story": "Resolved"}),
					boardColumnsAccIDUnchanged(1, &activeID),
				),
			},
			{
				Config:             boardColumnsAccConfig(boardColumnsAccSecond),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Import by project_id/team_id/board.
			{
				ResourceName:      boardColumnsAccNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: boardColumnsAccImportID,
			},
		},
	})
}

// A layout the service would reject is refused at plan time, before any write.
func TestAccBoardColumns_rejectsAMisorderedBoard(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "betterado_board_columns" "test" {
  project_id = "00000000-0000-0000-0000-000000000001"
  team_id    = "00000000-0000-0000-0000-000000000002"
  board      = %q
  columns = [
%s
  ]
}
`, boardColumnsAccBoard, boardColumnsAccBadLayout),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)Invalid board columns.*want "incoming"`),
			},
		},
	})
}
