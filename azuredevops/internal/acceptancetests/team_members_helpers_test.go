//go:build all || resource_team_members || data_team_members

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const teamMembersAccNode = "betterado_team_members.team_members"

// teamMembersAccStableReads is how many reads in a row must agree before a check trusts them.
const teamMembersAccStableReads = 5

// teamMembersAccClient builds an AggregatedClient from the AZDO env vars; the
// checks below use it because ProtoV6ProviderFactories does not expose the
// provider's own client.
func teamMembersAccClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(
		context.Background(),
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
}

// teamMembersAccLive returns the subject descriptors the service reports as
// members of the team.
func teamMembersAccLive(clients *client.AggregatedClient, projectID, teamID string) ([]string, error) {
	listed, err := clients.CoreClient.GetTeamMembersWithExtendedProperties(context.Background(), adocore.GetTeamMembersWithExtendedPropertiesArgs{
		ProjectId: converter.String(projectID),
		TeamId:    converter.String(teamID),
	})
	if err != nil {
		return nil, err
	}
	out := []string{}
	if listed != nil {
		for _, m := range *listed {
			if m.Identity != nil && m.Identity.Descriptor != nil {
				out = append(out, *m.Identity.Descriptor)
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

// teamMembersAccLiveIdentity returns the subject descriptors of the team's
// direct members as the identity service reports them, the view the resource
// itself reads. The team API (teamMembersAccLive) also lists the team's
// administrators and updates on its own schedule.
func teamMembersAccLiveIdentity(clients *client.AggregatedClient, teamID string) ([]string, error) {
	legacy, err := clients.IdentityClient.ReadMembers(context.Background(), identity.ReadMembersArgs{ContainerId: converter.String(teamID)})
	if err != nil {
		return nil, err
	}
	out := []string{}
	if legacy == nil || len(*legacy) == 0 {
		return out, nil
	}
	ids, err := clients.IdentityClient.ReadIdentities(context.Background(), identity.ReadIdentitiesArgs{Descriptors: converter.String(strings.Join(*legacy, ","))})
	if err != nil {
		return nil, err
	}
	if ids != nil {
		for _, i := range *ids {
			if i.SubjectDescriptor != nil {
				out = append(out, *i.SubjectDescriptor)
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

// teamMembersAccStateMembers returns the members recorded in the state of node.
func teamMembersAccStateMembers(s *terraform.State, node string) ([]string, error) {
	rs, ok := s.RootModule().Resources[node]
	if !ok {
		return nil, fmt.Errorf("%s not found in state", node)
	}
	var out []string
	for k, v := range rs.Primary.Attributes {
		if strings.HasPrefix(k, "members.") && k != "members.#" {
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out, nil
}

// teamMembersAccCheckLive asserts that the service reports the members held in
// state: all of them, and with exact no others.
func teamMembersAccCheckLive(node string, exact bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		want, err := teamMembersAccStateMembers(s, node)
		if err != nil {
			return err
		}
		rs := s.RootModule().Resources[node]
		clients, err := teamMembersAccClient()
		if err != nil {
			return err
		}
		return testutils.EventuallyGone(func() error {
			live, err := teamMembersAccLiveIdentity(clients, rs.Primary.Attributes["team_id"])
			if err != nil {
				return err
			}
			have := map[string]bool{}
			for _, d := range live {
				have[d] = true
			}
			for _, d := range want {
				if !have[d] {
					return fmt.Errorf("member %s is in state but the service does not report it (reports %v)", d, live)
				}
			}
			if exact && len(live) != len(want) {
				return fmt.Errorf("the service reports %v, state holds %v", live, want)
			}
			return nil
		})
	}
}

// teamMembersAccCheckDestroy asserts that the team of every destroyed
// betterado_team_members resource is gone. The project's team list is the
// authority: a deleted team leaves it at once, while a GET by id keeps
// answering with the team for minutes.
func teamMembersAccCheckDestroy(s *terraform.State) error {
	clients, err := teamMembersAccClient()
	if err != nil {
		return fmt.Errorf("building client: %v", err)
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_team_members" {
			continue
		}
		projectID, teamID := rs.Primary.Attributes["project_id"], rs.Primary.Attributes["team_id"]
		if err := testutils.EventuallyGone(func() error {
			teams, err := clients.CoreClient.GetTeams(context.Background(), adocore.GetTeamsArgs{
				ProjectId: converter.String(projectID),
				Top:       converter.Int(1000),
			})
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return err
			}
			if teams != nil {
				for _, team := range *teams {
					if team.Id != nil && strings.EqualFold(team.Id.String(), teamID) {
						return fmt.Errorf("team %s is still listed in project %s", teamID, projectID)
					}
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// hclTeamMembersAcc creates a team in the fixture project and manages the
// members listed (any of "contributors", "readers") with the given mode; no
// betterado_team_members resource is declared when members is empty.
func hclTeamMembersAcc(projectID, teamName, mode string, members ...string) string {
	hcl := fmt.Sprintf(`
resource "betterado_team" "team" {
  project_id = %q
  name       = %q
}

data "betterado_group" "contributors" {
  project_id = %q
  name       = "Contributors"
}

data "betterado_group" "readers" {
  project_id = %q
  name       = "Readers"
}
`, projectID, teamName, projectID, projectID)
	if len(members) == 0 {
		return hcl
	}
	descriptors := make([]string, len(members))
	for i, m := range members {
		descriptors[i] = fmt.Sprintf("data.betterado_group.%s.descriptor", m)
	}
	modeHCL := ""
	if mode != "" {
		modeHCL = fmt.Sprintf("mode       = %q", mode)
	}
	return hcl + fmt.Sprintf(`
resource "betterado_team_members" "team_members" {
  project_id = betterado_team.team.project_id
  team_id    = betterado_team.team.id
  %s
  members = [
    %s
  ]
}
`, modeHCL, strings.Join(descriptors, ",\n    "))
}
