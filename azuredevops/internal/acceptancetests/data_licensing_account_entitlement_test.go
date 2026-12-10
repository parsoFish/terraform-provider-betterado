//go:build (all || data_licensing_account_entitlement) && !exclude_data_licensing_account_entitlement

package acceptancetests

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/licensingreads"
)

// licensingAccountEntitlementAccCheck compares the data source with the API's own answer.
func licensingAccountEntitlementAccCheck(ds, route string, read func(*client.AggregatedClient) (*licensingreads.AccountEntitlement, error)) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := memberEntitlement05Client()
		if err != nil {
			return err
		}
		want, err := read(clients)
		if err != nil {
			return fmt.Errorf("reading the licence from the API: %w", err)
		}
		// The evidence carries no identity: the licence of an organization's user is personal data.
		evidence := *want
		evidence.User = nil
		_ = testutils.CaptureLiveEvidence("acceptance-data-licensing-account-entitlement", memberEntitlement05VsspsURL(route), evidence)

		checks := []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(ds, "id", want.UserId.String()),
			resource.TestCheckResourceAttr(ds, "user_id", want.UserId.String()),
			resource.TestCheckResourceAttr(ds, "account_id", want.AccountId.String()),
			resource.TestCheckResourceAttr(ds, "license", *want.License),
			resource.TestCheckResourceAttr(ds, "status", *want.Status),
			resource.TestCheckResourceAttr(ds, "origin", *want.Origin),
			resource.TestCheckResourceAttr(ds, "assignment_source", *want.AssignmentSource),
			resource.TestCheckResourceAttrSet(ds, "assignment_date"),
			resource.TestCheckResourceAttrSet(ds, "date_created"),
			resource.TestCheckResourceAttrSet(ds, "last_updated"),
			resource.TestCheckResourceAttrSet(ds, "external_last_sync_date"),
			resource.TestCheckResourceAttr(ds, "user.display_name", *want.User.DisplayName),
			resource.TestCheckResourceAttr(ds, "user.unique_name", *want.User.UniqueName),
			resource.TestCheckResourceAttr(ds, "user.descriptor", *want.User.Descriptor),
		}
		return resource.ComposeTestCheckFunc(checks...)(s)
	}
}

// TestAccLicensingAccountEntitlementDataSource_me reads the licence of the
// identity the provider authenticates as, then the same licence by user id.
func TestAccLicensingAccountEntitlementDataSource_me(t *testing.T) {
	config := `
data "betterado_licensing_account_entitlement" "me" {
  me = true
}

data "betterado_licensing_account_entitlement" "by_id" {
  user_id = data.betterado_licensing_account_entitlement.me.user_id
}
`
	me := "data.betterado_licensing_account_entitlement.me"
	byID := "data.betterado_licensing_account_entitlement.by_id"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					licensingAccountEntitlementAccCheck(me, "licensing/entitlements/me", func(c *client.AggregatedClient) (*licensingreads.AccountEntitlement, error) {
						return c.LicensingReadsClient.GetMyAccountEntitlement(context.Background())
					}),
					// The calling identity's rights are computed by the service.
					resource.TestCheckResourceAttrSet(me, "rights.level"),
					// The by-id read of the same user matches the me read, except for rights.
					resource.TestCheckResourceAttrPair(byID, "id", me, "id"),
					resource.TestCheckResourceAttrPair(byID, "license", me, "license"),
					resource.TestCheckResourceAttrPair(byID, "status", me, "status"),
					resource.TestCheckResourceAttrPair(byID, "account_id", me, "account_id"),
					resource.TestCheckResourceAttrPair(byID, "user.descriptor", me, "user.descriptor"),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccLicensingAccountEntitlementDataSource_selectorErrors checks the plan
// rejects a configuration that selects no user, or two ways of selecting one.
func TestAccLicensingAccountEntitlementDataSource_selectorErrors(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      `data "betterado_licensing_account_entitlement" "test" {}`,
				ExpectError: regexp.MustCompile(`(?s)Set either user_id or me`),
			},
			{
				Config: `
data "betterado_licensing_account_entitlement" "test" {
  me      = true
  user_id = "00000000-0000-0000-0000-000000000001"
}
`,
				ExpectError: regexp.MustCompile(`(?s)Set either user_id or me = true, not both`),
			},
			{
				Config: `
data "betterado_licensing_account_entitlement" "test" {
  user_id = "not-a-uuid"
}
`,
				ExpectError: regexp.MustCompile(`(?s)is not a UUID`),
			},
		},
	})
}
