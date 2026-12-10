//go:build (all || data_commerce_package) && !exclude_data_commerce_package

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccCommercePackageDataSource_basic reads the commerce package and
// compares its meters and subscriptions with the API's own answer.
func TestAccCommercePackageDataSource_basic(t *testing.T) {
	ds := "data.betterado_commerce_package.test"
	config := `data "betterado_commerce_package" "test" {}`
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
					want, err := clients.CommerceReadsClient.GetCommercePackage(context.Background())
					if err != nil {
						return fmt.Errorf("reading the commerce package from the API: %w", err)
					}
					if want.OfferMeters == nil || len(*want.OfferMeters) == 0 {
						return fmt.Errorf("the commerce package lists no offer meter")
					}
					if want.OfferSubscriptions == nil || len(*want.OfferSubscriptions) == 0 {
						return fmt.Errorf("the commerce package lists no offer subscription")
					}
					_ = testutils.CaptureLiveEvidence("acceptance-data-commerce-package", memberEntitlement05VsspsURL("commerce/commercepackage"), want)

					meter := (*want.OfferMeters)[0]
					subscription := (*want.OfferSubscriptions)[0]
					return resource.ComposeTestCheckFunc(
						resource.TestCheckResourceAttr(ds, "id", "commerce-package"),
						resource.TestCheckResourceAttr(ds, "offer_meters.#", fmt.Sprint(len(*want.OfferMeters))),
						resource.TestCheckResourceAttr(ds, "offer_meters.0.name", *meter.Name),
						resource.TestCheckResourceAttr(ds, "offer_meters.0.meter_id", fmt.Sprint(*meter.MeterId)),
						resource.TestCheckResourceAttr(ds, "offer_meters.0.platform_meter_id", meter.PlatformMeterId.String()),
						resource.TestCheckResourceAttr(ds, "offer_meters.0.maximum_quantity", fmt.Sprint(*meter.MaximumQuantity)),
						resource.TestCheckResourceAttr(ds, "offer_meters.0.included_quantity", fmt.Sprint(*meter.IncludedQuantity)),
						resource.TestCheckResourceAttr(ds, "offer_meters.0.committed_quantity", fmt.Sprint(*meter.CommittedQuantity)),
						resource.TestCheckResourceAttr(ds, "offer_meters.0.billing_mode", string(*meter.BillingMode)),
						resource.TestCheckResourceAttr(ds, "offer_meters.0.category", string(*meter.Category)),
						resource.TestCheckResourceAttr(ds, "offer_meters.0.status", string(*meter.Status)),
						resource.TestCheckResourceAttr(ds, "offer_meters.0.is_first_party", fmt.Sprint(*meter.IsFirstParty)),
						resource.TestCheckResourceAttr(ds, "offer_subscriptions.#", fmt.Sprint(len(*want.OfferSubscriptions))),
						resource.TestCheckResourceAttr(ds, "offer_subscriptions.0.offer_meter.name", *subscription.OfferMeter.Name),
						resource.TestCheckResourceAttr(ds, "offer_subscriptions.0.committed_quantity", fmt.Sprint(*subscription.CommittedQuantity)),
						resource.TestCheckResourceAttr(ds, "offer_subscriptions.0.included_quantity", fmt.Sprint(*subscription.IncludedQuantity)),
						resource.TestCheckResourceAttr(ds, "offer_subscriptions.0.maximum_quantity", fmt.Sprint(*subscription.MaximumQuantity)),
						resource.TestCheckResourceAttr(ds, "offer_subscriptions.0.is_useable", fmt.Sprint(*subscription.IsUseable)),
						resource.TestCheckResourceAttr(ds, "offer_subscriptions.0.renewal_group", string(*subscription.RenewalGroup)),
						resource.TestCheckResourceAttrSet(ds, "offer_subscriptions.0.reset_date"),
						resource.TestCheckResourceAttr(ds, "configuration.%", fmt.Sprint(len(*want.Configuration))),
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
