//go:build all || resource_board_chart || data_board_chart

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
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
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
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
	chart, err := clients.WorkClient.GetBoardChart(context.Background(), work.GetBoardChartArgs{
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

// boardChartAccPrior is the settings a chart held before a test changed them.
type boardChartAccPrior struct {
	projectID, teamID, board string
	start                    string
	hideIn, hideOut          bool
}

// boardChartAccRecord reads the chart the test is about to adopt and puts its settings back when
// the test ends, whatever happened to Terraform. The resource adopts the chart on create and
// restores it on destroy, and checkBoardChartRestored asserts it.
func boardChartAccRecord(t *testing.T, board string) boardChartAccPrior {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	clients, err := getBoardChartDirectClient()
	if err != nil {
		t.Fatalf("building ADO client: %v", err)
	}
	projectID := ResolveFixtureProjectID(t)
	teamID := boardAdoptionAccDefaultTeamID(t, projectID)
	chart, err := clients.WorkClient.GetBoardChart(context.Background(), work.GetBoardChartArgs{
		Project: converter.String(projectID), Team: converter.String(teamID),
		Board: converter.String(board), Name: converter.String(boardChartAccName),
	})
	if err != nil {
		t.Fatalf("reading the %s chart of board %s before the test: %v", boardChartAccName, board, err)
	}
	start, hideIn, hideOut, err := boardChartAccLiveSettings(chart)
	if err != nil {
		t.Fatalf("reading the settings of the %s chart of board %s before the test: %v", boardChartAccName, board, err)
	}
	prior := boardChartAccPrior{projectID: projectID, teamID: teamID, board: board, start: start, hideIn: hideIn, hideOut: hideOut}
	t.Cleanup(func() {
		var startValue interface{}
		if prior.start != "" {
			startValue = prior.start
		}
		settings := map[string]interface{}{"startDate": startValue, "hideIncomingColumn": prior.hideIn, "hideOutgoingColumn": prior.hideOut}
		if _, err := clients.WorkClient.UpdateBoardChart(context.Background(), work.UpdateBoardChartArgs{
			Chart:   &work.BoardChart{Settings: &settings},
			Project: converter.String(projectID), Team: converter.String(teamID),
			Board: converter.String(board), Name: converter.String(boardChartAccName),
		}); err != nil {
			t.Errorf("restoring the chart of board %s (it must be put back by hand): %v", board, err)
		}
	})
	return prior
}

// checkBoardChartRestored asserts that, once the resource is destroyed, the chart holds the
// settings it held before the test: the prior value read back through the API (rule 6 of AGENTS.md).
func checkBoardChartRestored(prior boardChartAccPrior) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := getBoardChartDirectClient()
		if err != nil {
			return fmt.Errorf("building ADO client: %w", err)
		}
		return testutils.EventuallyGone(func() error {
			chart, getErr := clients.WorkClient.GetBoardChart(context.Background(), work.GetBoardChartArgs{
				Project: converter.String(prior.projectID), Team: converter.String(prior.teamID),
				Board: converter.String(prior.board), Name: converter.String(boardChartAccName),
			})
			if getErr != nil {
				return fmt.Errorf("reading the chart after destroy: %w", getErr)
			}
			start, hideIn, hideOut, parseErr := boardChartAccLiveSettings(chart)
			if parseErr != nil {
				return parseErr
			}
			if start != prior.start || hideIn != prior.hideIn || hideOut != prior.hideOut {
				return fmt.Errorf("the chart holds (start %q, hideIncoming %t, hideOutgoing %t) after destroy, it held (%q, %t, %t) before",
					start, hideIn, hideOut, prior.start, prior.hideIn, prior.hideOut)
			}
			return nil
		})
	}
}
