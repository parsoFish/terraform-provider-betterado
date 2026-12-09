//go:build (all || resource_board_rows) && !exclude_resource_board_rows

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const (
	boardRowsAccFirst = `
    {},
    { name = "Expedite", color = "#ff0000" },
    { name = "Blocked" },`
	// The second step renames "Blocked", recolours "Expedite" and moves it
	// above the default lane.
	boardRowsAccSecond = `
    { name = "Expedite", color = "#00aa00" },
    {},
    { name = "Waiting", color = "#0000ff" },`
	// The third step removes a lane: its id is gone, so destroy has to re-create
	// any recorded lane the board no longer holds.
	boardRowsAccThird = `
    { name = "Expedite", color = "#00aa00" },
    {},`
	boardRowsAccNoDefault = `
    { name = "Expedite" },`
)

// The swimlanes are one singleton of the default team's Epics board: the test is
// serial, and destroying the resource puts back the lanes the board held before (the
// destroy check reads them through the API; the test also restores them when it ends).
func TestAccBoardRows_basic(t *testing.T) {
	prior := boardRowsAccRestore(t, boardRowsAccBoard)
	var expediteID string
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             boardRowsAccCheckRestored(prior),
		Steps: []resource.TestStep{
			{
				Config: boardRowsAccConfig(boardRowsAccFirst),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(boardRowsAccNode, "id"),
					resource.TestCheckResourceAttr(boardRowsAccNode, "board", boardRowsAccBoard),
					resource.TestCheckResourceAttr(boardRowsAccNode, "rows.#", "3"),
					resource.TestCheckResourceAttr(boardRowsAccNode, "rows.0.id", "00000000-0000-0000-0000-000000000000"),
					resource.TestCheckNoResourceAttr(boardRowsAccNode, "rows.0.name"),
					resource.TestCheckResourceAttrSet(boardRowsAccNode, "rows.1.id"),
					resource.TestCheckResourceAttr(boardRowsAccNode, "rows.1.name", "Expedite"),
					resource.TestCheckResourceAttr(boardRowsAccNode, "rows.1.color", "#ff0000"),
					resource.TestCheckResourceAttr(boardRowsAccNode, "rows.2.name", "Blocked"),
					boardRowsAccLiveRow(boardRowsAccNode, 0, "", ""),
					boardRowsAccLiveRow(boardRowsAccNode, 1, "Expedite", "#ff0000"),
					boardRowsAccLiveRow(boardRowsAccNode, 2, "Blocked", ""),
					boardRowsAccRememberID(1, &expediteID),
					boardRowsAccEvidence(boardRowsAccNode),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             boardRowsAccConfig(boardRowsAccFirst),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update in place: rename, recolour and reorder. Expedite keeps its id
			// when it moves.
			{
				Config: boardRowsAccConfig(boardRowsAccSecond),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(boardRowsAccNode, "rows.#", "3"),
					resource.TestCheckResourceAttr(boardRowsAccNode, "rows.0.name", "Expedite"),
					resource.TestCheckResourceAttr(boardRowsAccNode, "rows.0.color", "#00aa00"),
					resource.TestCheckNoResourceAttr(boardRowsAccNode, "rows.1.name"),
					resource.TestCheckResourceAttr(boardRowsAccNode, "rows.2.name", "Waiting"),
					resource.TestCheckResourceAttr(boardRowsAccNode, "rows.2.color", "#0000ff"),
					boardRowsAccLiveRow(boardRowsAccNode, 0, "Expedite", "#00aa00"),
					boardRowsAccLiveRow(boardRowsAccNode, 1, "", ""),
					boardRowsAccLiveRow(boardRowsAccNode, 2, "Waiting", "#0000ff"),
					boardRowsAccIDIs(0, &expediteID),
				),
			},
			{
				Config:             boardRowsAccConfig(boardRowsAccSecond),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: boardRowsAccConfig(boardRowsAccThird),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(boardRowsAccNode, "rows.#", "2"),
					boardRowsAccLiveRow(boardRowsAccNode, 0, "Expedite", "#00aa00"),
					boardRowsAccLiveRow(boardRowsAccNode, 1, "", ""),
				),
			},
			// Import by project_id/team_id/board.
			{
				ResourceName:      boardRowsAccNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: boardRowsAccImportID,
			},
		},
	})
}

// A set without the default lane is refused at plan time, before any write.
func TestAccBoardRows_rejectsAMissingDefaultLane(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "betterado_board_rows" "test" {
  project_id = "00000000-0000-0000-0000-000000000001"
  team_id    = "00000000-0000-0000-0000-000000000002"
  board      = %q
  rows = [
%s
  ]
}
`, boardRowsAccBoard, boardRowsAccNoDefault),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)Invalid board rows.*default lane is missing`),
			},
		},
	})
}
