//go:build (all || resource_board_rows || data_board_rows) && !(exclude_resource_board_rows && exclude_data_board_rows)

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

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
	boardRowsAccNode  = "betterado_board_rows.test"
	boardRowsAccBoard = "Epics"
)

// boardRowsAccClient builds an AggregatedClient from the AZDO env vars
// (ProtoV6ProviderFactories does not expose the provider's own client).
func boardRowsAccClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(
		context.Background(),
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
}

// boardRowsAccProjectConfig reads the shared fixture project and its default
// team. A team created by the test cannot be used: until a team has a backlog
// iteration and a team field the service refuses to read or write its boards
// (TF400497, TF400499), and no resource sets both.
func boardRowsAccProjectConfig() string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_team" "default" {
  project_id = data.betterado_project.project.id
  name       = "%[1]s Team"
}
`, SharedFixtureProjectName)
}

// boardRowsAccConfig manages the swimlanes of the Epics board of the shared
// fixture project's default team. The swimlanes are a singleton of the board,
// so the test is serial and boardRowsAccRestore puts them back.
func boardRowsAccConfig(rows string) string {
	return boardRowsAccProjectConfig() + fmt.Sprintf(`
resource "betterado_board_rows" "test" {
  project_id = data.betterado_project.project.id
  team_id    = data.betterado_team.default.id
  board      = %q
  rows = [
%s
  ]
}
`, boardRowsAccBoard, rows)
}

// boardRowsAccRestore records the swimlanes the board holds now, returns them, and
// puts them back when the test ends whatever happened to Terraform (the resource
// adopts the swimlanes on create and restores them on destroy; the destroy check
// asserts it with boardRowsAccCheckRestored). It fails the test when it cannot read
// them, before anything is changed.
func boardRowsAccRestore(t *testing.T, board string) []azwork.BoardRow {
	t.Helper()
	ctx := context.Background()
	clients, err := boardRowsAccClient()
	if err != nil {
		t.Fatalf("building the client: %v", err)
	}
	project, err := clients.CoreClient.GetProject(ctx, adocore.GetProjectArgs{ProjectId: converter.String(SharedFixtureProjectName)})
	if err != nil || project == nil || project.Id == nil {
		t.Fatalf("reading the %s project: %v", SharedFixtureProjectName, err)
	}
	projectID := project.Id.String()
	team, err := clients.CoreClient.GetTeam(ctx, adocore.GetTeamArgs{ProjectId: &projectID, TeamId: converter.String(SharedFixtureProjectName + " Team")})
	if err != nil || team == nil || team.Id == nil {
		t.Fatalf("reading the default team: %v", err)
	}
	teamID := team.Id.String()
	prior, err := clients.WorkClient.GetBoardRows(ctx, azwork.GetBoardRowsArgs{Project: &projectID, Team: &teamID, Board: &board})
	if err != nil || prior == nil || len(*prior) == 0 {
		t.Fatalf("reading the rows of board %s before the test: %v", board, err)
	}
	t.Cleanup(func() {
		if _, err := clients.WorkClient.UpdateBoardRows(ctx, azwork.UpdateBoardRowsArgs{
			Project: &projectID, Team: &teamID, Board: &board, BoardRows: prior,
		}); err != nil {
			t.Errorf("restoring the rows of board %s (they must be put back by hand): %v", board, err)
		}
	})
	return *prior
}

// boardRowsAccLiveOf reads the swimlanes of the board named by a state's attributes.
func boardRowsAccLiveOf(attrs map[string]string) ([]azwork.BoardRow, error) {
	clients, err := boardRowsAccClient()
	if err != nil {
		return nil, fmt.Errorf("building the client: %w", err)
	}
	got, err := clients.WorkClient.GetBoardRows(context.Background(), azwork.GetBoardRowsArgs{
		Project: converter.String(attrs["project_id"]),
		Team:    converter.String(attrs["team_id"]),
		Board:   converter.String(attrs["board"]),
	})
	if err != nil {
		return nil, err
	}
	if got == nil {
		return nil, fmt.Errorf("the service returned no rows")
	}
	return *got, nil
}

func boardRowsAccLive(s *terraform.State, node string) ([]azwork.BoardRow, error) {
	res, ok := s.RootModule().Resources[node]
	if !ok {
		return nil, fmt.Errorf("%s not found in state", node)
	}
	return boardRowsAccLiveOf(res.Primary.Attributes)
}

// boardRowsAccLiveRow asserts the service holds the swimlane at index with this
// name ("" for the default lane) and colour ("" to leave the colour unchecked),
// whatever Terraform's state says.
func boardRowsAccLiveRow(node string, index int, name, color string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		// The service can serve the previous swimlanes for a few seconds after a write.
		return testutils.EventuallyGone(func() error {
			rows, err := boardRowsAccLive(s, node)
			if err != nil {
				return err
			}
			if index >= len(rows) {
				return fmt.Errorf("the service holds %d rows, want one at index %d", len(rows), index)
			}
			r := rows[index]
			if got := derefBoardRowsAccString(r.Name); got != name {
				return fmt.Errorf("row %d is named %q, want %q", index, got, name)
			}
			if got := derefBoardRowsAccString(r.Color); color != "" && !strings.EqualFold(got, color) {
				return fmt.Errorf("row %d (%q) has colour %q, want %q", index, name, got, color)
			}
			return nil
		})
	}
}

func derefBoardRowsAccString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// boardRowsAccRememberID records the id of the swimlane at index into *dst.
func boardRowsAccRememberID(index int, dst *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[boardRowsAccNode]
		if !ok {
			return fmt.Errorf("%s not found in state", boardRowsAccNode)
		}
		*dst = res.Primary.Attributes[fmt.Sprintf("rows.%d.id", index)]
		return nil
	}
}

// boardRowsAccIDIs asserts the swimlane at index still has the remembered id.
func boardRowsAccIDIs(index int, want *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[boardRowsAccNode]
		if !ok {
			return fmt.Errorf("%s not found in state", boardRowsAccNode)
		}
		if got := res.Primary.Attributes[fmt.Sprintf("rows.%d.id", index)]; got == "" || got != *want {
			return fmt.Errorf("row %d has id %q, want the id %q the lane had before the change", index, got, *want)
		}
		return nil
	}
}

func boardRowsAccEvidence(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return nil
		}
		rows, err := boardRowsAccLive(s, node)
		if err != nil {
			return nil //nolint:nilerr // best-effort demo evidence never fails a test
		}
		url := fmt.Sprintf("%s/%s/%s/_apis/work/boards/%s/rows?api-version=7.1-preview.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"),
			res.Primary.Attributes["project_id"], res.Primary.Attributes["team_id"], res.Primary.Attributes["board"])
		_ = testutils.CaptureLiveEvidence("acceptance-resource-board-rows", url, rows)
		return nil
	}
}

// boardRowsAccImportID builds "<project_id>/<team_id>/<board>".
func boardRowsAccImportID(s *terraform.State) (string, error) {
	res, ok := s.RootModule().Resources[boardRowsAccNode]
	if !ok {
		return "", fmt.Errorf("%s not found in state", boardRowsAccNode)
	}
	a := res.Primary.Attributes
	return a["project_id"] + "/" + a["team_id"] + "/" + a["board"], nil
}

// boardRowsAccCheckRestored asserts that destroying the resource put the swimlanes
// the board held before the test back: the prior value read back through the API
// (rule 6 of AGENTS.md).
func boardRowsAccCheckRestored(prior []azwork.BoardRow) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, res := range s.RootModule().Resources {
			if res.Type != "betterado_board_rows" {
				continue
			}
			attrs := res.Primary.Attributes
			err := testutils.EventuallyGone(func() error {
				rows, err := boardRowsAccLiveOf(attrs)
				if err != nil {
					return fmt.Errorf("reading the board after the destroy: %w", err)
				}
				if len(rows) != len(prior) {
					return fmt.Errorf("the board holds %d swimlanes after the destroy, it held %d before", len(rows), len(prior))
				}
				for i, want := range prior {
					if derefBoardRowsAccString(rows[i].Name) != derefBoardRowsAccString(want.Name) ||
						!strings.EqualFold(derefBoardRowsAccString(rows[i].Color), derefBoardRowsAccString(want.Color)) {
						return fmt.Errorf("swimlane %d is %+v after the destroy, it was %+v before", i, rows[i], want)
					}
				}
				return nil
			})
			if err != nil {
				return err
			}
		}
		return nil
	}
}
