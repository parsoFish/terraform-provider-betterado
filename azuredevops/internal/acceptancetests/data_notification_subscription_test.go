//go:build (all || (data_notification_subscription && resource_notification_subscription)) && !exclude_data_notification_subscription

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// notificationSubscriptionDataAccMissingID is a subscription id the service has never issued.
const notificationSubscriptionDataAccMissingID = "999999999"

// TestAccNotificationSubscriptionDataSource_basic reads a subscription through the data source, with
// and without query flags, and compares every value with the resource and the REST read-back. A
// subscription that does not exist is an error, not an empty result.
func TestAccNotificationSubscriptionDataSource_basic(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping live acceptance test")
	}
	email, subscriberID := resolveNotificationSubscriberDirect(t)
	tfNode := "betterado_notification_subscription.test"
	dsNode := "data.betterado_notification_subscription.by_id"

	args := notificationSubscriptionFilterAccArgs{
		SubscriberID: subscriberID, SubscriptionType: "ms.vss-work.workitem-changed-event", ChannelType: "EmailHtml",
		Description: "betterado data source", WithDataSource: true,
		Extra: fmt.Sprintf("channel_address = %q\nfilter_criteria = \"{\\\"clauses\\\":[{\\\"fieldName\\\":\\\"System.WorkItemType\\\",\\\"value\\\":\\\"Bug\\\"}]}\"", email),
	}
	missing := notificationSubscriptionDataAccMissingConfig(args)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkNotificationSubscriptionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclNotificationSubscriptionFilter(args),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dsNode, "id", tfNode, "id"),
					resource.TestCheckResourceAttrPair(dsNode, "subscription_type", tfNode, "subscription_type"),
					resource.TestCheckResourceAttrPair(dsNode, "subscriber_id", tfNode, "subscriber_id"),
					resource.TestCheckResourceAttrPair(dsNode, "project_id", tfNode, "project_id"),
					resource.TestCheckResourceAttrPair(dsNode, "channel_type", tfNode, "channel_type"),
					resource.TestCheckResourceAttrPair(dsNode, "channel_address", tfNode, "channel_address"),
					resource.TestCheckResourceAttr(dsNode, "channel_address", email),
					resource.TestCheckResourceAttrPair(dsNode, "filter_type", tfNode, "filter_type"),
					// the resource keeps the configured spelling; the data source reports the service's own
					resource.TestCheckResourceAttr(dsNode, "filter_criteria",
						`{"clauses":[{"logicalOperator":"","fieldName":"System.WorkItemType","operator":"=","value":"Bug","index":1}],"groups":[],"maxGroupLevel":0}`),
					resource.TestCheckResourceAttr(dsNode, "filter_clause.#", "1"),
					resource.TestCheckResourceAttr(dsNode, "filter_clause.0.value", "Bug"),
					resource.TestCheckResourceAttr(dsNode, "query_flags.#", "1"),
					resource.TestCheckResourceAttrPair(dsNode, "status", tfNode, "status"),
					resource.TestCheckResourceAttrPair(dsNode, "flags", tfNode, "flags"),
					resource.TestCheckResourceAttrPair(dsNode, "permissions", tfNode, "permissions"),
					resource.TestCheckResourceAttrPair(dsNode, "modified_date", tfNode, "modified_date"),
					resource.TestCheckResourceAttrPair(dsNode, "subscriber_display_name", tfNode, "subscriber_display_name"),
					resource.TestCheckResourceAttrPair(dsNode, "last_modified_by_id", tfNode, "last_modified_by_id"),
					checkNotificationSubscriptionAPI(tfNode, func(sub *notificationapi.NotificationSubscription) error {
						if sub.Channel == nil || sub.Channel.Address == nil || sub.Filter == nil || sub.Filter.Criteria == nil {
							return fmt.Errorf("the REST read-back carries no channel address or criteria: %+v", sub)
						}
						return nil
					}),
				),
			},
			{
				Config:      missing,
				ExpectError: regexp.MustCompile(`(?s)Notification subscription not found.*` + notificationSubscriptionDataAccMissingID),
			},
		},
	})
}

// notificationSubscriptionDataAccMissingConfig keeps the subscription of args and adds a data source
// that looks up a subscription id that does not exist.
func notificationSubscriptionDataAccMissingConfig(args notificationSubscriptionFilterAccArgs) string {
	args.WithDataSource = false
	return hclNotificationSubscriptionFilter(args) + fmt.Sprintf(`
data "betterado_notification_subscription" "missing" {
  id = %q
}
`, notificationSubscriptionDataAccMissingID)
}
