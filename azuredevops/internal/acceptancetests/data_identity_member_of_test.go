//go:build (all || data_identity_member_of) && !exclude_data_identity_member_of

package acceptancetests

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccIdentityMemberOfDataSource_basic reads the groups a test group belongs
// to, asks whether it belongs to the container and to an unrelated group, and
// asserts the answers read back from the Identity API's membersOf routes.
func TestAccIdentityMemberOfDataSource_basic(t *testing.T) {
	const (
		list   = "data.betterado_identity_member_of.list"
		inside = "data.betterado_identity_member_of.inside"
		other  = "data.betterado_identity_member_of.other"
	)
	containerName := testutils.GenerateResourceName()
	memberName := testutils.GenerateResourceName()
	otherName := testutils.GenerateResourceName()
	config := hclIdentityMemberOf(containerName, memberName, otherName)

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
					// every group the member belongs to, with a non-default query
					resource.TestCheckResourceAttrPair(list, "member_id", "betterado_group.member", "origin_id"),
					resource.TestCheckResourceAttrPair(list, "id", "betterado_group.member", "origin_id"),
					resource.TestCheckResourceAttr(list, "query_membership", "Direct"),
					resource.TestCheckResourceAttrSet(list, "member_of.#"),
					resource.TestCheckNoResourceAttr(list, "is_member_of"),
					identityAccCheckSetContains(list, "member_of", "betterado_group.container"),
					// the container the member belongs to
					resource.TestCheckResourceAttr(inside, "is_member_of", "true"),
					resource.TestCheckResourceAttr(inside, "member_of.#", "1"),
					identityAccCheckSetContains(inside, "member_of", "betterado_group.container"),
					// a group the member does not belong to
					resource.TestCheckResourceAttr(other, "is_member_of", "false"),
					resource.TestCheckResourceAttr(other, "member_of.#", "0"),
					identityAccCaptureEvidence("acceptance-data-identity-member-of", "betterado_group.container"),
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

func hclIdentityMemberOf(containerName, memberName, otherName string) string {
	return hclIdentityMembershipFixture(containerName, memberName, otherName) + `
data "betterado_identity_member_of" "list" {
  member_id        = betterado_group.member.origin_id
  query_membership = "Direct"
}

data "betterado_identity_member_of" "inside" {
  member_id    = betterado_group.member.origin_id
  container_id = betterado_group.container.origin_id
}

data "betterado_identity_member_of" "other" {
  member_id    = betterado_group.member.origin_id
  container_id = betterado_group.other.origin_id
}
`
}
