//go:build all || data_dashboards || data_dashboard_widgets

package acceptancetests

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-testing/terraform"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// dashboardsAccTeamTop is how many teams one list call asks for in the destroy
// check; the fixture project holds a handful.
const dashboardsAccTeamTop = 1000

func checkDashboardsAccDashboardGone(s *terraform.State) error {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return fmt.Errorf("building the client: %w", err)
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_dashboard" {
			continue
		}
		projectID, id := rs.Primary.Attributes["project_id"], rs.Primary.ID
		err := testutils.EventuallyGone(func() error {
			got, listErr := clients.DashboardClient.GetDashboardsByProject(context.Background(), azdodashboard.GetDashboardsByProjectArgs{
				Project: converter.String(projectID),
			})
			if listErr != nil {
				return fmt.Errorf("listing the dashboards of project %s: %w", projectID, listErr)
			}
			if got != nil {
				for _, d := range *got {
					if d.Id != nil && strings.EqualFold(d.Id.String(), id) {
						return fmt.Errorf("dashboard %s is still listed in project %s", id, projectID)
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

func checkDashboardsAccTeamGone(s *terraform.State) error {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return fmt.Errorf("building the client: %w", err)
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_team" {
			continue
		}
		projectID, teamID := rs.Primary.Attributes["project_id"], rs.Primary.ID
		err := testutils.EventuallyGone(func() error {
			teams, listErr := clients.CoreClient.GetTeams(context.Background(), adocore.GetTeamsArgs{
				ProjectId: converter.String(projectID),
				Top:       converter.Int(dashboardsAccTeamTop),
			})
			if listErr != nil {
				return fmt.Errorf("listing the teams of project %s: %w", projectID, listErr)
			}
			if teams != nil {
				for _, team := range *teams {
					if team.Id != nil && strings.EqualFold(team.Id.String(), teamID) {
						return fmt.Errorf("team %s is still listed in project %s", teamID, projectID)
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
