//go:build (all || data_servicehook_notifications) && !exclude_data_servicehook_notifications

package acceptancetests

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccServicehookNotificationsDataSource_basic lists the delivery history of
// a subscription whose work item event the test triggers, and compares it with
// the service (servicehook-149). Filters that match nothing return an empty list.
func TestAccServicehookNotificationsDataSource_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()

	config := notificationFixtureConfig(projectID, name)
	withData := config + `
data "betterado_servicehook_notifications" "all" {
  subscription_id = betterado_servicehook_subscription.hook.id
}

data "betterado_servicehook_notifications" "completed" {
  subscription_id = betterado_servicehook_subscription.hook.id
  status          = "completed"
  max_results     = 1
}

data "betterado_servicehook_notifications" "queued" {
  subscription_id = betterado_servicehook_subscription.hook.id
  status          = "queued"
}
`
	all := "data.betterado_servicehook_notifications.all"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookSubscriptionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  checkNotificationDelivered("acceptance-data-servicehook-notifications"),
			},
			{
				Config: withData,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(all, "id", notificationHookNode, "id"),
					resource.TestCheckResourceAttr(all, "notifications.#", "1"),
					checkNotificationCountOnTheService(all, "notifications.#"),
					resource.TestCheckResourceAttr(all, "notifications.0.status", "completed"),
					resource.TestCheckResourceAttrPair(all, "notifications.0.subscription_id", notificationHookNode, "id"),
					resource.TestMatchResourceAttr(all, "notifications.0.result", regexp.MustCompile(`^(succeeded|failed|filtered)$`)),
					resource.TestMatchResourceAttr(all, "notifications.0.notification_id", regexp.MustCompile(`^[0-9]+$`)),
					resource.TestMatchResourceAttr(all, "notifications.0.created_date", regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T`)),
					resource.TestCheckResourceAttrSet(all, "notifications.0.event_id"),
					resource.TestCheckResourceAttr("data.betterado_servicehook_notifications.completed", "notifications.#", "1"),
					resource.TestCheckResourceAttr("data.betterado_servicehook_notifications.queued", "notifications.#", "0"),
				),
			},
			{Config: withData, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccServicehookNotificationsDataSource_releaseHost reads the history of a
// subscription served by the release host: the organisation host answers 404,
// so the data source must ask the release host and return an empty history.
func TestAccServicehookNotificationsDataSource_releaseHost(t *testing.T) {
	SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	hook := webhookSpec("hook", "rm", "ms.vss-release.release-created-event", "https://example.com/"+name+"/release", nil)
	config := subscriptionConfig(hook) + `
data "betterado_servicehook_notifications" "release" {
  subscription_id = betterado_servicehook_subscription.hook.id
}
`
	ds := "data.betterado_servicehook_notifications.release"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookSubscriptionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(ds, "id", notificationHookNode, "id"),
					resource.TestCheckResourceAttr(ds, "notifications.#", "0"),
				),
			},
		},
	})
}

// TestAccServicehookNotificationsDataSource_notFound checks that an unknown
// subscription is an error on both hosts, not an empty history, and that the
// plan rejects a malformed id and an unknown filter value.
func TestAccServicehookNotificationsDataSource_notFound(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_servicehook_notifications" "missing" {
  subscription_id = "00000000-0000-4000-8000-000000000000"
}
`,
				ExpectError: regexp.MustCompile(`Subscription not found`),
			},
			{
				Config: `
data "betterado_servicehook_notifications" "bad" {
  subscription_id = "not-a-uuid"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`"not-a-uuid"\s+given\s+for\s+"subscription_id"\s+is\s+not\s+a\s+UUID`),
			},
			{
				Config: `
data "betterado_servicehook_notifications" "bad" {
  subscription_id = "00000000-0000-4000-8000-000000000000"
  status          = "nonsense"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)status`),
			},
		},
	})
}
