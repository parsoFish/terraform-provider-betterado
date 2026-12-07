//go:build all || resource_team_iteration_days_off || data_team_iteration_days_off

package acceptancetests

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// getTeamIterationDaysOffDirectClient builds an AggregatedClient from the AZDO env vars.
func getTeamIterationDaysOffDirectClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
}

// hclTeamIterationDaysOffFixture names the iteration of the fixture project's default team that
// the days off tests use. Nothing else writes the days off of this iteration, and destroying the
// resource clears them again.
func hclTeamIterationDaysOffFixture(iterationPath string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_team" "test" {
  project_id = data.betterado_project.project.id
  name       = "%[1]s Team"
}

data "betterado_iteration" "test" {
  project_id     = data.betterado_project.project.id
  path           = %[2]q
  fetch_children = false
}
`, SharedFixtureProjectName, iterationPath)
}

// teamIterationDaysOffAccLive reads the days off behind a resource address straight from the API,
// as sorted "start..end" strings in UTC.
func teamIterationDaysOffAccLive(projectID, teamID, iterationID string) ([]string, *work.TeamSettingsDaysOff, string, error) {
	clients, err := getTeamIterationDaysOffDirectClient()
	if err != nil {
		return nil, nil, "", fmt.Errorf("building ADO client: %w", err)
	}
	iteration, err := uuid.Parse(iterationID)
	if err != nil {
		return nil, nil, "", fmt.Errorf("iteration id %q: %w", iterationID, err)
	}
	got, err := clients.WorkClient.GetTeamDaysOff(clients.Ctx, work.GetTeamDaysOffArgs{
		Project: converter.String(projectID), Team: converter.String(teamID), IterationId: &iteration,
	})
	if err != nil {
		return nil, nil, "", fmt.Errorf("reading the days off: %w", err)
	}
	if got == nil || got.DaysOff == nil {
		return nil, nil, "", fmt.Errorf("the live days off have no list")
	}
	out := make([]string, 0, len(*got.DaysOff))
	for _, r := range *got.DaysOff {
		if r.Start == nil || r.End == nil {
			return nil, nil, "", fmt.Errorf("a live range has no start or end")
		}
		out = append(out, r.Start.Time.UTC().Format(time.RFC3339)+".."+r.End.Time.UTC().Format(time.RFC3339))
	}
	sort.Strings(out)
	url := fmt.Sprintf("%s/%s/%s/_apis/work/teamsettings/iterations/%s/teamdaysoff?api-version=7.1",
		strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, teamID, iterationID)
	return out, got, url, nil
}

// checkTeamIterationDaysOffDestroyed asserts the days off of every iteration of the state are empty again.
func checkTeamIterationDaysOffDestroyed(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_team_iteration_days_off" {
			continue
		}
		attrs := rs.Primary.Attributes
		err := testutils.EventuallyGone(func() error {
			live, _, _, err := teamIterationDaysOffAccLive(attrs["project_id"], attrs["team_id"], attrs["iteration_id"])
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return err
			}
			if len(live) != 0 {
				return fmt.Errorf("days off %s of %s still set after destroy: %v", rs.Primary.ID, attrs["iteration_id"], live)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}
