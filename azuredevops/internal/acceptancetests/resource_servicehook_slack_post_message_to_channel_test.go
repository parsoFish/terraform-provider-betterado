//go:build (all || resource_servicehook_slack_post_message_to_channel) && !exclude_resource_servicehook_slack_post_message_to_channel

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const slackPostMessageToChannelType = "betterado_servicehook_slack_post_message_to_channel"

func slackPostMessageToChannelConfig(projectID, url, justification, status string) string {
	statusLine := ""
	if status != "" {
		statusLine = fmt.Sprintf("status       = %q", status)
	}
	return fmt.Sprintf(`
resource "betterado_servicehook_slack_post_message_to_channel" "test" {
  publisher_id = "tfs"
  event_type   = "git.push"
  %[4]s

  publisher_inputs = {
    projectId = %[1]q
  }

  url                    = %[2]q
  business_justification = %[3]q
}
`, projectID, url, justification, statusLine)
}

// TestAccServicehookSlackPostMessageToChannel_basic covers create, read-back
// from the service, idempotency, an in-place update, import and destroy
// (servicehook-133). The service stores the subscription without calling Slack,
// so the webhook URL is a placeholder.
func TestAccServicehookSlackPostMessageToChannel_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	node := slackPostMessageToChannelType + ".test"
	urlA := "https://hooks.slack.com/services/" + name + "/a"
	urlB := "https://hooks.slack.com/services/" + name + "/b"

	servicehookConsumerActionTest{
		resourceType: slackPostMessageToChannelType,
		node:         node,
		consumer:     "slack",
		action:       "postMessageToChannel",
		eventType:    "git.push",
		evidence:     "acceptance-resource-servicehook-slack-post-message-to-channel",
		configA:      slackPostMessageToChannelConfig(projectID, urlA, "first "+name, ""),
		configB:      slackPostMessageToChannelConfig(projectID, urlB, "second "+name, "disabledByUser"),
		checksA: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "publisher_inputs.projectId", projectID),
			resource.TestCheckResourceAttr(node, "url", urlA),
			resource.TestCheckResourceAttr(node, "business_justification", "first "+name),
		},
		checksB: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "url", urlB),
			resource.TestCheckResourceAttr(node, "business_justification", "second "+name),
		},
		serviceA:   map[string]string{"url": urlA, "businessJustification": "first " + name},
		serviceB:   map[string]string{"url": urlB, "businessJustification": "second " + name},
		importKeys: []string{"url"},
		// The service describes the Slack action with nothing.
		noActionDescription: true,
	}.run(t)
}

// TestAccServicehookSlackPostMessageToChannel_planValidation covers the
// plan-time rejection of a URL without a scheme and of a missing URL.
func TestAccServicehookSlackPostMessageToChannel_planValidation(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
resource "betterado_servicehook_slack_post_message_to_channel" "test" {
  publisher_id = "tfs"
  event_type   = "git.push"
  url          = "hooks.slack.com/services/x"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)absolute http or https URL`),
			},
			{
				Config: `
resource "betterado_servicehook_slack_post_message_to_channel" "test" {
  publisher_id = "tfs"
  event_type   = "git.push"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)"url" is required`),
			},
		},
	})
}
