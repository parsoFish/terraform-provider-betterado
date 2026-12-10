//go:build (all || resource_team_member_capacity || data_team_member_capacity) && !(exclude_resource_team_member_capacity && exclude_data_team_member_capacity)

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const teamMemberCapacityAccNode = "betterado_team_member_capacity.test"

// teamMemberCapacityAccClient builds an AggregatedClient from the AZDO env vars
// (ProtoV6ProviderFactories does not expose the provider's own client).
func teamMemberCapacityAccClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(
		context.Background(),
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
}

// teamMemberCapacityAccBase looks up the shared fixture project's default team,
// one of that team's iterations and the team's member (the owner of the token
// is the only member of the default team). Capacity needs no dates, and the
// fixture iterations are undated.
func teamMemberCapacityAccBase(iteration string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_team" "default" {
  project_id = data.betterado_project.project.id
  name       = "${data.betterado_project.project.name} Team"
}

data "betterado_iteration" "sprint" {
  project_id     = data.betterado_project.project.id
  path           = %[2]q
  fetch_children = false
}

data "betterado_team_members" "default" {
  project_id = data.betterado_project.project.id
  team_id    = data.betterado_team.default.id
}
`, SharedFixtureProjectName, iteration)
}

func hclTeamMemberCapacityAcc(iteration, body string) string {
	return teamMemberCapacityAccBase(iteration) + fmt.Sprintf(`
resource "betterado_team_member_capacity" "test" {
  project_id     = data.betterado_project.project.id
  team_id        = data.betterado_team.default.id
  iteration_id   = data.betterado_iteration.sprint.id
  team_member_id = data.betterado_team_members.default.members[0].id
%s
}
`, body)
}

// teamMemberCapacityAccLive reads the capacity behind a resource or data source node.
func teamMemberCapacityAccLive(s *terraform.State, node string) (*azwork.TeamMemberCapacityIdentityRef, error) {
	res, ok := s.RootModule().Resources[node]
	if !ok {
		return nil, fmt.Errorf("%s not found in state", node)
	}
	clients, err := teamMemberCapacityAccClient()
	if err != nil {
		return nil, err
	}
	iteration, err := uuid.Parse(res.Primary.Attributes["iteration_id"])
	if err != nil {
		return nil, err
	}
	member, err := uuid.Parse(res.Primary.Attributes["team_member_id"])
	if err != nil {
		return nil, err
	}
	return clients.WorkClient.GetCapacityWithIdentityRef(context.Background(), azwork.GetCapacityWithIdentityRefArgs{
		Project:      converter.String(res.Primary.Attributes["project_id"]),
		Team:         converter.String(res.Primary.Attributes["team_id"]),
		IterationId:  &iteration,
		TeamMemberId: &member,
	})
}

// teamMemberCapacityAccLiveActivities asserts the live capacity holds exactly
// the activities given as "name=hours".
func teamMemberCapacityAccLiveActivities(node string, want ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got, err := teamMemberCapacityAccLive(s, node)
		if err != nil {
			return err
		}
		have := []string{}
		if got != nil && got.Activities != nil {
			for _, a := range *got.Activities {
				if a.Name == nil || *a.Name == "" || a.CapacityPerDay == nil {
					continue
				}
				have = append(have, *a.Name+"="+strconv.FormatFloat(float64(*a.CapacityPerDay), 'f', -1, 32))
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

// teamMemberCapacityAccLiveDaysOff asserts the live capacity holds exactly the
// days off given as "start/end" RFC 3339 pairs.
func teamMemberCapacityAccLiveDaysOff(node string, want ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got, err := teamMemberCapacityAccLive(s, node)
		if err != nil {
			return err
		}
		have := []string{}
		if got != nil && got.DaysOff != nil {
			for _, d := range *got.DaysOff {
				if d.Start == nil || d.End == nil {
					continue
				}
				have = append(have, d.Start.Time.UTC().Format(time.RFC3339)+"/"+d.End.Time.UTC().Format(time.RFC3339))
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

func teamMemberCapacityAccEvidence(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return nil
		}
		got, err := teamMemberCapacityAccLive(s, node)
		if err != nil || got == nil {
			return nil //nolint:nilerr // best-effort demo evidence never fails a test
		}
		url := fmt.Sprintf("%s/%s/%s/_apis/work/teamsettings/iterations/%s/capacities/%s?api-version=7.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"),
			res.Primary.Attributes["project_id"], res.Primary.Attributes["team_id"],
			res.Primary.Attributes["iteration_id"], res.Primary.Attributes["team_member_id"])
		_ = testutils.CaptureLiveEvidence("acceptance-resource-team-member-capacity", url, got)
		return nil
	}
}

// teamMemberCapacityAccCheckDestroyed asserts a destroyed capacity is reset: the
// API has no delete, so the service answers "no capacity set" or a capacity with
// no activities and no days off.
func teamMemberCapacityAccCheckDestroyed(s *terraform.State) error {
	clients, err := teamMemberCapacityAccClient()
	if err != nil {
		return fmt.Errorf("building the client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_team_member_capacity" {
			continue
		}
		iteration, err := uuid.Parse(res.Primary.Attributes["iteration_id"])
		if err != nil {
			return err
		}
		member, err := uuid.Parse(res.Primary.Attributes["team_member_id"])
		if err != nil {
			return err
		}
		args := azwork.GetCapacityWithIdentityRefArgs{
			Project:      converter.String(res.Primary.Attributes["project_id"]),
			Team:         converter.String(res.Primary.Attributes["team_id"]),
			IterationId:  &iteration,
			TeamMemberId: &member,
		}
		if err := testutils.EventuallyGone(func() error {
			got, err := clients.WorkClient.GetCapacityWithIdentityRef(context.Background(), args)
			if err != nil {
				if utils.ResponseWasNotFound(err) || utils.ResponseContainsStatusMessage(err, "VS403439") {
					return nil
				}
				return err
			}
			if got == nil || got.TeamMember == nil || got.TeamMember.Id == nil {
				return nil
			}
			// The service spells "no activities" as one nameless zero-hour activity.
			if got.Activities != nil {
				for _, a := range *got.Activities {
					if a.Name != nil && *a.Name != "" {
						return fmt.Errorf("capacity of member %s in iteration %s still holds the activity %q", member, iteration, *a.Name)
					}
				}
			}
			if got.DaysOff != nil && len(*got.DaysOff) > 0 {
				return fmt.Errorf("capacity of member %s in iteration %s still holds days off", member, iteration)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// teamMemberCapacityAccPrior is the capacity the iteration held for the member before the
// test changed it (nil capacity: none was set). Destroying the resource must put it back.
type teamMemberCapacityAccPrior struct {
	project, team string
	iteration     uuid.UUID
	member        uuid.UUID
	capacity      *azwork.TeamMemberCapacityIdentityRef
	recorded      bool
}

// teamMemberCapacityAccSummary lists a capacity as sorted "name=hours" activities and
// "start/end" days off; the service's nameless zero-hour activity is not an activity.
func teamMemberCapacityAccSummary(c *azwork.TeamMemberCapacityIdentityRef) ([]string, []string) {
	activities, daysOff := []string{}, []string{}
	if c != nil && c.Activities != nil {
		for _, a := range *c.Activities {
			if a.Name != nil && *a.Name != "" && a.CapacityPerDay != nil {
				activities = append(activities, *a.Name+"="+strconv.FormatFloat(float64(*a.CapacityPerDay), 'f', -1, 32))
			}
		}
	}
	if c != nil && c.DaysOff != nil {
		for _, d := range *c.DaysOff {
			if d.Start != nil && d.End != nil {
				daysOff = append(daysOff, d.Start.Time.UTC().Format(time.RFC3339)+"/"+d.End.Time.UTC().Format(time.RFC3339))
			}
		}
	}
	sort.Strings(activities)
	sort.Strings(daysOff)
	return activities, daysOff
}

// teamMemberCapacityAccReadPrior reads the member's capacity; "no capacity set" is nil.
func teamMemberCapacityAccReadPrior(clients *client.AggregatedClient, p *teamMemberCapacityAccPrior) (*azwork.TeamMemberCapacityIdentityRef, error) {
	got, err := clients.WorkClient.GetCapacityWithIdentityRef(context.Background(), azwork.GetCapacityWithIdentityRefArgs{
		Project: converter.String(p.project), Team: converter.String(p.team), IterationId: &p.iteration, TeamMemberId: &p.member,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) || utils.ResponseContainsStatusMessage(err, "VS403439") {
			return nil, nil
		}
		return nil, err
	}
	if got == nil || got.TeamMember == nil || got.TeamMember.Id == nil {
		return nil, nil
	}
	return got, nil
}

// teamMemberCapacityAccRecordPrior is a step check, run on a configuration that only looks
// the fixture up: it reads the capacity through the API before any resource exists, and
// puts it back when the test ends whatever Terraform did.
func teamMemberCapacityAccRecordPrior(t *testing.T, p *teamMemberCapacityAccPrior) resource.TestCheckFunc {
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
		iteration, err := attr("data.betterado_iteration.sprint", "id")
		if err != nil {
			return err
		}
		member, err := attr("data.betterado_team_members.default", "members.0.id")
		if err != nil {
			return err
		}
		if p.iteration, err = uuid.Parse(iteration); err != nil {
			return err
		}
		if p.member, err = uuid.Parse(member); err != nil {
			return err
		}
		clients, err := teamMemberCapacityAccClient()
		if err != nil {
			return err
		}
		if p.capacity, err = teamMemberCapacityAccReadPrior(clients, p); err != nil {
			return fmt.Errorf("reading the capacity before the test: %w", err)
		}
		p.recorded = true
		t.Cleanup(func() {
			patch := &azwork.CapacityPatch{}
			if p.capacity != nil {
				patch.Activities, patch.DaysOff = p.capacity.Activities, p.capacity.DaysOff
			}
			if patch.Activities == nil || len(*patch.Activities) == 0 {
				zero := float32(0)
				patch.Activities = &[]azwork.Activity{{CapacityPerDay: &zero}}
			}
			if patch.DaysOff == nil {
				patch.DaysOff = &[]azwork.DateRange{}
			}
			if _, err := clients.WorkClient.UpdateCapacityWithIdentityRef(context.Background(), azwork.UpdateCapacityWithIdentityRefArgs{
				Patch: patch, Project: converter.String(p.project), Team: converter.String(p.team), IterationId: &p.iteration, TeamMemberId: &p.member,
			}); err != nil {
				t.Errorf("restoring the capacity of member %s in iteration %s: %v", p.member, p.iteration, err)
			}
		})
		return nil
	}
}

// teamMemberCapacityAccCheckRestored is the destroy check: it reads the capacity through
// the API and asserts the destroyed resource put back what the member held before.
func teamMemberCapacityAccCheckRestored(p *teamMemberCapacityAccPrior) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		if !p.recorded {
			return fmt.Errorf("the capacity was not recorded before the test, so the restore cannot be checked")
		}
		clients, err := teamMemberCapacityAccClient()
		if err != nil {
			return fmt.Errorf("building the client: %w", err)
		}
		wantActivities, wantDaysOff := teamMemberCapacityAccSummary(p.capacity)
		return testutils.EventuallyGone(func() error {
			got, err := teamMemberCapacityAccReadPrior(clients, p)
			if err != nil {
				return err
			}
			haveActivities, haveDaysOff := teamMemberCapacityAccSummary(got)
			if strings.Join(haveActivities, ",") != strings.Join(wantActivities, ",") {
				return fmt.Errorf("after destroy the member holds activities [%s], it held [%s] before", strings.Join(haveActivities, ","), strings.Join(wantActivities, ","))
			}
			if strings.Join(haveDaysOff, ",") != strings.Join(wantDaysOff, ",") {
				return fmt.Errorf("after destroy the member holds days off [%s], it held [%s] before", strings.Join(haveDaysOff, ","), strings.Join(wantDaysOff, ","))
			}
			return nil
		})
	}
}
