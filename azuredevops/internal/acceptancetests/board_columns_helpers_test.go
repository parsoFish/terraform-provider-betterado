//go:build (all || resource_board_columns || data_board_columns) && !(exclude_resource_board_columns && exclude_data_board_columns)

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	boardColumnsAccNode  = "betterado_board_columns.test"
	boardColumnsAccBoard = "Stories"
	// boardColumnsAccTeamsTop is how many teams one list call asks for.
	boardColumnsAccTeamsTop = 1000
)

// boardColumnsAccClient builds an AggregatedClient from the AZDO env vars
// (ProtoV6ProviderFactories does not expose the provider's own client).
func boardColumnsAccClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
}

// boardColumnsAccConfig creates a team of its own in the shared fixture project
// and manages the columns of its Stories board. The columns are a singleton per
// team board, so the test never touches the project's default team, and
// deleting the team removes them. Until a team has a backlog iteration the
// service refuses to read or write its board columns (TF400497), so the team
// gets an iteration of its own first (betterado_team_settings, work-boards-07).
func boardColumnsAccConfig(teamName, iterationName, columns string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

resource "betterado_team" "test" {
  project_id = data.betterado_project.project.id
  name       = %[2]q
}

resource "betterado_iteration" "test" {
  project_id = data.betterado_project.project.id
  name       = %[3]q
}

resource "betterado_team_settings" "test" {
  project_id           = data.betterado_project.project.id
  team_id              = betterado_team.test.id
  backlog_iteration_id = betterado_iteration.test.id
}

resource "betterado_board_columns" "test" {
  project_id = data.betterado_project.project.id
  team_id    = betterado_team.test.id
  board      = %[4]q
  columns = [
%[5]s
  ]
  depends_on = [betterado_team_settings.test]
}
`, SharedFixtureProjectName, teamName, iterationName, boardColumnsAccBoard, columns)
}

// boardColumnsAccLive reads the columns the service holds for the board behind a node.
func boardColumnsAccLive(s *terraform.State, node string) ([]azwork.BoardColumn, error) {
	res, ok := s.RootModule().Resources[node]
	if !ok {
		return nil, fmt.Errorf("%s not found in state", node)
	}
	clients, err := boardColumnsAccClient()
	if err != nil {
		return nil, fmt.Errorf("building the client: %w", err)
	}
	got, err := clients.WorkClient.GetBoardColumns(context.Background(), azwork.GetBoardColumnsArgs{
		Project: converter.String(res.Primary.Attributes["project_id"]),
		Team:    converter.String(res.Primary.Attributes["team_id"]),
		Board:   converter.String(res.Primary.Attributes["board"]),
	})
	if err != nil {
		return nil, err
	}
	if got == nil {
		return nil, fmt.Errorf("the service returned no columns")
	}
	return *got, nil
}

// boardColumnsAccLiveColumn asserts the service holds the column at index with
// these values, whatever Terraform's state says.
func boardColumnsAccLiveColumn(node string, index int, name, columnType string, itemLimit int, isSplit bool, description string, mappings map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		cols, err := boardColumnsAccLive(s, node)
		if err != nil {
			return err
		}
		if index >= len(cols) {
			return fmt.Errorf("the service holds %d columns, want one at index %d", len(cols), index)
		}
		c := cols[index]
		if c.Name == nil || *c.Name != name {
			return fmt.Errorf("column %d is named %v, want %q", index, c.Name, name)
		}
		if c.ColumnType == nil || string(*c.ColumnType) != columnType {
			return fmt.Errorf("column %q is of type %v, want %q", name, c.ColumnType, columnType)
		}
		if c.ItemLimit == nil || *c.ItemLimit != itemLimit {
			return fmt.Errorf("column %q has item limit %v, want %d", name, c.ItemLimit, itemLimit)
		}
		if gotSplit := c.IsSplit != nil && *c.IsSplit; gotSplit != isSplit {
			return fmt.Errorf("column %q split is %v, want %v", name, gotSplit, isSplit)
		}
		if gotDesc := derefAccString(c.Description); gotDesc != description {
			return fmt.Errorf("column %q has description %q, want %q", name, gotDesc, description)
		}
		for k, want := range mappings {
			if c.StateMappings == nil || (*c.StateMappings)[k] != want {
				return fmt.Errorf("column %q maps %q to %v, want %q", name, k, c.StateMappings, want)
			}
		}
		return nil
	}
}

func derefAccString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func boardColumnsAccEvidence(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return nil
		}
		cols, err := boardColumnsAccLive(s, node)
		if err != nil {
			return nil //nolint:nilerr // best-effort demo evidence never fails a test
		}
		url := fmt.Sprintf("%s/%s/%s/_apis/work/boards/%s/columns?api-version=7.1-preview.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"),
			res.Primary.Attributes["project_id"], res.Primary.Attributes["team_id"], res.Primary.Attributes["board"])
		_ = testutils.CaptureLiveEvidence("acceptance-resource-board-columns", url, cols)
		return nil
	}
}

// boardColumnsAccImportID builds "<project_id>/<team_id>/<board>".
func boardColumnsAccImportID(s *terraform.State) (string, error) {
	res, ok := s.RootModule().Resources[boardColumnsAccNode]
	if !ok {
		return "", fmt.Errorf("%s not found in state", boardColumnsAccNode)
	}
	a := res.Primary.Attributes
	return a["project_id"] + "/" + a["team_id"] + "/" + a["board"], nil
}

// boardColumnsAccCheckDestroyed asserts that, once the test is destroyed, the
// board's columns are gone with their team. The API has no delete for columns:
// destroying betterado_board_columns leaves them as they are, so what the
// destroy removes is the team, and the team is the authority (a GET by id can
// keep answering for a while after the team left the project's team list).
func boardColumnsAccCheckDestroyed(s *terraform.State) error {
	clients, err := boardColumnsAccClient()
	if err != nil {
		return fmt.Errorf("building the client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_board_columns" {
			continue
		}
		projectID, teamID := res.Primary.Attributes["project_id"], res.Primary.Attributes["team_id"]
		if err := testutils.EventuallyGone(func() error {
			teams, err := clients.CoreClient.GetTeams(context.Background(), adocore.GetTeamsArgs{
				ProjectId: converter.String(projectID),
				Top:       converter.Int(boardColumnsAccTeamsTop),
			})
			if err != nil {
				return fmt.Errorf("listing the teams of project %s: %w", projectID, err)
			}
			if teams != nil {
				for _, team := range *teams {
					if team.Id != nil && strings.EqualFold(team.Id.String(), teamID) {
						return fmt.Errorf("team %s still lists in project %s", teamID, projectID)
					}
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}
