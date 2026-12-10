//go:build (all || resource_notification_subscription_diagnostics) && !exclude_resource_notification_subscription_diagnostics

package acceptancetests

import (
	"context"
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
// resource on it. The two flags are the values set on the diagnostics. Delivery
// results are left unset: the service rejects that switch on a subscription that
// is not a Service Hooks subscription, even when it is false.
func notifDiagAccConfig(email, subscriberID string, delivery, evaluation bool) string {
	return notifDiagAccSubscriptionConfig(email, subscriberID) + fmt.Sprintf(`
resource "betterado_notification_subscription_diagnostics" "test" {
  subscription_id            = betterado_notification_subscription.test.id
  delivery_tracing_enabled   = %[1]t
  evaluation_tracing_enabled = %[2]t
}
`, delivery, evaluation)
}

// notifDiagAccSubscriptionConfig is the subscription alone: the config before the diagnostics are
// adopted and after they are destroyed.
func notifDiagAccSubscriptionConfig(email, subscriberID string) string {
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
`, SharedFixtureProjectName, subscriberID, email)
}

// notifDiagAccSwitches are the three tracing switches of a subscription.
type notifDiagAccSwitches struct{ results, delivery, evaluation bool }

// notifDiagAccReadSwitches reads the switches of the subscription through the API.
func notifDiagAccReadSwitches(s *terraform.State, subscriptionNode string) (notifDiagAccSwitches, error) {
	rs, ok := s.RootModule().Resources[subscriptionNode]
	if !ok {
		return notifDiagAccSwitches{}, fmt.Errorf("resource %s not in state", subscriptionNode)
	}
	subID := rs.Primary.ID
	clients, err := getDirectClient()
	if err != nil {
		return notifDiagAccSwitches{}, fmt.Errorf("building ADO client: %w", err)
	}
	d, err := clients.NotificationClient.GetSubscriptionDiagnostics(context.Background(), notificationapi.GetSubscriptionDiagnosticsArgs{SubscriptionId: &subID})
	if err != nil {
		return notifDiagAccSwitches{}, fmt.Errorf("reading diagnostics of subscription %s: %w", subID, err)
	}
	on := func(t *notificationapi.SubscriptionTracing) bool { return t != nil && t.Enabled != nil && *t.Enabled }
	return notifDiagAccSwitches{results: on(d.DeliveryResults), delivery: on(d.DeliveryTracing), evaluation: on(d.EvaluationTracing)}, nil
}

// notifDiagAccRecordPrior stores the switches the subscription has before the diagnostics are adopted.
func notifDiagAccRecordPrior(prior *notifDiagAccSwitches) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got, err := notifDiagAccReadSwitches(s, "betterado_notification_subscription.test")
		if err != nil {
			return err
		}
		*prior = got
		return nil
	}
}

// notifDiagAccCheckRestored asserts, through the API, that destroying the diagnostics resource put
// the switches the subscription had before it adopted them back. It runs in a step whose config
// still holds the subscription.
func notifDiagAccCheckRestored(prior *notifDiagAccSwitches) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		return testutils.EventuallyGone(func() error {
			got, err := notifDiagAccReadSwitches(s, "betterado_notification_subscription.test")
			if err != nil {
				return err
			}
			if got != *prior {
				return fmt.Errorf("switches are %+v after the diagnostics were destroyed, they were %+v before they were adopted", got, *prior)
			}
			return nil
		})
	}
}

// checkNotifDiagLive reads the diagnostics straight from the API and asserts the
// three switches, and (once per run) captures the response as live evidence.
func checkNotifDiagLive(tfNode string, delivery, evaluation bool) resource.TestCheckFunc {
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
		d, err := clients.NotificationClient.GetSubscriptionDiagnostics(context.Background(), notificationapi.GetSubscriptionDiagnosticsArgs{SubscriptionId: &subID})
		if err != nil {
			return fmt.Errorf("reading diagnostics of subscription %s: %w", subID, err)
		}
		want := map[string]bool{"delivery_tracing": delivery, "evaluation_tracing": evaluation}
		got := map[string]*notificationapi.SubscriptionTracing{"delivery_tracing": d.DeliveryTracing, "evaluation_tracing": d.EvaluationTracing}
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
			d, err := clients.NotificationClient.GetSubscriptionDiagnostics(context.Background(), notificationapi.GetSubscriptionDiagnosticsArgs{SubscriptionId: &subID})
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

// TestAccNotificationSubscriptionDiagnostics_basic records the switches of a new
// subscription, sets non-default tracing switches, asserts them by API read-back,
// checks idempotency, flips the evaluation switch off, imports the settings by
// subscription id, and destroys the diagnostics resource alone to check the
// recorded switches are read back.
func TestAccNotificationSubscriptionDiagnostics_basic(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping live acceptance test")
	}
	email, subscriberID := resolveNotificationSubscriberDirect(t)
	tfNode := "betterado_notification_subscription_diagnostics.test"
	var prior notifDiagAccSwitches

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkNotifDiagDestroyed,
		Steps: []resource.TestStep{
			// The subscription alone: record the switches the diagnostics resource will adopt.
			{
				Config: notifDiagAccSubscriptionConfig(email, subscriberID),
				Check:  notifDiagAccRecordPrior(&prior),
			},
			{
				Config: notifDiagAccConfig(email, subscriberID, true, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "id", "betterado_notification_subscription.test", "id"),
					resource.TestCheckResourceAttrPair(tfNode, "subscription_id", "betterado_notification_subscription.test", "id"),
					resource.TestCheckResourceAttr(tfNode, "delivery_tracing_enabled", "true"),
					resource.TestCheckResourceAttr(tfNode, "evaluation_tracing_enabled", "true"),
					resource.TestCheckResourceAttrSet(tfNode, "delivery_tracing_max_traced_entries"),
					resource.TestCheckResourceAttrSet(tfNode, "delivery_tracing_start_date"),
					resource.TestCheckResourceAttrSet(tfNode, "delivery_tracing_end_date"),
					resource.TestCheckResourceAttrSet(tfNode, "evaluation_tracing_start_date"),
					resource.TestCheckResourceAttrSet(tfNode, "evaluation_tracing_end_date"),
					resource.TestCheckResourceAttrSet(tfNode, "evaluation_tracing_max_traced_entries"),
					checkNotifDiagLive(tfNode, true, true),
				),
			},
			{
				Config:             notifDiagAccConfig(email, subscriberID, true, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: notifDiagAccConfig(email, subscriberID, true, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "delivery_tracing_enabled", "true"),
					resource.TestCheckResourceAttr(tfNode, "evaluation_tracing_enabled", "false"),
					checkNotifDiagLive(tfNode, true, false),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Destroying the diagnostics resource (the subscription stays) puts the recorded switches back.
			{
				Config: notifDiagAccSubscriptionConfig(email, subscriberID),
				Check:  notifDiagAccCheckRestored(&prior),
			},
		},
	})
}
