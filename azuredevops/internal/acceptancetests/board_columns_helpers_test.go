//go:build (all || resource_board_columns || data_board_columns) && !(exclude_resource_board_columns && exclude_data_board_columns)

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
	boardColumnsAccNode  = "betterado_board_columns.test"
	boardColumnsAccBoard = "Stories"
)

// boardColumnsAccClient builds an AggregatedClient from the AZDO env vars
// (ProtoV6ProviderFactories does not expose the provider's own client).
func boardColumnsAccClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(
		context.Background(),
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
}

// boardColumnsAccConfig manages the columns of the Stories board of the shared
// fixture project's default team. A team created by the test cannot be used:
// until a team has a backlog iteration and a team field the service refuses to
// read or write its board columns (TF400497, TF400499), and no resource sets
// both. The columns are a singleton of the board and the API cannot delete
// them, so the test runs serially and boardColumnsAccRestore puts them back.
func boardColumnsAccConfig(columns string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_team" "default" {
  project_id = data.betterado_project.project.id
  name       = "%[1]s Team"
}

resource "betterado_board_columns" "test" {
  project_id = data.betterado_project.project.id
  team_id    = data.betterado_team.default.id
  board      = %[2]q
  columns = [
%[3]s
  ]
}
`, SharedFixtureProjectName, boardColumnsAccBoard, columns)
}

// boardColumnsAccRestore records the columns the board holds now, returns them,
// and puts them back when the test ends whatever happened to Terraform (the
// resource adopts the columns on create and restores them on destroy; the
// destroy check asserts it with boardColumnsAccCheckRestored). It fails the
// test when it cannot read them, before anything is changed.
func boardColumnsAccRestore(t *testing.T, board string) []azwork.BoardColumn {
	t.Helper()
	ctx := context.Background()
	clients, err := boardColumnsAccClient()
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
	prior, err := clients.WorkClient.GetBoardColumns(ctx, azwork.GetBoardColumnsArgs{Project: &projectID, Team: &teamID, Board: &board})
	if err != nil || prior == nil || len(*prior) == 0 {
		t.Fatalf("reading the columns of board %s before the test: %v", board, err)
	}
	t.Cleanup(func() {
		if _, err := clients.WorkClient.UpdateBoardColumns(ctx, azwork.UpdateBoardColumnsArgs{
			Project: &projectID, Team: &teamID, Board: &board, BoardColumns: prior,
		}); err != nil {
			t.Errorf("restoring the columns of board %s (they must be put back by hand): %v", board, err)
		}
	})
	return *prior
}

// boardColumnsAccLive reads the columns the service holds for the board behind a node.
func boardColumnsAccLive(s *terraform.State, node string) ([]azwork.BoardColumn, error) {
	res, ok := s.RootModule().Resources[node]
	if !ok {
		return nil, fmt.Errorf("%s not found in state", node)
	}
	return boardColumnsAccLiveOf(res.Primary.Attributes)
}

// boardColumnsAccLiveOf reads the columns of the board named by a state's attributes.
func boardColumnsAccLiveOf(attrs map[string]string) ([]azwork.BoardColumn, error) {
	clients, err := boardColumnsAccClient()
	if err != nil {
		return nil, fmt.Errorf("building the client: %w", err)
	}
	got, err := clients.WorkClient.GetBoardColumns(context.Background(), azwork.GetBoardColumnsArgs{
		Project: converter.String(attrs["project_id"]),
		Team:    converter.String(attrs["team_id"]),
		Board:   converter.String(attrs["board"]),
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
// these values, whatever Terraform's state says. The service is eventually
// consistent after a write, so a GET issued straight after the apply can still
// return the previous columns: the check is retried for a bounded time.
func boardColumnsAccLiveColumn(node string, index int, name, columnType string, itemLimit int, isSplit bool, description string, mappings map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		return testutils.EventuallyGone(func() error {
			return boardColumnsAccLiveColumnOnce(s, node, index, name, columnType, itemLimit, isSplit, description, mappings)
		})
	}
}

func boardColumnsAccLiveColumnOnce(s *terraform.State, node string, index int, name, columnType string, itemLimit int, isSplit bool, description string, mappings map[string]string) error {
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
		return fmt.Errorf("column %q has item limit %v, want %d", name, boardColumnsAccLimitOf(c.ItemLimit), itemLimit)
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

// boardColumnsAccLimitOf prints a column's item limit, nil as "unset".
func boardColumnsAccLimitOf(limit *int) string {
	if limit == nil {
		return "unset"
	}
	return fmt.Sprint(*limit)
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

// boardColumnsAccTypeOf is the text of a column type, empty when it is not set.
func boardColumnsAccTypeOf(t *azwork.BoardColumnType) string {
	if t == nil {
		return ""
	}
	return string(*t)
}

// boardColumnsAccCheckRestored asserts that destroying the resource put the columns
// the board held before the test back: the prior value read back through the API
// (rule 6 of AGENTS.md).
func boardColumnsAccCheckRestored(prior []azwork.BoardColumn) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, res := range s.RootModule().Resources {
			if res.Type != "betterado_board_columns" {
				continue
			}
			attrs := res.Primary.Attributes
			return testutils.EventuallyGone(func() error {
				cols, err := boardColumnsAccLiveOf(attrs)
				if err != nil {
					return fmt.Errorf("reading the board after the destroy: %w", err)
				}
				if len(cols) != len(prior) {
					return fmt.Errorf("the board holds %d columns after the destroy, it held %d before", len(cols), len(prior))
				}
				for i, want := range prior {
					have := cols[i]
					if derefAccString(have.Name) != derefAccString(want.Name) ||
						boardColumnsAccTypeOf(have.ColumnType) != boardColumnsAccTypeOf(want.ColumnType) ||
						boardColumnsAccLimitOf(have.ItemLimit) != boardColumnsAccLimitOf(want.ItemLimit) ||
						derefAccString(have.Description) != derefAccString(want.Description) ||
						(have.IsSplit != nil && *have.IsSplit) != (want.IsSplit != nil && *want.IsSplit) {
						return fmt.Errorf("column %d is %+v after the destroy, it was %+v before", i, have, want)
					}
					for k, v := range derefAccStringMap(want.StateMappings) {
						if derefAccStringMap(have.StateMappings)[k] != v {
							return fmt.Errorf("column %q maps %q to %q after the destroy, it mapped it to %q before", derefAccString(have.Name), k, derefAccStringMap(have.StateMappings)[k], v)
						}
					}
				}
				return nil
			})
		}
		return nil
	}
}

func derefAccStringMap(m *map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return *m
}
