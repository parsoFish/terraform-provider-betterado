//go:build (all || data_board_charts) && !exclude_data_board_charts

package acceptancetests

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccBoardChartsDataSource_basic lists the charts of the Stories board of the fixture project's
// default team, once by board name and once by the id the boards data source returned, and compares
// the list with the service.
func TestAccBoardChartsDataSource_basic(t *testing.T) {
	byName := "data.betterado_board_charts.by_name"
	byID := "data.betterado_board_charts.by_id"
	config := boardListsAccFixture() + `
data "betterado_boards" "test" {
  project_id = data.betterado_project.project.id
  team_id    = data.betterado_team.default.id
}

data "betterado_board_charts" "by_name" {
  project_id = data.betterado_project.project.id
  team_id    = data.betterado_team.default.id
  board      = "Stories"
}

data "betterado_board_charts" "by_id" {
  project_id = data.betterado_project.project.id
  team_id    = data.betterado_team.default.id
  board      = data.betterado_boards.test.boards[0].id
}
`
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr(byName, "id", regexp.MustCompile(`^[0-9a-f-]{36}/[0-9a-f-]{36}/Stories$`)),
					resource.TestCheckResourceAttr(byName, "charts.0.name", "cumulativeFlow"),
					resource.TestCheckResourceAttrPair(byID, "charts.#", byName, "charts.#"),
					resource.TestCheckResourceAttrPair(byID, "charts.0.name", byName, "charts.0.name"),
					boardChartsAccCheckMatchesService(byName),
					boardChartsAccCheckMatchesService(byID),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccBoardChartsDataSource_unknownBoard asks for the charts of a board the team does not have
// and expects the service's refusal as an error.
func TestAccBoardChartsDataSource_unknownBoard(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: boardListsAccFixture() + `
data "betterado_board_charts" "missing" {
  project_id = data.betterado_project.project.id
  team_id    = data.betterado_team.default.id
  board      = "NoSuchBoard"
}
`,
				ExpectError: regexp.MustCompile(`(?s)Listing the charts of the board`),
			},
		},
	})
}

// boardChartsAccCheckMatchesService compares the charts of the data source with the service's answer.
func boardChartsAccCheckMatchesService(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		attrs, err := boardListsAccAttrs(s, tfNode)
		if err != nil {
			return err
		}
		clients, err := boardListsAccClient()
		if err != nil {
			return err
		}
		live, err := clients.WorkClient.GetBoardCharts(context.Background(), adowork.GetBoardChartsArgs{
			Project: converter.String(attrs["project_id"]),
			Team:    converter.String(attrs["team_id"]),
			Board:   converter.String(attrs["board"]),
		})
		if err != nil {
			return fmt.Errorf("reading the charts: %w", err)
		}
		if live == nil || len(*live) == 0 {
			return fmt.Errorf("the service returned no charts")
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-board-charts",
			boardListsAccURL(attrs["project_id"]+"/"+attrs["team_id"]+"/_apis/work/boards/"+attrs["board"]+"/charts?api-version=7.1-preview.1"), live)
		if got := attrs["charts.#"]; got != strconv.Itoa(len(*live)) {
			return fmt.Errorf("state lists %s charts, the service returns %d", got, len(*live))
		}
		for i, chart := range *live {
			if chart.Name == nil || attrs[fmt.Sprintf("charts.%d.name", i)] != *chart.Name {
				return fmt.Errorf("charts.%d.name is %q, the service returns %v", i, attrs[fmt.Sprintf("charts.%d.name", i)], chart.Name)
			}
		}
		return nil
	}
}
