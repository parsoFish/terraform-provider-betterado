//go:build (all || resource_taskboard_columns || data_taskboard_columns) && !(exclude_resource_taskboard_columns && exclude_data_taskboard_columns)

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"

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
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
}

// taskboardColumnsAccTeamEnv names the team the resource acceptance test writes
// the columns of. The columns of a team cannot be returned to the process
// defaults (the API has no delete and refuses fewer than two columns), and a team
// the test creates cannot hold columns until it has a backlog iteration
// (betterado_team_settings) and a team field (betterado_team_field_values), so
// the test runs only against a team the operator names and accepts to have
// customized.
const taskboardColumnsAccTeamEnv = "AZDO_TEST_TASKBOARD_COLUMNS_TEAM_ID"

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

// taskboardColumnsAccCheckDestroyed asserts destroying the resource left the
// team's columns readable. The API has no delete: the columns of a team stay
// as last written, so there is nothing to wait to disappear.
func taskboardColumnsAccCheckDestroyed(s *terraform.State) error {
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
			if got == nil {
				return fmt.Errorf("the service returned no columns for team %s after the destroy", *args.Team)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}
