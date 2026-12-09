//go:build (all || resource_board_chart) && !exclude_resource_board_chart

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func hclBoardChartResource(body string) string {
	return hclBoardChartTeam() + fmt.Sprintf(`
resource "betterado_board_chart" "test" {
  project_id = data.betterado_project.project.id
  team_id    = data.betterado_team.test.id
  board      = %[1]q
  name       = %[2]q
%[3]s
}
`, boardChartAccResourceBoard, boardChartAccName, body)
}

// checkBoardChartLive asserts the settings the service holds against the wanted values.
func checkBoardChartLive(tfNode, wantStart string, wantHideIn, wantHideOut bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		chart, url, err := boardChartAccLive(s, tfNode)
		if err != nil {
			return err
		}
		_ = testutils.CaptureLiveEvidence("acceptance-resource-board-chart", url, chart)
		start, hideIn, hideOut, err := boardChartAccLiveSettings(chart)
		if err != nil {
			return err
		}
		if start != wantStart || hideIn != wantHideIn || hideOut != wantHideOut {
			return fmt.Errorf("live chart settings are (start %q, hideIncoming %t, hideOutgoing %t), want (%q, %t, %t)",
				start, hideIn, hideOut, wantStart, wantHideIn, wantHideOut)
		}
		return nil
	}
}

// TestAccBoardChartResource_basic sets every setting of the cumulative flow chart of the Epics
// board of the fixture project's default team to a value that is not the default, changes them,
// clears the start date, and imports the chart. Destroying the resource puts back the settings the
// chart held before the test, which the destroy check reads through the API.
func TestAccBoardChartResource_basic(t *testing.T) {
	tf := "betterado_board_chart.test"
	prior := boardChartAccRecord(t, boardChartAccResourceBoard)

	const (
		firstStart  = "2026-02-02T00:00:00Z"
		secondStart = "2026-03-02T00:00:00Z"
	)
	first := fmt.Sprintf("  start_date           = %q\n  hide_incoming_column = true\n", firstStart)
	second := fmt.Sprintf("  start_date           = %q\n  hide_outgoing_column = true\n", secondStart)
	third := "  hide_outgoing_column = true\n"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBoardChartRestored(prior),
		Steps: []resource.TestStep{
			{
				Config: hclBoardChartResource(first),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttrPair(tf, "team_id", "data.betterado_team.test", "id"),
					resource.TestCheckResourceAttr(tf, "board", boardChartAccResourceBoard),
					resource.TestCheckResourceAttr(tf, "name", boardChartAccName),
					resource.TestCheckResourceAttr(tf, "start_date", firstStart),
					resource.TestCheckResourceAttr(tf, "hide_incoming_column", "true"),
					resource.TestCheckResourceAttr(tf, "hide_outgoing_column", "false"),
					checkBoardChartLive(tf, firstStart, true, false),
				),
			},
			{
				Config:             hclBoardChartResource(first),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclBoardChartResource(second),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(tf, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "start_date", secondStart),
					resource.TestCheckResourceAttr(tf, "hide_incoming_column", "false"),
					resource.TestCheckResourceAttr(tf, "hide_outgoing_column", "true"),
					checkBoardChartLive(tf, secondStart, false, true),
				),
			},
			{
				// Removing the start date clears it.
				Config: hclBoardChartResource(third),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr(tf, "start_date"),
					resource.TestCheckResourceAttr(tf, "hide_outgoing_column", "true"),
					checkBoardChartLive(tf, "", false, true),
				),
			},
			{
				Config:             hclBoardChartResource(third),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}
