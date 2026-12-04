//go:build (all || data_identity_group_members) && !exclude_data_identity_group_members

package acceptancetests

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccIdentityGroupMembersDataSource_basic lists the members of a group made
// for the test, asks the same question for a member and a non-member, and
// asserts the answers read back from the Identity API's membership routes.
func TestAccIdentityGroupMembersDataSource_basic(t *testing.T) {
	const (
		list   = "data.betterado_identity_group_members.list"
		member = "data.betterado_identity_group_members.member"
		other  = "data.betterado_identity_group_members.other"
	)
	containerName := testutils.GenerateResourceName()
	memberName := testutils.GenerateResourceName()
	otherName := testutils.GenerateResourceName()
	config := hclIdentityGroupMembers(containerName, memberName, otherName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGroupDestroyed,
		Steps: []resource.TestStep{
			// The groups first: the data sources must not read before the service
			// reflects the membership (it is eventually consistent after a write).
			{
				Config: hclIdentityMembershipFixture(containerName, memberName, otherName),
				Check:  identityAccCheckMembershipVisible("betterado_group.container", "betterado_group.member"),
			},
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					// the whole list, with a non-default query
					resource.TestCheckResourceAttrPair(list, "container_id", "betterado_group.container", "origin_id"),
					resource.TestCheckResourceAttrPair(list, "id", "betterado_group.container", "origin_id"),
					resource.TestCheckResourceAttr(list, "query_membership", "Expanded"),
					resource.TestCheckResourceAttr(list, "members.#", "1"),
					resource.TestCheckNoResourceAttr(list, "is_member"),
					identityAccCheckSetContains(list, "members", "betterado_group.member"),
					// a member
					resource.TestCheckResourceAttr(member, "is_member", "true"),
					resource.TestCheckResourceAttr(member, "members.#", "1"),
					identityAccCheckSetContains(member, "members", "betterado_group.member"),
					// a group that is not a member
					resource.TestCheckResourceAttr(other, "is_member", "false"),
					resource.TestCheckResourceAttr(other, "members.#", "0"),
					identityAccCaptureEvidence("acceptance-data-identity-group-members", "betterado_group.member"),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclIdentityGroupMembers(containerName, memberName, otherName string) string {
	return hclIdentityMembershipFixture(containerName, memberName, otherName) + `
data "betterado_identity_group_members" "list" {
  container_id     = betterado_group.container.origin_id
  query_membership = "Expanded"
}

data "betterado_identity_group_members" "member" {
  container_id = betterado_group.container.origin_id
  member_id    = betterado_group.member.origin_id
}

data "betterado_identity_group_members" "other" {
  container_id = betterado_group.container.origin_id
  member_id    = betterado_group.other.origin_id
}
`
}
