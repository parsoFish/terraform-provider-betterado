//go:build (all || data_notification_subscription_diagnostics) && !exclude_data_notification_subscription_diagnostics

package acceptancetests

import (
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccNotificationSubscriptionDiagnostics_dataSource reads the diagnostics of
// a subscription whose tracing was switched on by the resource and asserts the
// data source reports the same values.
func TestAccNotificationSubscriptionDiagnostics_dataSource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping live acceptance test")
	}
	email, subscriberID := resolveNotificationSubscriberDirect(t)
	cfg := notifDiagAccConfig(email, subscriberID, false, true, true) + `
data "betterado_notification_subscription_diagnostics" "test" {
  subscription_id = betterado_notification_subscription_diagnostics.test.subscription_id
}
`
	ds := "data.betterado_notification_subscription_diagnostics.test"
	res := "betterado_notification_subscription_diagnostics.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkNotifDiagDestroyed,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(ds, "id", res, "id"),
					resource.TestCheckResourceAttr(ds, "delivery_results_enabled", "false"),
					resource.TestCheckResourceAttr(ds, "delivery_tracing_enabled", "true"),
					resource.TestCheckResourceAttr(ds, "evaluation_tracing_enabled", "true"),
					resource.TestCheckResourceAttrSet(ds, "delivery_tracing_max_traced_entries"),
					resource.TestCheckResourceAttrPair(ds, "evaluation_tracing_max_traced_entries", res, "evaluation_tracing_max_traced_entries"),
				),
			},
		},
	})
}
