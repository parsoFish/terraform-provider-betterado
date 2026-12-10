//go:build (all || resource_team_iteration_capacity || data_team_iteration_capacity) && !(exclude_resource_team_iteration_capacity && exclude_data_team_iteration_capacity)

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// teamIterationCapacityAccIterationGone is the service's code for an iteration
// that is not (or no longer) on the team.
const teamIterationCapacityAccIterationGone = "VS1530019"

const teamIterationCapacityAccNode = "betterado_team_iteration_capacity.test"

// teamIterationCapacityAccClient builds an AggregatedClient from the AZDO env vars
// (ProtoV6ProviderFactories does not expose the provider's own client).
func teamIterationCapacityAccClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(
		context.Background(),
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
}

// teamIterationCapacityAccDay returns a day of the two-week sprint the tests
// create, as an RFC 3339 timestamp at midnight UTC. The sprint lies five years
// ahead, so it can never become the default team's current iteration.
func teamIterationCapacityAccDay(offset int) string {
	start := time.Now().UTC().Truncate(24*time.Hour).AddDate(5, 0, 0)
	return start.AddDate(0, 0, offset).Format(time.RFC3339)
}

// teamIterationCapacityAccBase creates a sprint of its own and adds it to the
// default team of the shared fixture project, whose one member is the owner of
// the token. A team created by the test cannot be used instead: the service
// refuses an iteration for a team without a backlog iteration. A sprint of its
// own keeps the test off the iterations whose capacities other tests write.
func teamIterationCapacityAccBase(sprintName string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_team" "default" {
  project_id = data.betterado_project.project.id
  name       = "${data.betterado_project.project.name} Team"
}

data "betterado_team_members" "default" {
  project_id = data.betterado_project.project.id
  team_id    = data.betterado_team.default.id
}

resource "betterado_iteration" "sprint" {
  project_id  = data.betterado_project.project.id
  name        = %[2]q
  start_date  = %[3]q
  finish_date = %[4]q
}

resource "betterado_team_iteration" "sprint" {
  project_id   = data.betterado_project.project.id
  team_id      = data.betterado_team.default.id
  iteration_id = betterado_iteration.sprint.id
}
`, SharedFixtureProjectName, sprintName, teamIterationCapacityAccDay(0), teamIterationCapacityAccDay(13))
}

func hclTeamIterationCapacityAcc(sprintName, members string) string {
	return teamIterationCapacityAccBase(sprintName) + fmt.Sprintf(`
resource "betterado_team_iteration_capacity" "test" {
  project_id   = data.betterado_project.project.id
  team_id      = data.betterado_team.default.id
  iteration_id = betterado_team_iteration.sprint.iteration_id
  team_members = [
    {
      team_member_id = data.betterado_team_members.default.members[0].id
%s
    },
  ]
}
`, members)
}

// teamIterationCapacityAccLive reads the capacities behind a resource or data source node.
func teamIterationCapacityAccLive(s *terraform.State, node string) (*azwork.TeamCapacity, error) {
	res, ok := s.RootModule().Resources[node]
	if !ok {
		return nil, fmt.Errorf("%s not found in state", node)
	}
	clients, err := teamIterationCapacityAccClient()
	if err != nil {
		return nil, err
	}
	iteration, err := uuid.Parse(res.Primary.Attributes["iteration_id"])
	if err != nil {
		return nil, err
	}
	return clients.WorkClient.GetCapacitiesWithIdentityRefAndTotals(context.Background(), azwork.GetCapacitiesWithIdentityRefAndTotalsArgs{
		Project:     converter.String(res.Primary.Attributes["project_id"]),
		Team:        converter.String(res.Primary.Attributes["team_id"]),
		IterationId: &iteration,
	})
}

// teamIterationCapacityAccLiveActivities asserts the live capacities hold exactly
// the activities given as "name=hours", over every member.
func teamIterationCapacityAccLiveActivities(node string, want ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got, err := teamIterationCapacityAccLive(s, node)
		if err != nil {
			return err
		}
		have := []string{}
		if got != nil && got.TeamMembers != nil {
			for _, m := range *got.TeamMembers {
				if m.Activities == nil {
					continue
				}
				for _, a := range *m.Activities {
					if a.Name == nil || *a.Name == "" || a.CapacityPerDay == nil {
						continue
					}
					have = append(have, *a.Name+"="+strconv.FormatFloat(float64(*a.CapacityPerDay), 'f', -1, 32))
				}
			}
		}
		sort.Strings(have)
		sort.Strings(want)
		if strings.Join(have, ",") != strings.Join(want, ",") {
			return fmt.Errorf("live activities are [%s], want [%s]", strings.Join(have, ","), strings.Join(want, ","))
		}
		return nil
	}
}

// teamIterationCapacityAccLiveDaysOff asserts the live capacities hold exactly the
// days off given as "start/end" RFC 3339 pairs, over every member.
func teamIterationCapacityAccLiveDaysOff(node string, want ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got, err := teamIterationCapacityAccLive(s, node)
		if err != nil {
			return err
		}
		have := []string{}
		if got != nil && got.TeamMembers != nil {
			for _, m := range *got.TeamMembers {
				if m.DaysOff == nil {
					continue
				}
				for _, d := range *m.DaysOff {
					if d.Start == nil || d.End == nil {
						continue
					}
					have = append(have, d.Start.Time.UTC().Format(time.RFC3339)+"/"+d.End.Time.UTC().Format(time.RFC3339))
				}
			}
		}
		sort.Strings(have)
		sort.Strings(want)
		if strings.Join(have, ",") != strings.Join(want, ",") {
			return fmt.Errorf("live days off are [%s], want [%s]", strings.Join(have, ","), strings.Join(want, ","))
		}
		return nil
	}
}

// teamIterationCapacityAccLiveTotals asserts the totals the service reports.
func teamIterationCapacityAccLiveTotals(node string, perDay float64, daysOff int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got, err := teamIterationCapacityAccLive(s, node)
		if err != nil {
			return err
		}
		if got == nil || got.TotalCapacityPerDay == nil || got.TotalDaysOff == nil {
			return fmt.Errorf("the service returned no totals")
		}
		if *got.TotalCapacityPerDay != perDay || *got.TotalDaysOff != daysOff {
			return fmt.Errorf("live totals are %v per day and %d days off, want %v and %d", *got.TotalCapacityPerDay, *got.TotalDaysOff, perDay, daysOff)
		}
		return nil
	}
}

func teamIterationCapacityAccEvidence(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return nil
		}
		got, err := teamIterationCapacityAccLive(s, node)
		if err != nil || got == nil {
			return nil //nolint:nilerr // best-effort demo evidence never fails a test
		}
		url := fmt.Sprintf("%s/%s/%s/_apis/work/teamsettings/iterations/%s/capacities?api-version=7.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"),
			res.Primary.Attributes["project_id"], res.Primary.Attributes["team_id"],
			res.Primary.Attributes["iteration_id"])
		_ = testutils.CaptureLiveEvidence("acceptance-resource-team-iteration-capacity", url, got)
		return nil
	}
}

// teamIterationCapacityAccCheckDestroyed asserts a destroyed capacity is reset: the
// API has no delete, so no member holds a named activity or a day off after it
// (the team is deleted with the test as well, and then the lookup answers not found).
func teamIterationCapacityAccCheckDestroyed(s *terraform.State) error {
	clients, err := teamIterationCapacityAccClient()
	if err != nil {
		return fmt.Errorf("building the client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_team_iteration_capacity" {
			continue
		}
		iteration, err := uuid.Parse(res.Primary.Attributes["iteration_id"])
		if err != nil {
			return err
		}
		args := azwork.GetCapacitiesWithIdentityRefAndTotalsArgs{
			Project:     converter.String(res.Primary.Attributes["project_id"]),
			Team:        converter.String(res.Primary.Attributes["team_id"]),
			IterationId: &iteration,
		}
		if err := testutils.EventuallyGone(func() error {
			got, err := clients.WorkClient.GetCapacitiesWithIdentityRefAndTotals(context.Background(), args)
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return err
			}
			if got == nil || got.TeamMembers == nil {
				return nil
			}
			for _, m := range *got.TeamMembers {
				if m.Activities != nil {
					for _, a := range *m.Activities {
						if a.Name != nil && *a.Name != "" {
							return fmt.Errorf("iteration %s still holds the activity %q", iteration, *a.Name)
						}
					}
				}
				if m.DaysOff != nil && len(*m.DaysOff) > 0 {
					return fmt.Errorf("iteration %s still holds days off", iteration)
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// teamIterationCapacityAccPrior is the capacity the sprint held for its members before the
// resource adopted it, as sorted "member:name=hours" activities and "member:start/end" days
// off. Destroying the resource must put it back.
type teamIterationCapacityAccPrior struct {
	project, team, member string
	iteration             uuid.UUID
	activities, daysOff   []string
	recorded              bool
}

// teamIterationCapacityAccSummary lists the named activities and the days off of every member.
func teamIterationCapacityAccSummary(c *azwork.TeamCapacity) (activities, daysOff []string) {
	activities, daysOff = []string{}, []string{}
	if c != nil && c.TeamMembers != nil {
		for _, m := range *c.TeamMembers {
			if m.TeamMember == nil || m.TeamMember.Id == nil {
				continue
			}
			id := *m.TeamMember.Id
			if m.Activities != nil {
				for _, a := range *m.Activities {
					if a.Name != nil && *a.Name != "" && a.CapacityPerDay != nil {
						activities = append(activities, id+":"+*a.Name+"="+strconv.FormatFloat(float64(*a.CapacityPerDay), 'f', -1, 32))
					}
				}
			}
			if m.DaysOff != nil {
				for _, d := range *m.DaysOff {
					if d.Start != nil && d.End != nil {
						daysOff = append(daysOff, id+":"+d.Start.Time.UTC().Format(time.RFC3339)+"/"+d.End.Time.UTC().Format(time.RFC3339))
					}
				}
			}
		}
	}
	sort.Strings(activities)
	sort.Strings(daysOff)
	return activities, daysOff
}

// teamIterationCapacityAccSeedPrior is a step check, run on a configuration that holds the
// sprint but not yet the resource. It gives the sprint's one member a capacity through the
// API, as someone would in the web UI before Terraform took over, and records what the
// service then shows. The sprint is the test's own and goes with it.
func teamIterationCapacityAccSeedPrior(p *teamIterationCapacityAccPrior) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		attr := func(node, key string) (string, error) {
			rs, ok := s.RootModule().Resources[node]
			if !ok {
				return "", fmt.Errorf("%s not found in state", node)
			}
			return rs.Primary.Attributes[key], nil
		}
		var err error
		if p.project, err = attr("data.betterado_project.project", "id"); err != nil {
			return err
		}
		if p.team, err = attr("data.betterado_team.default", "id"); err != nil {
			return err
		}
		if p.member, err = attr("data.betterado_team_members.default", "members.0.id"); err != nil {
			return err
		}
		iteration, err := attr("betterado_team_iteration.sprint", "iteration_id")
		if err != nil {
			return err
		}
		if p.iteration, err = uuid.Parse(iteration); err != nil {
			return err
		}
		clients, err := teamIterationCapacityAccClient()
		if err != nil {
			return err
		}
		perDay := float32(3)
		start, end := teamIterationCapacityAccDay(3), teamIterationCapacityAccDay(4)
		startTime, _ := time.Parse(time.RFC3339, start)
		endTime, _ := time.Parse(time.RFC3339, end)
		seeded := []azwork.TeamMemberCapacityIdentityRef{{
			TeamMember: &webapi.IdentityRef{Id: &p.member},
			Activities: &[]azwork.Activity{{Name: converter.String("Development"), CapacityPerDay: &perDay}},
			DaysOff:    &[]azwork.DateRange{{Start: &azuredevops.Time{Time: startTime}, End: &azuredevops.Time{Time: endTime}}},
		}}
		if _, err := clients.WorkClient.ReplaceCapacitiesWithIdentityRef(context.Background(), azwork.ReplaceCapacitiesWithIdentityRefArgs{
			Capacities: &seeded, Project: &p.project, Team: &p.team, IterationId: &p.iteration,
		}); err != nil {
			return fmt.Errorf("giving the member a capacity before the test: %w", err)
		}
		return testutils.EventuallyGone(func() error {
			got, err := clients.WorkClient.GetCapacitiesWithIdentityRefAndTotals(context.Background(), azwork.GetCapacitiesWithIdentityRefAndTotalsArgs{
				Project: &p.project, Team: &p.team, IterationId: &p.iteration,
			})
			if err != nil {
				return err
			}
			activities, daysOff := teamIterationCapacityAccSummary(got)
			if len(activities) != 1 || len(daysOff) != 1 {
				return fmt.Errorf("the service does not show the seeded capacity yet: %v %v", activities, daysOff)
			}
			p.activities, p.daysOff, p.recorded = activities, daysOff, true
			return nil
		})
	}
}

// teamIterationCapacityAccCheckRestored reads the capacities through the API and asserts the
// destroyed resource put back what the members held before it adopted them.
// With sprintGoneOK it also accepts the answer that the iteration is no longer on the team:
// that is the check that runs after the whole test destroyed its own sprint, and the
// restore itself was read back in the step that removed the resource.
func teamIterationCapacityAccCheckRestored(p *teamIterationCapacityAccPrior, sprintGoneOK bool) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		if !p.recorded {
			return fmt.Errorf("the capacity was not recorded before the resource adopted it, so the restore cannot be checked")
		}
		clients, err := teamIterationCapacityAccClient()
		if err != nil {
			return fmt.Errorf("building the client: %w", err)
		}
		return testutils.EventuallyGone(func() error {
			got, err := clients.WorkClient.GetCapacitiesWithIdentityRefAndTotals(context.Background(), azwork.GetCapacitiesWithIdentityRefAndTotalsArgs{
				Project: &p.project, Team: &p.team, IterationId: &p.iteration,
			})
			if err != nil {
				if sprintGoneOK && strings.Contains(err.Error(), teamIterationCapacityAccIterationGone) {
					return nil
				}
				return err
			}
			activities, daysOff := teamIterationCapacityAccSummary(got)
			if strings.Join(activities, ",") != strings.Join(p.activities, ",") {
				return fmt.Errorf("after destroy the members hold activities [%s], they held [%s] before", strings.Join(activities, ","), strings.Join(p.activities, ","))
			}
			if strings.Join(daysOff, ",") != strings.Join(p.daysOff, ",") {
				return fmt.Errorf("after destroy the members hold days off [%s], they held [%s] before", strings.Join(daysOff, ","), strings.Join(p.daysOff, ","))
			}
			return nil
		})
	}
}
