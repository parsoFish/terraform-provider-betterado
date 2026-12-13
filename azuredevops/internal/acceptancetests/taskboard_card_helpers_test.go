//go:build all || resource_taskboard_card_settings || resource_taskboard_card_rules

package acceptancetests

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-testing/terraform"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// taskboardCardTeamListTop is how many teams one list call asks for; the shared
// fixture project holds a handful.
const taskboardCardTeamListTop = 1000

// taskboardCardTeamHCL is the shared fixture project and a team of the test's own.
// The taskboard settings have no read and no delete, so the test puts them on a
// team that is destroyed with the test: nothing is left on a team other tests use.
func taskboardCardTeamHCL(teamName string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

resource "betterado_team" "test" {
  project_id = data.betterado_project.project.id
  name       = %[2]q
}
`, SharedFixtureProjectName, teamName)
}

// taskboardCardCheckTeamDestroyed asserts through the API that the team the test
// created is gone: the settings are written to it and have no read of their own.
// The project's team list is the authority, a GET by id keeps serving a deleted
// team's identity for minutes.
func taskboardCardCheckTeamDestroyed(s *terraform.State) error {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return fmt.Errorf("taskboardCardCheckTeamDestroyed: building the client: %w", err)
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_team" {
			continue
		}
		projectID, teamID := rs.Primary.Attributes["project_id"], rs.Primary.ID
		err := testutils.EventuallyGone(func() error {
			teams, listErr := clients.CoreClient.GetTeams(context.Background(), adocore.GetTeamsArgs{
				ProjectId: converter.String(projectID),
				Top:       converter.Int(taskboardCardTeamListTop),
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
