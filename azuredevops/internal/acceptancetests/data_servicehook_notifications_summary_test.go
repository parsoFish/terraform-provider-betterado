//go:build (all || data_servicehook_notifications_summary) && !exclude_data_servicehook_notifications_summary

package acceptancetests

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccServicehookNotificationsSummaryDataSource_basic runs the notifications
// query for a subscription whose work item event the test triggers: the summary
// counts the one delivery by result and lists the notification, with and
// without include_details (servicehook-150).
func TestAccServicehookNotificationsSummaryDataSource_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()

	release := webhookSpec("release", "rm", "ms.vss-release.release-created-event", "https://example.com/hooks/"+name+"/release", nil)
	config := notificationFixtureConfig(projectID, name) + subscriptionConfig(release)
	withData := config + `
data "betterado_servicehook_notifications_summary" "counts" {
  subscription_ids = [betterado_servicehook_subscription.hook.id]
}

data "betterado_servicehook_notifications_summary" "detailed" {
  subscription_ids = [betterado_servicehook_subscription.hook.id]
  publisher_id     = "tfs"
  include_details  = true
}

data "betterado_servicehook_notifications_summary" "both" {
  subscription_ids = [
    betterado_servicehook_subscription.hook.id,
    betterado_servicehook_subscription.release.id,
  ]
}

data "betterado_servicehook_notifications_summary" "none" {
  subscription_ids = [betterado_servicehook_subscription.hook.id]
  result_type      = "pending"
  include_details  = true
}
`
	counts := "data.betterado_servicehook_notifications_summary.counts"
	detailed := "data.betterado_servicehook_notifications_summary.detailed"
	both := "data.betterado_servicehook_notifications_summary.both"
	none := "data.betterado_servicehook_notifications_summary.none"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookSubscriptionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  checkNotificationDelivered("acceptance-data-servicehook-notifications-summary"),
			},
			{
				Config: withData,
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr(counts, "id", regexp.MustCompile(`^servicehook-notifications-summary-[0-9a-f]+$`)),
					resource.TestCheckResourceAttr(counts, "summary.#", "1"),
					resource.TestCheckResourceAttrPair(counts, "summary.0.subscription_id", notificationHookNode, "id"),
					resource.TestCheckResourceAttr(counts, "summary.0.results.#", "1"),
					resource.TestMatchResourceAttr(counts, "summary.0.results.0.result", regexp.MustCompile(`^(succeeded|failed|filtered)$`)),
					resource.TestCheckResourceAttr(counts, "summary.0.results.0.notification_count", "1"),
					resource.TestCheckResourceAttr(counts, "notifications.#", "1"),
					resource.TestCheckResourceAttr(counts, "notifications.0.status", "completed"),

					resource.TestCheckResourceAttr(detailed, "notifications.#", "1"),
					resource.TestCheckResourceAttrPair(detailed, "notifications.0.subscription_id", notificationHookNode, "id"),
					resource.TestCheckResourceAttr(detailed, "notifications.0.status", "completed"),
					resource.TestCheckResourceAttr(detailed, "summary.#", "1"),

					// The release subscription has no notification yet and the service
					// answers for the other subscription once, however many hosts are asked.
					resource.TestCheckResourceAttr(both, "summary.#", "1"),
					resource.TestCheckResourceAttrPair(both, "summary.0.subscription_id", notificationHookNode, "id"),

					resource.TestCheckResourceAttr(none, "notifications.#", "0"),
				),
			},
			{Config: withData, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccServicehookNotificationsSummaryDataSource_planValidation covers the
// plan-time rejection of a malformed subscription id, an unknown result and a
// timestamp that is not RFC 3339.
func TestAccServicehookNotificationsSummaryDataSource_planValidation(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_servicehook_notifications_summary" "bad" {
  subscription_ids = ["not-a-uuid"]
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`"not-a-uuid"\s+given\s+for\s+"subscription_ids"\s+is\s+not\s+a\s+UUID`),
			},
			{
				Config: `
data "betterado_servicehook_notifications_summary" "bad" {
  result_type = "nonsense"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)result_type`),
			},
			{
				Config: `
data "betterado_servicehook_notifications_summary" "bad" {
  min_created_date = "yesterday"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)RFC 3339`),
			},
		},
	})
}
