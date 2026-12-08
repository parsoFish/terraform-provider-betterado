//go:build (all || data_commerce_offer_subscription) && !exclude_data_commerce_offer_subscription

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

// commerceOfferSubscriptionAccEnv names a resource whose offer subscription the
// organization's service still serves.
const commerceOfferSubscriptionAccEnv = "AZDO_TEST_COMMERCE_OFFER_SUBSCRIPTION_NAME"

// TestAccCommerceOfferSubscriptionDataSource_basic reads the offer subscription
// of a named resource. The route answers 400 "Deprecated SPS API" on the live
// organization, so the test runs only where an operator names a resource it serves.
func TestAccCommerceOfferSubscriptionDataSource_basic(t *testing.T) {
	testutils.SkipHeldBack(t, "betterado_commerce_offer_subscription")
	name := os.Getenv(commerceOfferSubscriptionAccEnv)
	if name == "" {
		t.Skip("the offer subscription route answers 400 Deprecated SPS API on this organization; " + commerceOfferSubscriptionAccEnv + " not set")
	}
	ds := "data.betterado_commerce_offer_subscription.test"
	config := fmt.Sprintf(`
data "betterado_commerce_offer_subscription" "test" {
  resource_name = %q
}
`, name)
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
					want, err := clients.CommerceReadsClient.GetOfferSubscription(clients.Ctx, commercereads.GetOfferSubscriptionArgs{ResourceName: &name})
					if err != nil {
						return fmt.Errorf("reading the offer subscription from the API: %w", err)
					}
					_ = testutils.CaptureLiveEvidence("acceptance-data-commerce-offer-subscription", memberEntitlement05VsspsURL("commerce/offersubscription/"+name), want)
					return resource.ComposeTestCheckFunc(
						resource.TestCheckResourceAttr(ds, "id", name),
						resource.TestCheckResourceAttr(ds, "committed_quantity", fmt.Sprint(*want.CommittedQuantity)),
						resource.TestCheckResourceAttr(ds, "included_quantity", fmt.Sprint(*want.IncludedQuantity)),
						resource.TestCheckResourceAttr(ds, "maximum_quantity", fmt.Sprint(*want.MaximumQuantity)),
						resource.TestCheckResourceAttr(ds, "is_useable", fmt.Sprint(*want.IsUseable)),
						resource.TestCheckResourceAttr(ds, "offer_meter.name", *want.OfferMeter.Name),
						resource.TestCheckResourceAttr(ds, "offer_subscription_id", want.OfferSubscriptionId.String()),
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
