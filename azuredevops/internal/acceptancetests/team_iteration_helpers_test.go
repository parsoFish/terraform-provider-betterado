//go:build all || resource_team_iteration || data_team_iteration

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// teamIterationAccFixture is the team and the dated iterations the team iteration tests share.
// The team and the iterations are new, so no other test shares them. The first iteration lies
// far in the future and the second spans today, so the service computes two time frames.
func teamIterationAccFixture(teamName, futureName, currentName string, future, current [2]string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

resource "betterado_team" "test" {
  project_id = data.betterado_project.project.id
  name       = %[2]q
}

resource "betterado_iteration" "future" {
  project_id  = data.betterado_project.project.id
  name        = %[3]q
  start_date  = %[5]q
  finish_date = %[6]q
}

resource "betterado_iteration" "current" {
  project_id  = data.betterado_project.project.id
  name        = %[4]q
  start_date  = %[7]q
  finish_date = %[8]q
}
`, SharedFixtureProjectName, teamName, futureName, currentName, future[0], future[1], current[0], current[1])
}

// teamIterationAccDates returns the dates of a sprint that lies in the future and of one that
// spans today, as RFC 3339 timestamps at midnight UTC.
func teamIterationAccDates() (future, current [2]string) {
	day := func(t time.Time) string { return t.UTC().Truncate(24 * time.Hour).Format(time.RFC3339) }
	now := time.Now()
	future = [2]string{day(now.AddDate(5, 0, 0)), day(now.AddDate(5, 0, 13))}
	current = [2]string{day(now.AddDate(0, 0, -3)), day(now.AddDate(0, 0, 10))}
	return future, current
}

// teamIterationAccLive reads the team iteration the resource address holds straight from the API.
func teamIterationAccLive(s *terraform.State, tfNode string) (*work.TeamSettingsIteration, string, error) {
	rs, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return nil, "", fmt.Errorf("resource %s not found in state", tfNode)
	}
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return nil, "", fmt.Errorf("building the client: %w", err)
	}
	projectID, teamID, iterationID := rs.Primary.Attributes["project_id"], rs.Primary.Attributes["team_id"], rs.Primary.Attributes["iteration_id"]
	id, err := uuid.Parse(iterationID)
	if err != nil {
		return nil, "", fmt.Errorf("iteration_id %q: %w", iterationID, err)
	}
	got, err := clients.WorkClient.GetTeamIteration(clients.Ctx, work.GetTeamIterationArgs{
		Project: converter.String(projectID),
		Team:    converter.String(teamID),
		Id:      &id,
	})
	if err != nil {
		return nil, "", fmt.Errorf("reading iteration %s of team %s: %w", iterationID, teamID, err)
	}
	url := fmt.Sprintf("%s/%s/%s/_apis/work/teamsettings/iterations/%s?api-version=7.1-preview.1",
		strings.TrimSuffix(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, teamID, iterationID)
	return got, url, nil
}

// teamIterationAccCheckDestroyed asserts that no team iteration of the test is left: a team
// iteration leaves with the team, and a lookup of it answers 404 once either is gone.
func teamIterationAccCheckDestroyed(s *terraform.State) error {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return fmt.Errorf("building the client: %w", err)
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_team_iteration" {
			continue
		}
		id, parseErr := uuid.Parse(rs.Primary.Attributes["iteration_id"])
		if parseErr != nil {
			return fmt.Errorf("iteration_id %q: %w", rs.Primary.Attributes["iteration_id"], parseErr)
		}
		err := testutils.EventuallyGone(func() error {
			got, getErr := clients.WorkClient.GetTeamIteration(clients.Ctx, work.GetTeamIterationArgs{
				Project: converter.String(rs.Primary.Attributes["project_id"]),
				Team:    converter.String(rs.Primary.Attributes["team_id"]),
				Id:      &id,
			})
			if getErr != nil {
				if utils.ResponseWasNotFound(getErr) {
					return nil
				}
				return fmt.Errorf("reading team iteration %s: %w", rs.Primary.ID, getErr)
			}
			if got == nil || got.Id == nil {
				return nil
			}
			return fmt.Errorf("team iteration %s still exists", rs.Primary.ID)
		})
		if err != nil {
			return err
		}
	}
	return nil
}
