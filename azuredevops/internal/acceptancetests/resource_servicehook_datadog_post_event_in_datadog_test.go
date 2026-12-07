//go:build (all || resource_servicehook_datadog_post_event_in_datadog) && !exclude_resource_servicehook_datadog_post_event_in_datadog

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const datadogPostEventType = "betterado_servicehook_datadog_post_event_in_datadog"

// datadogTestKey returns a 32 character key of letters and digits derived from
// the fixture name. The service stores a subscription without calling Datadog,
// so a key that belongs to no account does.
func datadogTestKey(seed string, variant byte) string {
	key := fmt.Sprintf("%c%x", variant, seed)
	for len(key) < 32 {
		key += "0"
	}
	return key[:32]
}

func datadogPostEventConfig(projectID, apiKey, accountType, justification, status string) string {
	statusLine := ""
	if status != "" {
		statusLine = fmt.Sprintf("status       = %q", status)
	}
	return fmt.Sprintf(`
resource "betterado_servicehook_datadog_post_event_in_datadog" "test" {
  publisher_id = "tfs"
  event_type   = "workitem.created"
  %[5]s

  publisher_inputs = {
    projectId = %[1]q
  }

  api_key                = %[2]q
  account_type           = %[3]q
  business_justification = %[4]q
}
`, projectID, apiKey, accountType, justification, statusLine)
}

// TestAccServicehookDatadogPostEventInDatadog_basic covers create, read-back
// from the service, idempotency, an in-place update of every input and of the
// status, import, and destroy (servicehook-125).
func TestAccServicehookDatadogPostEventInDatadog_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	node := datadogPostEventType + ".test"
	keyA, keyB := datadogTestKey(name, 'a'), datadogTestKey(name, 'b')

	servicehookConsumerActionTest{
		resourceType: datadogPostEventType,
		node:         node,
		consumer:     "datadog",
		action:       "postEventInDatadog",
		eventType:    "workitem.created",
		evidence:     "acceptance-resource-servicehook-datadog-post-event-in-datadog",
		configA:      datadogPostEventConfig(projectID, keyA, "eu", "first "+name, ""),
		configB:      datadogPostEventConfig(projectID, keyB, "us5", "second "+name, "disabledByUser"),
		checksA: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "publisher_id", "tfs"),
			resource.TestCheckResourceAttr(node, "publisher_inputs.projectId", projectID),
			resource.TestCheckResourceAttr(node, "api_key", keyA),
			resource.TestCheckResourceAttr(node, "account_type", "eu"),
			resource.TestCheckResourceAttr(node, "business_justification", "first "+name),
		},
		checksB: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "api_key", keyB),
			resource.TestCheckResourceAttr(node, "account_type", "us5"),
			resource.TestCheckResourceAttr(node, "business_justification", "second "+name),
		},
		serviceA:     map[string]string{"accountType": "eu", "businessJustification": "first " + name},
		serviceB:     map[string]string{"accountType": "us5", "businessJustification": "second " + name},
		importKeys:   []string{"account_type"},
		importIgnore: []string{"api_key"},
	}.run(t)
}

// TestAccServicehookDatadogPostEventInDatadog_planValidation covers the
// plan-time rejection of what the service would reject.
func TestAccServicehookDatadogPostEventInDatadog_planValidation(t *testing.T) {
	config := func(key, account string) string {
		return fmt.Sprintf(`
resource "betterado_servicehook_datadog_post_event_in_datadog" "test" {
  publisher_id = "tfs"
  event_type   = "workitem.created"
  api_key      = %q
  account_type = %q
}
`, key, account)
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{Config: config("short", "eu"), PlanOnly: true, ExpectError: regexp.MustCompile(`(?s)api_key`)},
			{Config: config(datadogTestKey("x", 'a'), "mars"), PlanOnly: true, ExpectError: regexp.MustCompile(`(?s)account_type`)},
		},
	})
}
