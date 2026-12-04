//go:build (all || data_servicehook_subscription) && !exclude_data_servicehook_subscription

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccServicehookSubscriptionDataSource_basic reads two subscriptions by id,
// one served by the organisation host and one by the release host, and compares
// every attribute with the resource that created it.
func TestAccServicehookSubscriptionDataSource_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	hook := testutils.GenerateResourceName()

	org := webhookSpec("org", "tfs", "git.push", "https://example.com/"+hook+"/org",
		map[string]string{"projectId": projectID, "branch": "refs/heads/main"})
	org.consumerInputs["resourceDetailsToSend"] = "minimal"
	release := webhookSpec("release", "rm", "ms.vss-release.release-created-event", "https://example.com/"+hook+"/release", nil)

	config := subscriptionConfig(org, release) + `
data "betterado_servicehook_subscription" "org" {
  id = betterado_servicehook_subscription.org.id
}

data "betterado_servicehook_subscription" "release" {
  id = betterado_servicehook_subscription.release.id
}
`
	dsOrg := "data.betterado_servicehook_subscription.org"
	dsRelease := "data.betterado_servicehook_subscription.release"
	resOrg := subscriptionType + ".org"
	resRelease := subscriptionType + ".release"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookSubscriptionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dsOrg, "id", resOrg, "id"),
					resource.TestCheckResourceAttr(dsOrg, "publisher_id", "tfs"),
					resource.TestCheckResourceAttr(dsOrg, "event_type", "git.push"),
					resource.TestCheckResourceAttr(dsOrg, "consumer_id", "webHooks"),
					resource.TestCheckResourceAttr(dsOrg, "consumer_action_id", "httpRequest"),
					resource.TestCheckResourceAttr(dsOrg, "publisher_inputs.projectId", projectID),
					resource.TestCheckResourceAttr(dsOrg, "publisher_inputs.branch", "refs/heads/main"),
					resource.TestCheckResourceAttr(dsOrg, "consumer_inputs.url", "https://example.com/"+hook+"/org"),
					resource.TestCheckResourceAttr(dsOrg, "consumer_inputs.resourceDetailsToSend", "minimal"),
					resource.TestCheckResourceAttr(dsOrg, "status", "enabled"),
					resource.TestCheckResourceAttrPair(dsOrg, "event_description", resOrg, "event_description"),
					resource.TestCheckResourceAttrPair(dsOrg, "action_description", resOrg, "action_description"),
					resource.TestCheckResourceAttrPair(dsRelease, "id", resRelease, "id"),
					resource.TestCheckResourceAttr(dsRelease, "publisher_id", "rm"),
					resource.TestCheckResourceAttr(dsRelease, "event_type", "ms.vss-release.release-created-event"),
					resource.TestCheckResourceAttr(dsRelease, "consumer_inputs.url", "https://example.com/"+hook+"/release"),
					resource.TestCheckResourceAttr(dsRelease, "status", "enabled"),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccServicehookSubscriptionDataSource_notFound checks that an unknown
// subscription id is an error, not an empty result.
func TestAccServicehookSubscriptionDataSource_notFound(t *testing.T) {
	missing := "00000000-0000-4000-8000-000000000000"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      fmt.Sprintf("data \"betterado_servicehook_subscription\" \"missing\" {\n  id = %q\n}\n", missing),
				ExpectError: regexp.MustCompile(`Subscription not found`),
			},
		},
	})
}
