//go:build all || resource_team_iteration_days_off || data_team_iteration_days_off

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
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
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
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
	got, err := clients.WorkClient.GetTeamDaysOff(context.Background(), work.GetTeamDaysOffArgs{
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

// teamIterationDaysOffAccPrior is the list of days off the iteration held before the test
// changed it, as sorted "start..end" strings. Destroying the resource must put it back.
type teamIterationDaysOffAccPrior struct {
	project, team, iteration string
	daysOff                  []string
	recorded                 bool
}

// teamIterationDaysOffAccRecordPrior is a step check, run on a configuration that only looks
// the fixture up: it reads the days off through the API before any resource exists, and puts
// them back when the test ends whatever Terraform did.
func teamIterationDaysOffAccRecordPrior(t *testing.T, p *teamIterationDaysOffAccPrior) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for node, dest := range map[string]*string{
			"data.betterado_project.project": &p.project, "data.betterado_team.test": &p.team, "data.betterado_iteration.test": &p.iteration,
		} {
			rs, ok := s.RootModule().Resources[node]
			if !ok {
				return fmt.Errorf("%s not found in state", node)
			}
			*dest = rs.Primary.ID
		}
		live, _, _, err := teamIterationDaysOffAccLive(p.project, p.team, p.iteration)
		if err != nil {
			return fmt.Errorf("reading the days off before the test: %w", err)
		}
		p.daysOff, p.recorded = live, true
		t.Cleanup(func() {
			clients, err := getTeamIterationDaysOffDirectClient()
			if err != nil {
				t.Errorf("restoring the days off: %v", err)
				return
			}
			iteration, err := uuid.Parse(p.iteration)
			if err != nil {
				t.Errorf("restoring the days off: %v", err)
				return
			}
			list := make([]work.DateRange, 0, len(p.daysOff))
			for _, r := range p.daysOff {
				parts := strings.SplitN(r, "..", 2)
				start, _ := time.Parse(time.RFC3339, parts[0])
				end, _ := time.Parse(time.RFC3339, parts[1])
				list = append(list, work.DateRange{Start: &azuredevops.Time{Time: start}, End: &azuredevops.Time{Time: end}})
			}
			if _, err := clients.WorkClient.UpdateTeamDaysOff(context.Background(), work.UpdateTeamDaysOffArgs{
				DaysOffPatch: &work.TeamSettingsDaysOffPatch{DaysOff: &list},
				Project:      converter.String(p.project), Team: converter.String(p.team), IterationId: &iteration,
			}); err != nil {
				t.Errorf("restoring the days off of iteration %s: %v", p.iteration, err)
			}
		})
		return nil
	}
}

// teamIterationDaysOffAccCheckRestored is the destroy check: it reads the days off through
// the API and asserts the destroyed resource put back the list the iteration held before.
func teamIterationDaysOffAccCheckRestored(p *teamIterationDaysOffAccPrior) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		if !p.recorded {
			return fmt.Errorf("the days off were not recorded before the test, so the restore cannot be checked")
		}
		return testutils.EventuallyGone(func() error {
			live, _, _, err := teamIterationDaysOffAccLive(p.project, p.team, p.iteration)
			if err != nil {
				return err
			}
			if strings.Join(live, ",") != strings.Join(p.daysOff, ",") {
				return fmt.Errorf("after destroy the iteration %s has days off [%s], it had [%s] before", p.iteration, strings.Join(live, ","), strings.Join(p.daysOff, ","))
			}
			return nil
		})
	}
}
