//go:build (all || data_commerce_offer_meters) && !exclude_data_commerce_offer_meters

package acceptancetests

import (
	"context"
	"fmt"
	"regexp"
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
						want, err := clients.CommerceReadsClient.GetMeter(context.Background(), commercereads.GetMeterArgs{ResourceName: &name})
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

// TestAccCommerceOfferMetersDataSource_requiresResourceNames shows that the
// data source rejects a configuration without a resource to read at plan time:
// the meters listing is not offered (betterado_commerce_package lists every
// meter of the organization).
func TestAccCommerceOfferMetersDataSource_requiresResourceNames(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      `data "betterado_commerce_offer_meters" "test" {}`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`resource_names`),
			},
			{
				Config:      `data "betterado_commerce_offer_meters" "test" { resource_names = [] }`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)at\s+least\s+1`),
			},
		},
	})
}
