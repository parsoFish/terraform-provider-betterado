//go:build (all || resource_group_membership) && !exclude_resource_group_membership

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccGroupMembership_overwrite drives the overwrite mode: an empty member
// set, then one member, then back to empty. The shared fixture project holds
// the groups; the test creates and destroys everything it uses.
func TestAccGroupMembership_overwrite(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	memberGroupName := testutils.GenerateResourceName()
	tfNode := "betterado_group_membership.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGroupMembershipDestroyedFramework,
		Steps: []resource.TestStep{
			{
				Config: hclGroupMembershipOverwrite(groupName, memberGroupName, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "mode", "overwrite"),
					resource.TestCheckResourceAttr(tfNode, "members.#", "0"),
				),
			},
			{
				Config: hclGroupMembershipOverwrite(groupName, memberGroupName, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "members.#", "1"),
					resource.TestCheckTypeSetElemAttrPair(tfNode, "members.*", "betterado_group.member", "descriptor"),
				),
			},
			{
				Config:             hclGroupMembershipOverwrite(groupName, memberGroupName, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclGroupMembershipOverwrite(groupName, memberGroupName, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "members.#", "0"),
				),
			},
		},
	})
}

// hclGroupMembershipOverwrite builds the overwrite-mode config in the shared
// fixture project; withMember puts the second group into the membership.
func hclGroupMembershipOverwrite(groupName, memberGroupName string, withMember bool) string {
	members := "[]"
	if withMember {
		members = "[betterado_group.member.descriptor]"
	}
	return fmt.Sprintf(`
data "betterado_project" "shared" {
  name = %[3]q
}

resource "betterado_group" "test" {
  scope        = data.betterado_project.shared.id
  display_name = %[1]q
}

resource "betterado_group" "member" {
  scope        = data.betterado_project.shared.id
  display_name = %[2]q
}

resource "betterado_group_membership" "test" {
  group   = betterado_group.test.descriptor
  mode    = "overwrite"
  members = %[4]s
}
`, groupName, memberGroupName, SharedFixtureProjectName, members)
}

// ── Framework provider tests ──────────────────────────────────────────────────

// membershipGetDirectClient builds an AggregatedClient directly from AZDO env vars.
// Used by CheckDestroy and evidence helpers when using ProtoV6ProviderFactories.
func membershipGetDirectClient() (*client.AggregatedClient, error) {
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(pat), orgURL)
}

// TestAccGroupMembership_Framework exercises betterado_group_membership via the muxed
// (terraform-plugin-framework) provider path.
//
// AC1: overwrite mode — create with a member, idempotency re-plan shows no changes.
// AC3: update from overwrite → add mode — exercises the update path; idempotency re-plan is clean.
// Import: the add-mode resource is imported by the group descriptor and matches the applied state.
func TestAccGroupMembership_Framework(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	memberGroupName := testutils.GenerateResourceName()
	tfNode := "betterado_group_membership.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGroupMembershipDestroyedFramework,
		Steps: []resource.TestStep{
			// Step 1: Create with mode=overwrite and one member; assert read-back.
			{
				Config: hclGroupMembershipFrameworkOverwrite(groupName, memberGroupName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "mode", "overwrite"),
					resource.TestCheckResourceAttr(tfNode, "members.#", "1"),
					resource.TestCheckTypeSetElemAttrPair(tfNode, "members.*", "betterado_group.member", "descriptor"),
					checkGroupMembershipContainsMember(tfNode, "betterado_group.member"),
					captureMembershipEvidence(tfNode, groupName),
				),
			},
			// Step 2: Idempotency — re-plan must show no changes (AC1).
			{
				Config:             hclGroupMembershipFrameworkOverwrite(groupName, memberGroupName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Step 3: Update mode from overwrite→add (AC3); idempotency must remain clean.
			{
				Config: hclGroupMembershipFrameworkAdd(groupName, memberGroupName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "mode", "add"),
					resource.TestCheckResourceAttr(tfNode, "members.#", "1"),
				),
			},
			// Step 4: Idempotency after mode update (AC3).
			{
				Config:             hclGroupMembershipFrameworkAdd(groupName, memberGroupName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Step 5: Import by the group descriptor reproduces the applied state.
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// checkGroupMembershipDestroyedFramework verifies that the memberships are gone after
// destroy: the container group no longer exists (404) or holds no members. Uses a direct
// ADO client: the provider the test harness starts runs in another process.
func checkGroupMembershipDestroyedFramework(s *terraform.State) error {
	clients, err := membershipGetDirectClient()
	if err != nil {
		return fmt.Errorf("checkGroupMembershipDestroyedFramework: failed to build ADO client: %v", err)
	}

	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_group_membership" {
			continue
		}
		groupDescriptor := res.Primary.Attributes["group"]
		err := testutils.EventuallyGone(func() error {
			memberships, err := clients.GraphClient.ListMemberships(context.Background(), graph.ListMembershipsArgs{
				SubjectDescriptor: converter.String(groupDescriptor),
				Direction:         &graph.GraphTraversalDirectionValues.Down,
				Depth:             converter.Int(1),
			})
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil // the group was destroyed with its memberships
				}
				return fmt.Errorf("listing memberships of %s: %v", groupDescriptor, err)
			}
			if memberships != nil && len(*memberships) > 0 {
				return fmt.Errorf("group_membership %s: expected 0 memberships after destroy, got %d", groupDescriptor, len(*memberships))
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// checkGroupMembershipContainsMember asserts through the API that the member group
// (resource address memberNode) is a member of the group the membership manages.
func checkGroupMembershipContainsMember(tfNode, memberNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		member, ok := s.RootModule().Resources[memberNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", memberNode)
		}
		clients, err := membershipGetDirectClient()
		if err != nil {
			return fmt.Errorf("building ADO client: %v", err)
		}
		memberships, err := clients.GraphClient.ListMemberships(context.Background(), graph.ListMembershipsArgs{
			SubjectDescriptor: converter.String(res.Primary.Attributes["group"]),
			Direction:         &graph.GraphTraversalDirectionValues.Down,
			Depth:             converter.Int(1),
		})
		if err != nil {
			return fmt.Errorf("listing memberships: %v", err)
		}
		want := member.Primary.Attributes["descriptor"]
		if memberships != nil {
			for _, m := range *memberships {
				if m.MemberDescriptor != nil && *m.MemberDescriptor == want {
					return nil
				}
			}
		}
		return fmt.Errorf("member %s not found in the group's memberships in Azure DevOps", want)
	}
}

// captureMembershipEvidence performs a live ADO API list of the group memberships and
// persists the response as forge demo live-evidence. Best-effort: failures are ignored
// so they never cause a test assertion failure.
func captureMembershipEvidence(tfNode, groupName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		groupDescriptor := res.Primary.Attributes["group"]
		clients, err := membershipGetDirectClient()
		if err != nil {
			return nil //nolint:nilerr // best-effort evidence capture
		}
		memberships, err := clients.GraphClient.ListMemberships(context.Background(), graph.ListMembershipsArgs{
			SubjectDescriptor: converter.String(groupDescriptor),
			Direction:         &graph.GraphTraversalDirectionValues.Down,
			Depth:             converter.Int(1),
		})
		if err != nil || memberships == nil {
			return nil //nolint:nilerr // best-effort evidence capture
		}
		orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
		url := fmt.Sprintf("%s/_apis/graph/memberships/%s?direction=down&api-version=7.1", orgURL, groupDescriptor)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-group_membership", url, memberships)
		return nil
	}
}

// hclGroupMembershipFrameworkOverwrite creates two groups and sets up a group_membership
// in overwrite mode with one member. Uses the shared persistent project (no project create).
func hclGroupMembershipFrameworkOverwrite(groupName, memberGroupName string) string {
	return fmt.Sprintf(`
data "betterado_project" "shared" {
  name = %[3]q
}

resource "betterado_group" "test" {
  scope        = data.betterado_project.shared.id
  display_name = %[1]q
}

resource "betterado_group" "member" {
  scope        = data.betterado_project.shared.id
  display_name = %[2]q
}

resource "betterado_group_membership" "test" {
  group   = betterado_group.test.descriptor
  mode    = "overwrite"
  members = [betterado_group.member.descriptor]
}
`, groupName, memberGroupName, SharedFixtureProjectName)
}

// hclGroupMembershipFrameworkAdd is the same configuration but with mode=add,
// exercising the mode-change update path (AC3).
func hclGroupMembershipFrameworkAdd(groupName, memberGroupName string) string {
	return fmt.Sprintf(`
data "betterado_project" "shared" {
  name = %[3]q
}

resource "betterado_group" "test" {
  scope        = data.betterado_project.shared.id
  display_name = %[1]q
}

resource "betterado_group" "member" {
  scope        = data.betterado_project.shared.id
  display_name = %[2]q
}

resource "betterado_group_membership" "test" {
  group   = betterado_group.test.descriptor
  mode    = "add"
  members = [betterado_group.member.descriptor]
}
`, groupName, memberGroupName, SharedFixtureProjectName)
}
