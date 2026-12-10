//go:build (all || resource_taskboard_columns || data_taskboard_columns) && !(exclude_resource_taskboard_columns && exclude_data_taskboard_columns)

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
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const taskboardColumnsAccNode = "betterado_taskboard_columns.test"

// taskboardColumnsAccClient builds an AggregatedClient from the AZDO env vars
// (ProtoV6ProviderFactories does not expose the provider's own client).
func taskboardColumnsAccClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(
		context.Background(),
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
}

// taskboardColumnsAccRestore reads the taskboard columns of the fixture project's default team
// before the test, returns them with the team's id, and puts them back when the test ends whatever
// happened to Terraform. The resource adopts the columns on create and restores them on destroy
// (the destroy check asserts it with taskboardColumnsAccCheckRestored); a team the test creates
// cannot hold columns until it has a backlog iteration and a team field, so the default team is used.
func taskboardColumnsAccRestore(t *testing.T) (teamID string, prior []azwork.TaskboardColumn) {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	ctx := context.Background()
	clients, err := taskboardColumnsAccClient()
	if err != nil {
		t.Fatalf("building the client: %v", err)
	}
	projectID := ResolveFixtureProjectID(t)
	teamID = boardAdoptionAccDefaultTeamID(t, projectID)
	got, err := clients.WorkClient.GetColumns(ctx, azwork.GetColumnsArgs{Project: &projectID, Team: &teamID})
	if err != nil || got == nil || got.Columns == nil || len(*got.Columns) < 2 {
		t.Fatalf("reading the taskboard columns of the default team before the test: %v", err)
	}
	prior = *got.Columns
	t.Cleanup(func() {
		// The service refuses the id of a column it no longer has, and the
		// test's own writes replaced the columns: keep an id only while it is held.
		held := map[string]bool{}
		if now, err := clients.WorkClient.GetColumns(ctx, azwork.GetColumnsArgs{Project: &projectID, Team: &teamID}); err == nil && now != nil && now.Columns != nil {
			for _, c := range *now.Columns {
				if c.Id != nil {
					held[c.Id.String()] = true
				}
			}
		}
		body := make([]azwork.UpdateTaskboardColumn, 0, len(prior))
		for _, c := range prior {
			col := azwork.UpdateTaskboardColumn{Id: c.Id, Name: c.Name, Order: c.Order}
			if c.Id != nil && !held[c.Id.String()] {
				col.Id = nil
			}
			mappings := []azwork.TaskboardColumnMapping{}
			if c.Mappings != nil {
				for _, m := range *c.Mappings {
					mappings = append(mappings, azwork.TaskboardColumnMapping{WorkItemType: m.WorkItemType, State: m.State})
				}
			}
			col.Mappings = &mappings
			body = append(body, col)
		}
		if _, err := clients.WorkClient.UpdateColumns(ctx, azwork.UpdateColumnsArgs{Project: &projectID, Team: &teamID, UpdateColumns: &body}); err != nil {
			t.Errorf("restoring the taskboard columns of team %s (they must be put back by hand): %v", teamID, err)
		}
	})
	return teamID, prior
}

// taskboardColumnsAccDefaultTeam looks up the shared fixture project and its default team.
func taskboardColumnsAccDefaultTeam() string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_team" "default" {
  project_id = data.betterado_project.project.id
  name       = "${data.betterado_project.project.name} Team"
}
`, SharedFixtureProjectName)
}

// hclTaskboardColumnsAcc writes the columns of the team named by teamID.
func hclTaskboardColumnsAcc(teamID, columns string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

resource "betterado_taskboard_columns" "test" {
  project_id = data.betterado_project.project.id
  team_id    = %[2]q
  columns = [
%[3]s
  ]
}
`, SharedFixtureProjectName, teamID, columns)
}

// taskboardColumnsAccLive reads the columns behind a resource or data source node.
func taskboardColumnsAccLive(s *terraform.State, node string) (*azwork.TaskboardColumns, error) {
	res, ok := s.RootModule().Resources[node]
	if !ok {
		return nil, fmt.Errorf("%s not found in state", node)
	}
	clients, err := taskboardColumnsAccClient()
	if err != nil {
		return nil, fmt.Errorf("building the client: %w", err)
	}
	return clients.WorkClient.GetColumns(context.Background(), azwork.GetColumnsArgs{
		Project: converter.String(res.Primary.Attributes["project_id"]),
		Team:    converter.String(res.Primary.Attributes["team_id"]),
	})
}

// taskboardColumnsAccLiveNames asserts the service holds exactly these column
// names in board order, whatever Terraform's state says.
func taskboardColumnsAccLiveNames(node string, want ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got, err := taskboardColumnsAccLive(s, node)
		if err != nil {
			return err
		}
		have := []string{}
		if got != nil && got.Columns != nil {
			for _, c := range *got.Columns {
				if c.Name != nil {
					have = append(have, *c.Name)
				}
			}
		}
		if strings.Join(have, ",") != strings.Join(want, ",") {
			return fmt.Errorf("the service holds the taskboard columns %v, want %v", have, want)
		}
		return nil
	}
}

// taskboardColumnsAccLiveOrders asserts the service holds exactly these column
// orders, in board order, whatever Terraform's state says.
func taskboardColumnsAccLiveOrders(node string, want ...int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got, err := taskboardColumnsAccLive(s, node)
		if err != nil {
			return err
		}
		have := []int{}
		if got != nil && got.Columns != nil {
			for _, c := range *got.Columns {
				if c.Order == nil {
					return fmt.Errorf("the service returned a column without an order")
				}
				have = append(have, *c.Order)
			}
		}
		if fmt.Sprint(have) != fmt.Sprint(want) {
			return fmt.Errorf("the service holds the taskboard column orders %v, want %v", have, want)
		}
		return nil
	}
}

// taskboardColumnsAccLiveMapping asserts the service maps state of workItemType into the named column.
func taskboardColumnsAccLiveMapping(node, column, workItemType, state string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got, err := taskboardColumnsAccLive(s, node)
		if err != nil {
			return err
		}
		if got != nil && got.Columns != nil {
			for _, c := range *got.Columns {
				if c.Name == nil || *c.Name != column || c.Mappings == nil {
					continue
				}
				for _, m := range *c.Mappings {
					if m.WorkItemType != nil && *m.WorkItemType == workItemType && m.State != nil && *m.State == state {
						return nil
					}
				}
			}
		}
		return fmt.Errorf("the service does not map %s %q into the column %q", workItemType, state, column)
	}
}

func taskboardColumnsAccEvidence(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return nil
		}
		got, err := taskboardColumnsAccLive(s, node)
		if err != nil || got == nil {
			return nil //nolint:nilerr // best-effort demo evidence never fails a test
		}
		url := fmt.Sprintf("%s/%s/%s/_apis/work/taskboardcolumns?api-version=7.1-preview.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"),
			res.Primary.Attributes["project_id"], res.Primary.Attributes["team_id"])
		_ = testutils.CaptureLiveEvidence("acceptance-resource-taskboard-columns", url, got)
		return nil
	}
}

// taskboardColumnsAccCheckRestored asserts that destroying the resource put the columns the
// team held before the test back: the prior value read back through the API (rule 6 of AGENTS.md).
func taskboardColumnsAccCheckRestored(prior []azwork.TaskboardColumn) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := taskboardColumnsAccClient()
		if err != nil {
			return fmt.Errorf("building the client: %w", err)
		}
		for _, res := range s.RootModule().Resources {
			if res.Type != "betterado_taskboard_columns" {
				continue
			}
			args := azwork.GetColumnsArgs{
				Project: converter.String(res.Primary.Attributes["project_id"]),
				Team:    converter.String(res.Primary.Attributes["team_id"]),
			}
			if err := testutils.EventuallyGone(func() error {
				got, err := clients.WorkClient.GetColumns(context.Background(), args)
				if err != nil {
					return fmt.Errorf("reading the columns of team %s after the destroy: %w", *args.Team, err)
				}
				if got == nil || got.Columns == nil {
					return fmt.Errorf("the service returned no columns for team %s after the destroy", *args.Team)
				}
				cols := *got.Columns
				if len(cols) != len(prior) {
					return fmt.Errorf("the team holds %d taskboard columns after the destroy, it held %d before", len(cols), len(prior))
				}
				for i, want := range prior {
					have := cols[i]
					if converter.ToString(have.Name, "") != converter.ToString(want.Name, "") {
						return fmt.Errorf("column %d is %q after the destroy, it was %q before", i, converter.ToString(have.Name, ""), converter.ToString(want.Name, ""))
					}
					if !taskboardColumnsAccSameMappings(want.Mappings, have.Mappings) {
						return fmt.Errorf("column %q maps %v after the destroy, it mapped %v before", converter.ToString(have.Name, ""), have.Mappings, want.Mappings)
					}
				}
				return nil
			}); err != nil {
				return err
			}
		}
		return nil
	}
}

func taskboardColumnsAccSameMappings(want, got *[]azwork.ITaskboardColumnMapping) bool {
	count := map[string]int{}
	if want != nil {
		for _, m := range *want {
			count[converter.ToString(m.WorkItemType, "")+"\x00"+converter.ToString(m.State, "")]++
		}
	}
	if got != nil {
		for _, m := range *got {
			count[converter.ToString(m.WorkItemType, "")+"\x00"+converter.ToString(m.State, "")]--
		}
	}
	for _, n := range count {
		if n != 0 {
			return false
		}
	}
	return true
}
