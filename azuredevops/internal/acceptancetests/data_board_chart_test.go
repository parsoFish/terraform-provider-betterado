//go:build (all || data_board_chart) && !exclude_data_board_chart

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccBoardChartDataSource_basic reads back the chart of the Features board that the test
// sets with the resource, and reads the chart of the Stories board, which nothing changes.
func TestAccBoardChartDataSource_basic(t *testing.T) {
	testutils.LockSharedObjects(t)
	const start = "2026-02-02T00:00:00Z"
	prior := boardChartAccRecord(t, boardChartAccDataSourceBoard)
	dataTF := "data.betterado_board_chart.test"

	config := hclBoardChartTeam() + fmt.Sprintf(`
resource "betterado_board_chart" "test" {
  project_id           = data.betterado_project.project.id
  team_id              = data.betterado_team.test.id
  board                = %[1]q
  name                 = %[2]q
  start_date           = %[3]q
  hide_outgoing_column = true
}

data "betterado_board_chart" "test" {
  project_id = betterado_board_chart.test.project_id
  team_id    = betterado_board_chart.test.team_id
  board      = betterado_board_chart.test.board
  name       = betterado_board_chart.test.name
}

data "betterado_board_chart" "readonly" {
  project_id = data.betterado_project.project.id
  team_id    = data.betterado_team.test.id
  board      = %[4]q
  name       = %[2]q
}
`, boardChartAccDataSourceBoard, boardChartAccName, start, boardChartAccReadOnlyBoard)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBoardChartRestored(prior),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(dataTF, "id"),
					resource.TestCheckResourceAttr(dataTF, "start_date", start),
					resource.TestCheckResourceAttr(dataTF, "hide_incoming_column", "false"),
					resource.TestCheckResourceAttr(dataTF, "hide_outgoing_column", "true"),
					resource.TestCheckResourceAttrSet("data.betterado_board_chart.readonly", "hide_incoming_column"),
					resource.TestCheckResourceAttrSet("data.betterado_board_chart.readonly", "hide_outgoing_column"),
				),
			},
		},
	})
}
