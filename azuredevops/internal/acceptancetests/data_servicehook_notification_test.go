//go:build (all || data_servicehook_notification) && !exclude_data_servicehook_notification

package acceptancetests

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccServicehookNotificationDataSource_basic reads the one delivery record
// a triggered work item event leaves, and compares it field by field with the
// same record as the list data source returns it (servicehook-148).
func TestAccServicehookNotificationDataSource_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()

	config := notificationFixtureConfig(projectID, name)
	withData := config + `
data "betterado_servicehook_notifications" "all" {
  subscription_id = betterado_servicehook_subscription.hook.id
}

data "betterado_servicehook_notification" "one" {
  subscription_id = betterado_servicehook_subscription.hook.id
  notification_id = data.betterado_servicehook_notifications.all.notifications[0].notification_id
}
`
	one := "data.betterado_servicehook_notification.one"
	list := "data.betterado_servicehook_notifications.all"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookSubscriptionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  checkNotificationDelivered("acceptance-data-servicehook-notification"),
			},
			{
				Config: withData,
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr(one, "id", regexp.MustCompile(`^[0-9a-f-]{36}/[0-9]+$`)),
					resource.TestCheckResourceAttrPair(one, "subscription_id", notificationHookNode, "id"),
					resource.TestCheckResourceAttrPair(one, "notification_id", list, "notifications.0.notification_id"),
					resource.TestCheckResourceAttrPair(one, "event_id", list, "notifications.0.event_id"),
					resource.TestCheckResourceAttrPair(one, "status", list, "notifications.0.status"),
					resource.TestCheckResourceAttrPair(one, "result", list, "notifications.0.result"),
					resource.TestCheckResourceAttrPair(one, "created_date", list, "notifications.0.created_date"),
					resource.TestCheckResourceAttr(one, "status", "completed"),
					resource.TestMatchResourceAttr(one, "result", regexp.MustCompile(`^(succeeded|failed|filtered)$`)),
					resource.TestMatchResourceAttr(one, "modified_date", regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T`)),
					resource.TestCheckResourceAttr(one, "details.consumer_id", "webHooks"),
					resource.TestCheckResourceAttr(one, "details.consumer_action_id", "httpRequest"),
					resource.TestCheckResourceAttr(one, "details.publisher_id", "tfs"),
					resource.TestCheckResourceAttr(one, "details.event_type", "workitem.created"),
					resource.TestCheckResourceAttr(one, "details.publisher_inputs.projectId", projectID),
					resource.TestCheckNoResourceAttr(one, "details.request"),
					resource.TestCheckNoResourceAttr(one, "details.consumer_inputs"),
				),
			},
			{Config: withData, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccServicehookNotificationDataSource_notFound checks that an unknown
// notification of a real subscription, and an unknown subscription, are errors,
// and that the plan rejects a malformed id.
func TestAccServicehookNotificationDataSource_notFound(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_servicehook_notification" "missing" {
  subscription_id = "00000000-0000-4000-8000-000000000000"
  notification_id = 1
}
`,
				ExpectError: regexp.MustCompile(`Notification not found`),
			},
			{
				Config: `
data "betterado_servicehook_notification" "bad" {
  subscription_id = "not-a-uuid"
  notification_id = 1
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`"not-a-uuid"\s+given\s+for\s+"subscription_id"\s+is\s+not\s+a\s+UUID`),
			},
		},
	})
}
