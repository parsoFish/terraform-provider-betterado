//go:build (all || data_servicehook_subscriptions) && !exclude_data_servicehook_subscriptions

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// captureSubscriptionsEvidence stores the service's own listing as live evidence.
func captureSubscriptionsEvidence() resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return nil //nolint:nilerr // evidence is best effort
		}
		publisher := "tfs"
		listed, err := clients.ServiceHooksClient.ListSubscriptions(context.Background(), servicehooks.ListSubscriptionsArgs{PublisherId: &publisher})
		if err == nil && listed != nil {
			apiURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/") + "/_apis/hooks/subscriptions?publisherId=tfs&api-version=7.1"
			_ = testutils.CaptureLiveEvidence("acceptance-data-servicehook-subscriptions", apiURL, listed)
		}
		return nil
	}
}

// TestAccServicehookSubscriptionsDataSource_basic lists the subscriptions two
// Slack subscriptions made, narrowing the listing by publisher, event type,
// consumer, action, status and inputs, and compares what it returns with the
// resources that created them (servicehook-003).
func TestAccServicehookSubscriptionsDataSource_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	urlA := "https://hooks.slack.com/services/" + name + "/a"
	urlB := "https://hooks.slack.com/services/" + name + "/b"

	config := fmt.Sprintf(`
resource "betterado_servicehook_slack_post_message_to_channel" "a" {
  publisher_id = "tfs"
  event_type   = "git.push"

  publisher_inputs = {
    projectId = %[1]q
  }

  url                    = %[2]q
  business_justification = "first"
}

resource "betterado_servicehook_slack_post_message_to_channel" "b" {
  publisher_id = "tfs"
  event_type   = "workitem.created"

  publisher_inputs = {
    projectId = %[1]q
  }

  url = %[3]q
}

data "betterado_servicehook_subscriptions" "by_url" {
  publisher_id       = "tfs"
  consumer_id        = "slack"
  consumer_action_id = "postMessageToChannel"
  consumer_inputs = {
    url = betterado_servicehook_slack_post_message_to_channel.a.url
  }
}

data "betterado_servicehook_subscriptions" "by_event" {
  event_type = "workitem.created"
  status     = "enabled"
  publisher_inputs = {
    projectId = %[1]q
  }
  consumer_inputs = {
    url = betterado_servicehook_slack_post_message_to_channel.b.url
  }
}

data "betterado_servicehook_subscriptions" "none" {
  depends_on = [betterado_servicehook_slack_post_message_to_channel.a]

  consumer_id = "slack"
  consumer_inputs = {
    url = "https://hooks.slack.com/services/%[4]s/none"
  }
}
`, projectID, urlA, urlB, name)

	typeName := "betterado_servicehook_slack_post_message_to_channel"
	resA, resB := typeName+".a", typeName+".b"
	byURL := "data.betterado_servicehook_subscriptions.by_url"
	byEvent := "data.betterado_servicehook_subscriptions.by_event"
	none := "data.betterado_servicehook_subscriptions.none"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookConsumerActionDestroyed(typeName),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(byURL, "id"),
					resource.TestCheckResourceAttr(byURL, "subscriptions.#", "1"),
					resource.TestCheckResourceAttrPair(byURL, "subscriptions.0.id", resA, "id"),
					resource.TestCheckResourceAttr(byURL, "subscriptions.0.publisher_id", "tfs"),
					resource.TestCheckResourceAttr(byURL, "subscriptions.0.event_type", "git.push"),
					resource.TestCheckResourceAttr(byURL, "subscriptions.0.consumer_id", "slack"),
					resource.TestCheckResourceAttr(byURL, "subscriptions.0.consumer_action_id", "postMessageToChannel"),
					resource.TestCheckResourceAttr(byURL, "subscriptions.0.publisher_inputs.projectId", projectID),
					resource.TestCheckResourceAttr(byURL, "subscriptions.0.consumer_inputs.url", urlA),
					resource.TestCheckResourceAttr(byURL, "subscriptions.0.consumer_inputs.businessJustification", "first"),
					resource.TestCheckResourceAttr(byURL, "subscriptions.0.status", "enabled"),
					resource.TestCheckResourceAttrPair(byURL, "subscriptions.0.event_description", resA, "event_description"),
					resource.TestCheckResourceAttrPair(byURL, "subscriptions.0.action_description", resA, "action_description"),
					resource.TestCheckResourceAttrPair(byURL, "subscriptions.0.resource_version", resA, "resource_version"),
					resource.TestCheckResourceAttr(byEvent, "subscriptions.#", "1"),
					resource.TestCheckResourceAttrPair(byEvent, "subscriptions.0.id", resB, "id"),
					resource.TestCheckResourceAttr(byEvent, "subscriptions.0.event_type", "workitem.created"),
					resource.TestCheckResourceAttr(none, "subscriptions.#", "0"),
					checkServicehookConsumerActionOnService(resA, "slack", "postMessageToChannel", "git.push", servicehooks.SubscriptionStatusValues.Enabled, map[string]string{"url": urlA}),
					captureSubscriptionsEvidence(),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}
