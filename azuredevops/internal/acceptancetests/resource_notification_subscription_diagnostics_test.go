//go:build (all || resource_notification_subscription_diagnostics) && !exclude_resource_notification_subscription_diagnostics

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// notifDiagAccConfig renders a subscription (the standing fixture project, the
// user resolved by resolveNotificationSubscriberDirect) and the diagnostics
// resource on it. The three flags are the values set on the diagnostics.
func notifDiagAccConfig(email, subscriberID string, results, delivery, evaluation bool) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_notification_subscription" "test" {
  project_id        = data.betterado_project.test.id
  subscription_type = "ms.vss-work.workitem-changed-event"
  subscriber_id     = %[2]q
  channel_type      = "EmailHtml"
  channel_address   = %[3]q
}

resource "betterado_notification_subscription_diagnostics" "test" {
  subscription_id            = betterado_notification_subscription.test.id
  delivery_results_enabled   = %[4]t
  delivery_tracing_enabled   = %[5]t
  evaluation_tracing_enabled = %[6]t
}
`, SharedFixtureProjectName, subscriberID, email, results, delivery, evaluation)
}

// checkNotifDiagLive reads the diagnostics straight from the API and asserts the
// three switches, and (once per run) captures the response as live evidence.
func checkNotifDiagLive(tfNode string, results, delivery, evaluation bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not in state", tfNode)
		}
		subID := rs.Primary.Attributes["subscription_id"]
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building ADO client: %w", err)
		}
		d, err := clients.NotificationClient.GetSubscriptionDiagnostics(clients.Ctx, notificationapi.GetSubscriptionDiagnosticsArgs{SubscriptionId: &subID})
		if err != nil {
			return fmt.Errorf("reading diagnostics of subscription %s: %w", subID, err)
		}
		want := map[string]bool{"delivery_results": results, "delivery_tracing": delivery, "evaluation_tracing": evaluation}
		got := map[string]*notificationapi.SubscriptionTracing{"delivery_results": d.DeliveryResults, "delivery_tracing": d.DeliveryTracing, "evaluation_tracing": d.EvaluationTracing}
		for k, w := range want {
			if got[k] == nil || got[k].Enabled == nil || *got[k].Enabled != w {
				return fmt.Errorf("API %s.enabled: want %t, got %+v", k, w, got[k])
			}
		}
		url := fmt.Sprintf("%s/_apis/notification/subscriptions/%s/diagnostics?api-version=7.1-preview.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), subID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-betterado_notification_subscription_diagnostics", url, d)
		return nil
	}
}

// checkNotifDiagDestroyed asserts the diagnostics are no longer active once the
// resource is destroyed: the subscription is gone (404 or pendingDeletion), or
// every tracing block is switched off.
func checkNotifDiagDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("building ADO client: %w", err)
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_notification_subscription_diagnostics" {
			continue
		}
		subID := rs.Primary.Attributes["subscription_id"]
		if err := testutils.EventuallyGone(func() error {
			d, err := clients.NotificationClient.GetSubscriptionDiagnostics(clients.Ctx, notificationapi.GetSubscriptionDiagnosticsArgs{SubscriptionId: &subID})
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return fmt.Errorf("reading diagnostics of subscription %s after destroy: %w", subID, err)
			}
			for name, tr := range map[string]*notificationapi.SubscriptionTracing{"delivery_results": d.DeliveryResults, "delivery_tracing": d.DeliveryTracing, "evaluation_tracing": d.EvaluationTracing} {
				if tr != nil && tr.Enabled != nil && *tr.Enabled {
					return fmt.Errorf("diagnostics %s of subscription %s still enabled after destroy", name, subID)
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// TestAccNotificationSubscriptionDiagnostics_basic sets non-default tracing
// switches, asserts them by API read-back, checks idempotency, updates two of
// them, and imports the settings by subscription id.
func TestAccNotificationSubscriptionDiagnostics_basic(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping live acceptance test")
	}
	email, subscriberID := resolveNotificationSubscriberDirect(t)
	tfNode := "betterado_notification_subscription_diagnostics.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkNotifDiagDestroyed,
		Steps: []resource.TestStep{
			{
				Config: notifDiagAccConfig(email, subscriberID, true, true, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "id", "betterado_notification_subscription.test", "id"),
					resource.TestCheckResourceAttrPair(tfNode, "subscription_id", "betterado_notification_subscription.test", "id"),
					resource.TestCheckResourceAttr(tfNode, "delivery_results_enabled", "true"),
					resource.TestCheckResourceAttr(tfNode, "delivery_tracing_enabled", "true"),
					resource.TestCheckResourceAttr(tfNode, "evaluation_tracing_enabled", "true"),
					resource.TestCheckResourceAttrSet(tfNode, "delivery_results_max_traced_entries"),
					resource.TestCheckResourceAttrSet(tfNode, "delivery_tracing_max_traced_entries"),
					resource.TestCheckResourceAttrSet(tfNode, "evaluation_tracing_max_traced_entries"),
					resource.TestCheckResourceAttrSet(tfNode, "delivery_tracing_traced_entries"),
					checkNotifDiagLive(tfNode, true, true, true),
				),
			},
			{
				Config:             notifDiagAccConfig(email, subscriberID, true, true, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: notifDiagAccConfig(email, subscriberID, false, true, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "delivery_results_enabled", "false"),
					resource.TestCheckResourceAttr(tfNode, "delivery_tracing_enabled", "true"),
					resource.TestCheckResourceAttr(tfNode, "evaluation_tracing_enabled", "false"),
					checkNotifDiagLive(tfNode, false, true, false),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}
