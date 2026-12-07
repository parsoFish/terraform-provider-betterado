//go:build (all || data_board_chart) && !exclude_data_board_chart

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccBoardChartDataSource_basic reads back a chart the test sets with the resource, and
// reads the chart of the fixture project's default team, which nothing changes.
func TestAccBoardChartDataSource_basic(t *testing.T) {
	teamName := testutils.GenerateResourceName()
	const start = "2026-02-02T00:00:00Z"
	dataTF := "data.betterado_board_chart.test"

	config := hclBoardChartTeam(teamName) + fmt.Sprintf(`
resource "betterado_board_chart" "test" {
  project_id           = data.betterado_project.project.id
  team_id              = betterado_team.test.id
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

data "betterado_team" "default" {
  project_id = data.betterado_project.project.id
  name       = "%[4]s Team"
}

data "betterado_board_chart" "default" {
  project_id = data.betterado_project.project.id
  team_id    = data.betterado_team.default.id
  board      = %[1]q
  name       = %[2]q
}
`, boardChartAccBoard, boardChartAccName, start, SharedFixtureProjectName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBoardChartDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(dataTF, "id"),
					resource.TestCheckResourceAttr(dataTF, "start_date", start),
					resource.TestCheckResourceAttr(dataTF, "hide_incoming_column", "false"),
					resource.TestCheckResourceAttr(dataTF, "hide_outgoing_column", "true"),
					resource.TestCheckResourceAttrSet("data.betterado_board_chart.default", "hide_incoming_column"),
					resource.TestCheckResourceAttrSet("data.betterado_board_chart.default", "hide_outgoing_column"),
				),
			},
		},
	})
}
