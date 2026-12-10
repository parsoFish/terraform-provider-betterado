//go:build all || resource_team_iteration || data_team_iteration

package acceptancetests

import (
	"context"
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

// teamIterationAccFixture is the dated iterations the team iteration tests add to the fixture
// project's default team. A new team cannot take an iteration (the service answers TF400497
// until the team has a backlog iteration), and the default team has one. The iterations are new
// and removed from the team by the test. The first lies far in the future and the second in the
// past, so the service computes two time frames, and neither can become the team's current
// iteration: the default team's settings stay as they are.
func teamIterationAccFixture(futureName, pastName string, future, past [2]string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_team" "default" {
  project_id = data.betterado_project.project.id
  name       = "%[1]s Team"
}

resource "betterado_iteration" "future" {
  project_id  = data.betterado_project.project.id
  name        = %[2]q
  start_date  = %[4]q
  finish_date = %[5]q
}

resource "betterado_iteration" "past" {
  project_id  = data.betterado_project.project.id
  name        = %[3]q
  start_date  = %[6]q
  finish_date = %[7]q
}
`, SharedFixtureProjectName, futureName, pastName, future[0], future[1], past[0], past[1])
}

// teamIterationAccDates returns the dates of a sprint that lies in the future and of one that
// lies in the past, as RFC 3339 timestamps at midnight UTC.
func teamIterationAccDates() (future, past [2]string) {
	day := func(t time.Time) string { return t.UTC().Truncate(24 * time.Hour).Format(time.RFC3339) }
	now := time.Now()
	future = [2]string{day(now.AddDate(5, 0, 0)), day(now.AddDate(5, 0, 13))}
	past = [2]string{day(now.AddDate(-5, 0, 0)), day(now.AddDate(-5, 0, 13))}
	return future, past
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
	got, err := clients.WorkClient.GetTeamIteration(context.Background(), work.GetTeamIterationArgs{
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
			got, getErr := clients.WorkClient.GetTeamIteration(context.Background(), work.GetTeamIterationArgs{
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
