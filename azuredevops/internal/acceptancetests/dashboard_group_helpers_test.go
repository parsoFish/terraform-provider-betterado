//go:build (all || resource_dashboard_group || data_dashboard_group) && !exclude_resource_dashboard_group && !exclude_data_dashboard_group

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/dashboardgroup"
)

// dashboardGroupAccClient builds an AggregatedClient from the AZDO env vars; the provider the test
// harness starts runs in another process.
func dashboardGroupAccClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(
		context.Background(),
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
}

// dashboardGroupAccRead reads the group of the team in the named resource from the service.
func dashboardGroupAccRead(s *terraform.State, node string) (*azdodashboard.DashboardGroup, string, error) {
	res, ok := s.RootModule().Resources[node]
	if !ok {
		return nil, "", fmt.Errorf("did not find %s in the Terraform state", node)
	}
	clients, err := dashboardGroupAccClient()
	if err != nil {
		return nil, "", fmt.Errorf("getting client: %w", err)
	}
	project, team := res.Primary.Attributes["project_id"], res.Primary.Attributes["team_id"]
	group, err := clients.DashboardGroupClient.GetDashboardGroup(context.Background(), dashboardgroup.GetDashboardGroupArgs{
		Project: converter.String(project),
		Team:    converter.String(team),
	})
	if err != nil {
		return nil, "", err
	}
	url := fmt.Sprintf("%s/%s/%s/_apis/dashboard/dashboards?api-version=%s",
		strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), project, team, dashboardgroup.APIVersion)
	return group, url, nil
}

// dashboardGroupTeamListTop bounds the team list read by the destroy check (the shared project holds a few
// hundred teams).
const dashboardGroupTeamListTop = 1000

// checkDashboardGroupDestroyed asserts the team that carries the group is gone. A group has no delete of its
// own: it goes with its team. A GET of the group (or of the team by id) keeps answering for a deleted team,
// so the project's team list is the authority, as it is for the team resource's own destroy check.
func checkDashboardGroupDestroyed(s *terraform.State) error {
	clients, err := dashboardGroupAccClient()
	if err != nil {
		return fmt.Errorf("getting client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_team" {
			continue
		}
		projectID, teamID := res.Primary.Attributes["project_id"], res.Primary.ID
		err := testutils.EventuallyGone(func() error {
			teams, err := clients.CoreClient.GetTeams(context.Background(), adocore.GetTeamsArgs{
				ProjectId: converter.String(projectID),
				Top:       converter.Int(dashboardGroupTeamListTop),
			})
			if err != nil {
				return fmt.Errorf("listing the teams of project %s: %w", projectID, err)
			}
			if teams != nil {
				for i := range *teams {
					if t := &(*teams)[i]; t.Id != nil && strings.EqualFold(t.Id.String(), teamID) {
						return fmt.Errorf("team %s should not exist: its dashboard group goes with it", teamID)
					}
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

// hclDashboardGroupTeam is a dedicated team with two dashboards. The dashboards keep the name they were
// created with in the configuration (`ignore_changes`), because the group sets it from outside them.
func hclDashboardGroupTeam(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_team" "test" {
  project_id = data.betterado_project.test.id
  name       = "%[1]s group"
}

resource "betterado_dashboard" "a" {
  project_id = data.betterado_project.test.id
  team_id    = betterado_team.test.id
  name       = "%[1]s-a"

  lifecycle {
    ignore_changes = [name]
  }
}

resource "betterado_dashboard" "b" {
  project_id = data.betterado_project.test.id
  team_id    = betterado_team.test.id
  name       = "%[1]s-b"

  lifecycle {
    ignore_changes = [name]
  }

  depends_on = [betterado_dashboard.a]
}
`, name, SharedFixtureProjectName)
}
