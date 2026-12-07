//go:build all || resource_board_chart || data_board_chart

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	// The resource test sets the chart of the Epics board, the data source test the chart of the
	// Features board, so the two can run together; nothing writes the Stories board.
	boardChartAccResourceBoard   = "Epics"
	boardChartAccDataSourceBoard = "Features"
	boardChartAccReadOnlyBoard   = "Stories"
	boardChartAccName            = "cumulativeFlow"
)

// getBoardChartDirectClient builds an AggregatedClient from the AZDO env vars, for the
// read-backs and the destroy check (the provider factories do not expose their client).
func getBoardChartDirectClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
}

// hclBoardChartTeam is the fixture project's default team. A team created by a test has no
// backlog iteration, and the service refuses to change the charts of such a team ("the backlog
// iteration path that you specified is no longer valid"), so the charts are set on the default
// team. Each test uses a board of its own, and destroying the resource puts the chart back to the
// defaults it has now.
func hclBoardChartTeam() string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_team" "test" {
  project_id = data.betterado_project.project.id
  name       = "%[1]s Team"
}
`, SharedFixtureProjectName)
}

// boardChartAccLive reads the chart behind a resource address straight from the API.
func boardChartAccLive(s *terraform.State, tfNode string) (*work.BoardChart, string, error) {
	rs, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return nil, "", fmt.Errorf("resource %s not found in state", tfNode)
	}
	attrs := rs.Primary.Attributes
	clients, err := getBoardChartDirectClient()
	if err != nil {
		return nil, "", fmt.Errorf("building ADO client: %w", err)
	}
	chart, err := clients.WorkClient.GetBoardChart(clients.Ctx, work.GetBoardChartArgs{
		Project: converter.String(attrs["project_id"]),
		Team:    converter.String(attrs["team_id"]),
		Board:   converter.String(attrs["board"]),
		Name:    converter.String(attrs["name"]),
	})
	if err != nil {
		return nil, "", fmt.Errorf("reading the chart: %w", err)
	}
	orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
	url := fmt.Sprintf("%s/%s/%s/_apis/work/boards/%s/charts/%s?api-version=7.1-preview.1",
		orgURL, attrs["project_id"], attrs["team_id"], attrs["board"], attrs["name"])
	return chart, url, nil
}

// boardChartAccLiveSettings flattens the live settings map to strings: the start date as the
// service reports it ("" when null) and the two flags.
func boardChartAccLiveSettings(chart *work.BoardChart) (start string, hideIn, hideOut bool, err error) {
	if chart == nil || chart.Settings == nil {
		return "", false, false, fmt.Errorf("the live chart has no settings")
	}
	raw := *chart.Settings
	if v, ok := raw["startDate"].(string); ok {
		parsed, parseErr := time.Parse(time.RFC3339, v)
		if parseErr != nil {
			return "", false, false, fmt.Errorf("live startDate %q: %w", v, parseErr)
		}
		start = parsed.UTC().Format(time.RFC3339)
	}
	hideIn, _ = raw["hideIncomingColumn"].(bool)
	hideOut, _ = raw["hideOutgoingColumn"].(bool)
	return start, hideIn, hideOut, nil
}

// checkBoardChartDestroyed asserts no chart of the state keeps settings of ours: once the
// team is deleted the chart answers 404; until then it must hold the defaults.
func checkBoardChartDestroyed(s *terraform.State) error {
	clients, err := getBoardChartDirectClient()
	if err != nil {
		return fmt.Errorf("building ADO client: %w", err)
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_board_chart" {
			continue
		}
		attrs := rs.Primary.Attributes
		err := testutils.EventuallyGone(func() error {
			chart, getErr := clients.WorkClient.GetBoardChart(clients.Ctx, work.GetBoardChartArgs{
				Project: converter.String(attrs["project_id"]),
				Team:    converter.String(attrs["team_id"]),
				Board:   converter.String(attrs["board"]),
				Name:    converter.String(attrs["name"]),
			})
			if getErr != nil {
				if utils.ResponseWasNotFound(getErr) {
					return nil
				}
				return fmt.Errorf("reading chart %s: %w", rs.Primary.ID, getErr)
			}
			start, hideIn, hideOut, parseErr := boardChartAccLiveSettings(chart)
			if parseErr != nil {
				return parseErr
			}
			if start != "" || hideIn || hideOut {
				return fmt.Errorf("chart %s still holds settings (start %q, hideIncoming %t, hideOutgoing %t)", rs.Primary.ID, start, hideIn, hideOut)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}
