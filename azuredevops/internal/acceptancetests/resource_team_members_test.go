//go:build (all || resource_team_members) && !exclude_resource_team_members

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// teamMembersAccRecord is what a later step of the same test needs to know
// about the team and its managed members.
type teamMembersAccRecord struct {
	projectID string
	teamID    string
	managed   []string
	readers   string
}

// teamMembersAccRecordTeam stores the team and the managed members into rec.
func teamMembersAccRecordTeam(rec *teamMembersAccRecord) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[teamMembersAccNode]
		if !ok {
			return fmt.Errorf("%s not found in state", teamMembersAccNode)
		}
		readers, ok := s.RootModule().Resources["data.betterado_group.readers"]
		if !ok {
			return fmt.Errorf("the readers group is not in state")
		}
		members, err := teamMembersAccStateMembers(s, teamMembersAccNode)
		if err != nil {
			return err
		}
		rec.projectID = rs.Primary.Attributes["project_id"]
		rec.teamID = rs.Primary.Attributes["team_id"]
		rec.managed = members
		rec.readers = readers.Primary.Attributes["descriptor"]
		return nil
	}
}

// teamMembersAccRemoveReaders removes the Readers group from the team behind
// the service's back, as a person would in the web portal, and waits until the
// service no longer reports it. It only ever touches the team the test created.
func teamMembersAccRemoveReaders(t *testing.T, rec *teamMembersAccRecord) func() {
	return func() {
		clients, err := teamMembersAccClient()
		if err != nil {
			t.Fatalf("building client: %v", err)
		}
		ids, err := clients.IdentityClient.ReadIdentities(context.Background(), identity.ReadIdentitiesArgs{SubjectDescriptors: converter.String(rec.readers)})
		if err != nil || ids == nil || len(*ids) != 1 || (*ids)[0].Id == nil {
			t.Fatalf("resolving the readers group %q: %v", rec.readers, err)
		}
		if _, err := clients.IdentityClient.RemoveMember(context.Background(), identity.RemoveMemberArgs{
			ContainerId: converter.String(rec.teamID),
			MemberId:    converter.String((*ids)[0].Id.String()),
		}); err != nil {
			t.Fatalf("removing the readers group from the team: %v", err)
		}
		// Replicas answer a few seconds apart: wait until several reads in a row agree.
		absentReads := 0
		if err := testutils.EventuallyGone(func() error {
			live, err := teamMembersAccLiveIdentity(clients, rec.teamID)
			if err != nil {
				return err
			}
			for _, d := range live {
				if d == rec.readers {
					absentReads = 0
					return fmt.Errorf("the service still reports the readers group as a member")
				}
			}
			absentReads++
			if absentReads < teamMembersAccStableReads {
				return fmt.Errorf("the readers group is gone from %d of %d reads", absentReads, teamMembersAccStableReads)
			}
			return nil
		}); err != nil {
			t.Fatalf("waiting for the removal to show: %v", err)
		}
	}
}

// teamMembersAccCheckGroupAbsent asserts that the group behind a data source
// node is not a member of the team any more.
func teamMembersAccCheckGroupAbsent(groupNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[teamMembersAccNode]
		if !ok {
			return fmt.Errorf("%s not found in state", teamMembersAccNode)
		}
		group, ok := s.RootModule().Resources[groupNode]
		if !ok {
			return fmt.Errorf("%s not found in state", groupNode)
		}
		descriptor := group.Primary.Attributes["descriptor"]
		clients, err := teamMembersAccClient()
		if err != nil {
			return err
		}
		return testutils.EventuallyGone(func() error {
			live, err := teamMembersAccLiveIdentity(clients, rs.Primary.Attributes["team_id"])
			if err != nil {
				return err
			}
			for _, d := range live {
				if d == descriptor {
					return fmt.Errorf("%s is still a member of the team", groupNode)
				}
			}
			return nil
		})
	}
}

// teamMembersAccCheckAbsent asserts that none of the members the resource
// managed is a member of the team any more.
func teamMembersAccCheckAbsent(rec *teamMembersAccRecord) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := teamMembersAccClient()
		if err != nil {
			return err
		}
		return testutils.EventuallyGone(func() error {
			live, err := teamMembersAccLiveIdentity(clients, rec.teamID)
			if err != nil {
				return err
			}
			for _, d := range live {
				for _, m := range rec.managed {
					if d == m {
						return fmt.Errorf("member %s is still on the team after the resource was destroyed", d)
					}
				}
			}
			return nil
		})
	}
}

// teamMembersAccEvidence captures the members API response for the evidence log.
func teamMembersAccEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		clients, err := teamMembersAccClient()
		if err != nil {
			return nil
		}
		projectID, teamID := rs.Primary.Attributes["project_id"], rs.Primary.Attributes["team_id"]
		listed, err := clients.CoreClient.GetTeamMembersWithExtendedProperties(context.Background(), adocore.GetTeamMembersWithExtendedPropertiesArgs{
			ProjectId: &projectID, TeamId: &teamID,
		})
		if err != nil || listed == nil {
			return nil
		}
		url := fmt.Sprintf("%s/_apis/projects/%s/teams/%s/members?api-version=7.1-preview.2", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, teamID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-team-members", url, listed)
		return nil
	}
}

// TestAccTeamMembers_CreateAndUpdate manages members of a team in the
// betterado-standing-demo fixture project in the default ("add") mode, so that
// the captured evidence references the standing-demo project GUID in its URL.
func TestAccTeamMembers_CreateAndUpdate(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testutils.PreCheck(t, nil)
	projectID := ResolveFixtureProjectID(t)
	teamName := testutils.GenerateResourceName()
	rec := &teamMembersAccRecord{}

	one := hclTeamMembersAcc(projectID, teamName, "", "contributors")
	two := hclTeamMembersAcc(projectID, teamName, "", "contributors", "readers")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             teamMembersAccCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: one,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(teamMembersAccNode, "project_id"),
					resource.TestCheckResourceAttrSet(teamMembersAccNode, "team_id"),
					resource.TestCheckResourceAttr(teamMembersAccNode, "mode", "add"),
					resource.TestCheckResourceAttr(teamMembersAccNode, "members.#", "1"),
					teamMembersAccCheckLive(teamMembersAccNode, false),
					teamMembersAccEvidence(teamMembersAccNode),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             one,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update: add a second member.
			{
				Config: two,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(teamMembersAccNode, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(teamMembersAccNode, "members.#", "2"),
					teamMembersAccCheckLive(teamMembersAccNode, false),
					teamMembersAccRecordTeam(rec),
				),
			},
			{
				Config:             two,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// A managed member removed outside Terraform is detected and re-added.
			{
				PreConfig: teamMembersAccRemoveReaders(t, rec),
				Config:    two,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(teamMembersAccNode, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(teamMembersAccNode, "members.#", "2"),
					teamMembersAccCheckLive(teamMembersAccNode, false),
				),
			},
			// Import adopts every member the team has.
			{
				ResourceName:      teamMembersAccNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Shrink back to one member.
			{
				Config: one,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(teamMembersAccNode, "members.#", "1"),
					teamMembersAccCheckLive(teamMembersAccNode, false),
				),
			},
			// Removing the resource removes the members it managed, not the team.
			{
				Config: hclTeamMembersAcc(projectID, teamName, ""),
				Check:  teamMembersAccCheckAbsent(rec),
			},
		},
	})
}

// TestAccTeamMembers_CreateAndUpdate_Overwrite manages the members of a team in
// "overwrite" mode, where the service's list is the whole membership.
func TestAccTeamMembers_CreateAndUpdate_Overwrite(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testutils.PreCheck(t, nil)
	projectID := ResolveFixtureProjectID(t)
	teamName := testutils.GenerateResourceName()

	contributors := hclTeamMembersAcc(projectID, teamName, "overwrite", "contributors")
	both := hclTeamMembersAcc(projectID, teamName, "overwrite", "contributors", "readers")
	readers := hclTeamMembersAcc(projectID, teamName, "overwrite", "readers")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             teamMembersAccCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: contributors,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(teamMembersAccNode, "project_id"),
					resource.TestCheckResourceAttrSet(teamMembersAccNode, "team_id"),
					resource.TestCheckResourceAttr(teamMembersAccNode, "mode", "overwrite"),
					resource.TestCheckResourceAttr(teamMembersAccNode, "members.#", "1"),
					teamMembersAccCheckLive(teamMembersAccNode, true),
				),
			},
			{
				Config:             contributors,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: both,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(teamMembersAccNode, "members.#", "2"),
					teamMembersAccCheckLive(teamMembersAccNode, true),
				),
			},
			{
				Config:             both,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: readers,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(teamMembersAccNode, "members.#", "1"),
					teamMembersAccCheckLive(teamMembersAccNode, true),
					teamMembersAccCheckGroupAbsent("data.betterado_group.contributors"),
				),
			},
			// Import always adopts in "add" mode, so the mode is the one thing it cannot know.
			{
				ResourceName:            teamMembersAccNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"mode"},
			},
		},
	})
}
