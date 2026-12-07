//go:build (all || data_commerce_offer_meters) && !exclude_data_commerce_offer_meters

package acceptancetests

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/commercereads"
)

// TestAccCommerceOfferMetersDataSource_named reads two named resources through
// the meters route and compares them with the API's own answer.
func TestAccCommerceOfferMetersDataSource_named(t *testing.T) {
	ds := "data.betterado_commerce_offer_meters.test"
	config := `
data "betterado_commerce_offer_meters" "test" {
  resource_names = ["Build", "Artifacts"]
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
					checks := []resource.TestCheckFunc{
						resource.TestCheckResourceAttr(ds, "id", "Build,Artifacts"),
						resource.TestCheckResourceAttr(ds, "meters.#", "2"),
					}
					for i, name := range []string{"Build", "Artifacts"} {
						name := name
						want, err := clients.CommerceReadsClient.GetMeter(clients.Ctx, commercereads.GetMeterArgs{ResourceName: &name})
						if err != nil {
							return fmt.Errorf("reading meter %s from the API: %w", name, err)
						}
						if i == 0 {
							_ = testutils.CaptureLiveEvidence("acceptance-data-commerce-offer-meters", memberEntitlement05VsspsURL("commerce/meters/"+name), want)
						}
						prefix := fmt.Sprintf("meters.%d.", i)
						checks = append(
							checks,
							resource.TestCheckResourceAttr(ds, prefix+"name", *want.Name),
							resource.TestCheckResourceAttr(ds, prefix+"committed_quantity", fmt.Sprint(*want.CommittedQuantity)),
							resource.TestCheckResourceAttr(ds, prefix+"included_quantity", fmt.Sprint(*want.IncludedQuantity)),
							resource.TestCheckResourceAttr(ds, prefix+"maximum_quantity", fmt.Sprint(*want.MaximumQuantity)),
							resource.TestCheckResourceAttr(ds, prefix+"is_useable", fmt.Sprint(*want.IsUseable)),
							resource.TestCheckResourceAttr(ds, prefix+"is_paid_billing_enabled", fmt.Sprint(*want.IsPaidBillingEnabled)),
							resource.TestCheckResourceAttr(ds, prefix+"disabled_reason", *want.DisabledReason),
							resource.TestCheckResourceAttrSet(ds, prefix+"reset_date"),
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

// TestAccCommerceOfferMetersDataSource_list reads the meters route without a
// resource name. The route answers 500 (NullReference) on the live organization,
// so the test runs only where an operator confirms the listing is served.
func TestAccCommerceOfferMetersDataSource_list(t *testing.T) {
	if os.Getenv("AZDO_TEST_COMMERCE_METERS_LIST") == "" {
		t.Skip("the meters listing route answers 500 on this organization; AZDO_TEST_COMMERCE_METERS_LIST not set")
	}
	ds := "data.betterado_commerce_offer_meters.test"
	config := `data "betterado_commerce_offer_meters" "test" {}`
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
					want, err := clients.CommerceReadsClient.ListMeters(clients.Ctx)
					if err != nil {
						return fmt.Errorf("listing the meters from the API: %w", err)
					}
					if len(*want) == 0 {
						return fmt.Errorf("the meters route lists nothing")
					}
					_ = testutils.CaptureLiveEvidence("acceptance-data-commerce-offer-meters-list", memberEntitlement05VsspsURL("commerce/meters"), want)
					first := (*want)[0]
					return resource.ComposeTestCheckFunc(
						resource.TestCheckResourceAttr(ds, "id", "all"),
						resource.TestCheckResourceAttr(ds, "meters.#", fmt.Sprint(len(*want))),
						resource.TestCheckResourceAttr(ds, "meters.0.name", *first.Name),
						resource.TestCheckResourceAttr(ds, "meters.0.meter_id", fmt.Sprint(*first.MeterId)),
						resource.TestCheckResourceAttr(ds, "meters.0.maximum_quantity", fmt.Sprint(*first.MaximumQuantity)),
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
