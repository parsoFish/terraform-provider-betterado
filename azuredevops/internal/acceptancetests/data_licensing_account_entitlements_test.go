//go:build (all || data_licensing_account_entitlements) && !exclude_data_licensing_account_entitlements

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/licensingreads"
)

// licensingAccountEntitlementsAccTop is the page size of the API read-back.
const licensingAccountEntitlementsAccTop = 500

// TestAccLicensingAccountEntitlementsDataSource_all lists every licence and
// compares the list with the API's own.
func TestAccLicensingAccountEntitlementsDataSource_all(t *testing.T) {
	ds := "data.betterado_licensing_account_entitlements.test"
	config := `data "betterado_licensing_account_entitlements" "test" {}`
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: func(s *terraform.State) error {
					clients, err := memberEntitlement05Client()
					if err != nil {
						return err
					}
					top, skip := licensingAccountEntitlementsAccTop, 0
					want, err := clients.LicensingReadsClient.ListAccountEntitlements(context.Background(), licensingreads.ListAccountEntitlementsArgs{Top: &top, Skip: &skip})
					if err != nil {
						return fmt.Errorf("listing the licences from the API: %w", err)
					}
					if len(*want) == 0 {
						return fmt.Errorf("the organization lists no licence, the data source cannot be compared")
					}
					// The evidence carries the count only: the licences are personal data.
					_ = testutils.CaptureLiveEvidence("acceptance-data-licensing-account-entitlements",
						memberEntitlement05VsspsURL("licensing/entitlements"), map[string]int{"count": len(*want)})
					first := (*want)[0]
					return resource.ComposeTestCheckFunc(
						resource.TestCheckResourceAttr(ds, "id", "all"),
						resource.TestCheckResourceAttr(ds, "entitlements.#", fmt.Sprint(len(*want))),
						resource.TestCheckResourceAttr(ds, "entitlements.0.user_id", first.UserId.String()),
						resource.TestCheckResourceAttr(ds, "entitlements.0.account_id", first.AccountId.String()),
						resource.TestCheckResourceAttr(ds, "entitlements.0.license", *first.License),
						resource.TestCheckResourceAttr(ds, "entitlements.0.status", *first.Status),
						resource.TestCheckResourceAttr(ds, "entitlements.0.origin", *first.Origin),
						resource.TestCheckResourceAttr(ds, "entitlements.0.assignment_source", *first.AssignmentSource),
						resource.TestCheckResourceAttrSet(ds, "entitlements.0.assignment_date"),
						resource.TestCheckResourceAttrSet(ds, "entitlements.0.date_created"),
						resource.TestCheckResourceAttrSet(ds, "entitlements.0.last_updated"),
						resource.TestCheckResourceAttrSet(ds, "entitlements.0.user.descriptor"),
					)(s)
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

// TestAccLicensingAccountEntitlementsDataSource_filter narrows the list with the
// search route, filtering on the calling identity's own name, and compares with the API.
func TestAccLicensingAccountEntitlementsDataSource_filter(t *testing.T) {
	ds := "data.betterado_licensing_account_entitlements.test"
	config := `
data "betterado_licensing_account_entitlement" "me" {
  me = true
}

data "betterado_licensing_account_entitlements" "test" {
  filter = "name eq '${data.betterado_licensing_account_entitlement.me.user.display_name}'"
}
`
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: func(s *terraform.State) error {
					clients, err := memberEntitlement05Client()
					if err != nil {
						return err
					}
					me, err := clients.LicensingReadsClient.GetMyAccountEntitlement(context.Background())
					if err != nil {
						return fmt.Errorf("reading the calling identity's licence from the API: %w", err)
					}
					filter := fmt.Sprintf("name eq '%s'", *me.User.DisplayName)
					want, err := clients.LicensingReadsClient.SearchAccountEntitlements(context.Background(), licensingreads.SearchAccountEntitlementsArgs{Filter: &filter})
					if err != nil {
						return fmt.Errorf("searching the licences through the API: %w", err)
					}
					if want.AccountEntitlements == nil || len(*want.AccountEntitlements) == 0 {
						return fmt.Errorf("the search for the calling identity found nothing")
					}
					found := false
					for _, e := range *want.AccountEntitlements {
						if *e.UserId == *me.UserId {
							found = true
						}
					}
					if !found {
						return fmt.Errorf("the search did not find the calling identity")
					}
					_ = testutils.CaptureLiveEvidence("acceptance-data-licensing-account-entitlements-search",
						memberEntitlement05VsspsURL("licensing/entitlements/search"), map[string]int{"count": len(*want.AccountEntitlements)})
					return resource.ComposeTestCheckFunc(
						resource.TestCheckResourceAttr(ds, "entitlements.#", fmt.Sprint(len(*want.AccountEntitlements))),
						resource.TestCheckTypeSetElemNestedAttrs(ds, "entitlements.*", map[string]string{"user_id": me.UserId.String()}),
					)(s)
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
