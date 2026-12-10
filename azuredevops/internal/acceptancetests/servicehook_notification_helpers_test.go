//go:build all || data_servicehook_notification || data_servicehook_notifications || data_servicehook_notifications_summary

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const (
	// notificationWait bounds how long a test waits for the service to deliver
	// the notification its fixture triggers.
	notificationWait     = 3 * time.Minute
	notificationInterval = 5 * time.Second
	notificationHookNode = "betterado_servicehook_subscription.hook"
)

// notificationFixtureConfig declares a subscription of a work item created in
// the shared fixture project, filtered by a tag only this test uses, and the
// work item that triggers it. The service then holds exactly one notification
// for the subscription, whatever else happens in the shared project.
func notificationFixtureConfig(projectID, name string) string {
	return fmt.Sprintf(`
resource "betterado_servicehook_subscription" "hook" {
  publisher_id       = "tfs"
  event_type         = "workitem.created"
  consumer_id        = "webHooks"
  consumer_action_id = "httpRequest"

  publisher_inputs = {
    projectId = %[1]q
    tag       = %[2]q
  }

  consumer_inputs = {
    url = "https://example.com/hooks/%[2]s"
  }
}

resource "betterado_workitem" "trigger" {
  title      = %[2]q
  project_id = %[1]q
  type       = "Issue"
  tags       = [%[2]q]

  depends_on = [betterado_servicehook_subscription.hook]
}
`, projectID, name)
}

// notificationsOnTheService reads the notifications of a subscription straight
// from the service.
func notificationsOnTheService(subscriptionID string) ([]servicehooks.Notification, error) {
	clients, err := getDirectClient()
	if err != nil {
		return nil, fmt.Errorf("build client: %w", err)
	}
	id, err := uuid.Parse(subscriptionID)
	if err != nil {
		return nil, fmt.Errorf("invalid subscription ID %q: %w", subscriptionID, err)
	}
	found, err := clients.ServiceHooksClient.GetNotifications(context.Background(), servicehooks.GetNotificationsArgs{SubscriptionId: &id})
	if err != nil {
		return nil, err
	}
	if found == nil {
		return nil, nil
	}
	return *found, nil
}

// checkNotificationDelivered waits, bounded, until the service holds a
// completed notification for the subscription in state, and captures the
// service's own answer as live evidence.
func checkNotificationDelivered(evidenceLabel string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		hook, ok := s.RootModule().Resources[notificationHookNode]
		if !ok {
			return fmt.Errorf("%s not found in state", notificationHookNode)
		}
		deadline := time.Now().Add(notificationWait)
		for {
			found, err := notificationsOnTheService(hook.Primary.ID)
			if err != nil {
				return fmt.Errorf("reading the notifications of subscription %s: %w", hook.Primary.ID, err)
			}
			for _, n := range found {
				if n.Status != nil && *n.Status == servicehooks.NotificationStatusValues.Completed {
					orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
					apiURL := fmt.Sprintf("%s/_apis/hooks/subscriptions/%s/notifications?api-version=7.1", orgURL, hook.Primary.ID)
					_ = testutils.CaptureLiveEvidence(evidenceLabel, apiURL, found)
					return nil
				}
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("no completed notification for subscription %s after %s (found %d)", hook.Primary.ID, notificationWait, len(found))
			}
			time.Sleep(notificationInterval)
		}
	}
}

// checkNotificationCountOnTheService compares the number of notifications a
// data source lists with what the service returns for the subscription.
func checkNotificationCountOnTheService(dataNode, attribute string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		hook, ok := s.RootModule().Resources[notificationHookNode]
		if !ok {
			return fmt.Errorf("%s not found in state", notificationHookNode)
		}
		ds, ok := s.RootModule().Resources[dataNode]
		if !ok {
			return fmt.Errorf("%s not found in state", dataNode)
		}
		found, err := notificationsOnTheService(hook.Primary.ID)
		if err != nil {
			return fmt.Errorf("reading the notifications of subscription %s: %w", hook.Primary.ID, err)
		}
		if got, want := ds.Primary.Attributes[attribute], fmt.Sprint(len(found)); got != want {
			return fmt.Errorf("%s.%s = %s, the service holds %s notifications", dataNode, attribute, got, want)
		}
		return nil
	}
}
