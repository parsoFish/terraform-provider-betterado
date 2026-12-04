//go:build (all || resource_servicehook_subscription_diagnostics) && !exclude_resource_servicehook_subscription_diagnostics

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

const diagnosticsNode = "betterado_servicehook_subscription_diagnostics.test"

func TestAccServicehookSubscriptionDiagnostics_basic(t *testing.T) {
	fixture := SharedReleaseFixture(t) // reuses betterado-standing-demo, no new project
	url := "https://example.com/" + testutils.GenerateResourceName()

	on := hclServicehookDiagnostics(fixture.ProjectID, url, true, false)
	updated := hclServicehookDiagnostics(fixture.ProjectID, url, false, true)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookDiagnosticsDestroyed,
		Steps: []resource.TestStep{
			// Step 1: non-default values, read back from the API.
			{
				Config: on,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(diagnosticsNode, "id", "betterado_servicehook_webhook_tfs.test", "id"),
					// delivery_results is read-only: the service keeps it on and rejects writes.
					resource.TestCheckResourceAttr(diagnosticsNode, "delivery_results.enabled", "true"),
					resource.TestCheckResourceAttrSet(diagnosticsNode, "delivery_results.end_date"),
					resource.TestCheckResourceAttrSet(diagnosticsNode, "delivery_results.max_traced_entries"),
					resource.TestCheckResourceAttr(diagnosticsNode, "delivery_tracing.enabled", "true"),
					resource.TestCheckResourceAttrSet(diagnosticsNode, "delivery_tracing.start_date"),
					resource.TestCheckResourceAttrSet(diagnosticsNode, "delivery_tracing.end_date"),
					resource.TestCheckResourceAttrSet(diagnosticsNode, "delivery_tracing.max_traced_entries"),
					resource.TestCheckResourceAttr(diagnosticsNode, "evaluation_tracing.enabled", "false"),
					checkServicehookDiagnosticsLive(diagnosticsNode, map[string]bool{"deliveryTracing": true, "evaluationTracing": false}),
				),
			},
			// Step 2: idempotency.
			{Config: on, PlanOnly: true, ExpectNonEmptyPlan: false},
			// Step 3: update flips every flag.
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(diagnosticsNode, "delivery_tracing.enabled", "false"),
					resource.TestCheckResourceAttr(diagnosticsNode, "evaluation_tracing.enabled", "true"),
					resource.TestCheckResourceAttrSet(diagnosticsNode, "evaluation_tracing.start_date"),
					resource.TestCheckResourceAttrSet(diagnosticsNode, "evaluation_tracing.end_date"),
					resource.TestCheckResourceAttrSet(diagnosticsNode, "evaluation_tracing.max_traced_entries"),
					checkServicehookDiagnosticsLive(diagnosticsNode, map[string]bool{"deliveryTracing": false, "evaluationTracing": true}),
				),
			},
			{Config: updated, PlanOnly: true, ExpectNonEmptyPlan: false},
			// Step 4: import by subscription id.
			{
				ResourceName:      diagnosticsNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func hclServicehookDiagnostics(projectID, url string, delivery, evaluation bool) string {
	return fmt.Sprintf(`
resource "betterado_servicehook_webhook_tfs" "test" {
  project_id = %[1]q
  url        = %[2]q
  git_push {}
}

resource "betterado_servicehook_subscription_diagnostics" "test" {
  subscription_id = betterado_servicehook_webhook_tfs.test.id
  delivery_tracing = {
    enabled = %[3]t
  }
  evaluation_tracing = {
    enabled = %[4]t
  }
}
`, projectID, url, delivery, evaluation)
}

// diagnosticsEnabledFlags reads the diagnostics of a subscription from the
// API, keyed by the REST property name.
func diagnosticsEnabledFlags(subscriptionID string) (map[string]bool, error) {
	clients, err := getDirectClient()
	if err != nil {
		return nil, err
	}
	d, err := clients.ServiceHooksClient.GetSubscriptionDiagnostics(clients.Ctx, servicehooks.GetSubscriptionDiagnosticsArgs{SubscriptionId: &subscriptionID})
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	if d.DeliveryResults != nil && d.DeliveryResults.Enabled != nil {
		out["deliveryResults"] = *d.DeliveryResults.Enabled
	}
	if d.DeliveryTracing != nil && d.DeliveryTracing.Enabled != nil {
		out["deliveryTracing"] = *d.DeliveryTracing.Enabled
	}
	if d.EvaluationTracing != nil && d.EvaluationTracing.Enabled != nil {
		out["evaluationTracing"] = *d.EvaluationTracing.Enabled
	}
	return out, nil
}

// checkServicehookDiagnosticsLive compares the API's flags with the expected
// ones and captures the live response as evidence.
func checkServicehookDiagnosticsLive(node string, want map[string]bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("resource %s not found in state", node)
		}
		id := res.Primary.ID
		got, err := diagnosticsEnabledFlags(id)
		if err != nil {
			return fmt.Errorf("reading diagnostics of subscription %s: %w", id, err)
		}
		for name, enabled := range want {
			if got[name] != enabled {
				return fmt.Errorf("API reports %s=%t for subscription %s, want %t", name, got[name], id, enabled)
			}
		}
		clients, err := getDirectClient()
		if err == nil {
			if d, getErr := clients.ServiceHooksClient.GetSubscriptionDiagnostics(clients.Ctx, servicehooks.GetSubscriptionDiagnosticsArgs{SubscriptionId: &id}); getErr == nil {
				orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
				url := fmt.Sprintf("%s/_apis/hooks/subscriptions/%s/diagnostics?api-version=7.1-preview.1", orgURL, id)
				_ = testutils.CaptureLiveEvidence("acceptance-resource-servicehook-subscription-diagnostics", url, d)
			}
		}
		return nil
	}
}

// checkServicehookDiagnosticsDestroyed passes once the settings are off or the
// subscription (and with it the settings) is gone.
func checkServicehookDiagnosticsDestroyed(s *terraform.State) error {
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_servicehook_subscription_diagnostics" {
			continue
		}
		id := res.Primary.ID
		err := testutils.EventuallyGone(func() error {
			flags, err := diagnosticsEnabledFlags(id)
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return fmt.Errorf("reading diagnostics of subscription %s: %w", id, err)
			}
			for name, enabled := range flags {
				if enabled {
					return fmt.Errorf("diagnostics setting %s of subscription %s is still on after destroy", name, id)
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}
