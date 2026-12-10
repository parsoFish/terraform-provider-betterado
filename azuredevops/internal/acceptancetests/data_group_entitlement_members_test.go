//go:build (all || data_group_entitlement_members) && !exclude_data_group_entitlement_members

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/groupentitlementmembers"
)

// groupEntitlementMembersAccGroupEnv optionally names the group entitlement to read.
const groupEntitlementMembersAccGroupEnv = "AZDO_TEST_GROUP_ENTITLEMENT_ID"

// groupEntitlementMembersAccPageSize is the page size of the API read-back.
const groupEntitlementMembersAccPageSize = 100

// groupEntitlementMembersAccGroup picks the group entitlement to read: the one
// the environment names, else the first the organization already has. The test
// creates no group entitlement (that would add a licence rule to the
// organization), so it skips when there is none.
func groupEntitlementMembersAccGroup(t *testing.T, clients *client.AggregatedClient) uuid.UUID {
	t.Helper()
	if id := os.Getenv(groupEntitlementMembersAccGroupEnv); id != "" {
		parsed, err := uuid.Parse(id)
		if err != nil {
			t.Fatalf("%s is not a UUID: %v", groupEntitlementMembersAccGroupEnv, err)
		}
		return parsed
	}
	groups, err := clients.MemberEntitleManagementClient.GetGroupEntitlements(context.Background(), memberentitlementmanagement.GetGroupEntitlementsArgs{})
	if err != nil {
		t.Fatalf("listing the group entitlements: %v", err)
	}
	if groups != nil {
		for _, g := range *groups {
			if g.Id != nil {
				return *g.Id
			}
		}
	}
	t.Skip("the organization has no group entitlement to read, and " + groupEntitlementMembersAccGroupEnv + " is not set")
	return uuid.Nil
}

// TestAccGroupEntitlementMembersDataSource_basic reads the direct members of an
// existing group entitlement and compares them with the API's own answer.
func TestAccGroupEntitlementMembersDataSource_basic(t *testing.T) {
	testutils.PreCheck(t, nil)
	clients, err := memberEntitlement05Client()
	if err != nil {
		t.Fatalf("building the ADO client: %v", err)
	}
	group := groupEntitlementMembersAccGroup(t, clients)

	ds := "data.betterado_group_entitlement_members.test"
	config := fmt.Sprintf(`
data "betterado_group_entitlement_members" "test" {
  group_id = %q
}
`, group.String())
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: func(s *terraform.State) error {
					maxResults := groupEntitlementMembersAccPageSize
					want, err := clients.GroupEntitlementMembersClient.GetGroupMembers(context.Background(), groupentitlementmembers.GetGroupMembersArgs{GroupId: &group, MaxResults: &maxResults})
					if err != nil {
						return fmt.Errorf("reading the group members from the API: %w", err)
					}
					count := 0
					if want.Members != nil {
						count = len(*want.Members)
					}
					// The evidence carries the count only: the members are personal data.
					_ = testutils.CaptureLiveEvidence("acceptance-data-group-entitlement-members",
						memberEntitlement05VsaexURL("groupentitlements/"+group.String()+"/members"), map[string]int{"count": count})
					checks := []resource.TestCheckFunc{
						resource.TestCheckResourceAttr(ds, "id", group.String()),
						resource.TestCheckResourceAttr(ds, "group_id", group.String()),
						resource.TestCheckResourceAttr(ds, "members.#", fmt.Sprint(count)),
					}
					if count > 0 {
						first := (*want.Members)[0]
						checks = append(
							checks,
							resource.TestCheckResourceAttr(ds, "members.0.id", first.Id.String()),
							resource.TestCheckResourceAttr(ds, "members.0.account_license_type", string(*first.AccessLevel.AccountLicenseType)),
							resource.TestCheckResourceAttr(ds, "members.0.licensing_source", string(*first.AccessLevel.LicensingSource)),
							resource.TestCheckResourceAttr(ds, "members.0.status", string(*first.AccessLevel.Status)),
							resource.TestCheckResourceAttr(ds, "members.0.user.descriptor", *first.User.Descriptor),
						)
					}
					return resource.ComposeTestCheckFunc(checks...)(s)
				},
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccGroupEntitlementMembersDataSource_unknownGroup checks a group id that
// belongs to no group entitlement is an error, not an empty list.
func TestAccGroupEntitlementMembersDataSource_unknownGroup(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_group_entitlement_members" "test" {
  group_id = "00000000-0000-0000-0000-000000000001"
}
`,
				ExpectError: regexp.MustCompile(`(?s)Error reading group entitlement members`),
			},
		},
	})
}
