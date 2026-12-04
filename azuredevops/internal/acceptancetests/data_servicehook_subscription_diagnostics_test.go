//go:build (all || data_servicehook_subscription_diagnostics) && !exclude_data_servicehook_subscription_diagnostics

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccServicehookSubscriptionDiagnosticsDataSource_basic(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	url := "https://example.com/" + testutils.GenerateResourceName()
	const ds = "data.betterado_servicehook_subscription_diagnostics.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookDiagnosticsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclServicehookDiagnosticsDataSource(fixture.ProjectID, url),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(ds, "id", "betterado_servicehook_webhook_tfs.test", "id"),
					resource.TestCheckResourceAttr(ds, "delivery_results.enabled", "true"),
					resource.TestCheckResourceAttr(ds, "delivery_tracing.enabled", "true"),
					resource.TestCheckResourceAttr(ds, "evaluation_tracing.enabled", "false"),
					resource.TestCheckResourceAttrPair(ds, "delivery_tracing.max_traced_entries", diagnosticsNode, "delivery_tracing.max_traced_entries"),
					resource.TestCheckResourceAttrPair(ds, "delivery_tracing.start_date", diagnosticsNode, "delivery_tracing.start_date"),
					resource.TestCheckResourceAttrSet(ds, "delivery_results.max_traced_entries"),
				),
			},
		},
	})
}

func hclServicehookDiagnosticsDataSource(projectID, url string) string {
	return fmt.Sprintf(`
%[1]s

data "betterado_servicehook_subscription_diagnostics" "test" {
  subscription_id = betterado_servicehook_subscription_diagnostics.test.id
}
`, hclServicehookDiagnostics(projectID, url, true, false))
}
