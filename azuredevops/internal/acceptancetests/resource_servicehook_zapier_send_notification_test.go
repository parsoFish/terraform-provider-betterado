//go:build (all || resource_servicehook_zapier_send_notification) && !exclude_resource_servicehook_zapier_send_notification

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const zapierSendNotificationType = "betterado_servicehook_zapier_send_notification"

func zapierSendNotificationConfig(projectID, eventType, url, justification, status string) string {
	statusLine := ""
	if status != "" {
		statusLine = fmt.Sprintf("status       = %q", status)
	}
	return fmt.Sprintf(`
resource "betterado_servicehook_zapier_send_notification" "test" {
  publisher_id = "tfs"
  event_type   = %[2]q
  %[5]s

  publisher_inputs = {
    projectId = %[1]q
  }

  url                    = %[3]q
  business_justification = %[4]q
}
`, projectID, eventType, url, justification, statusLine)
}

// TestAccServicehookZapierSendNotification_basic covers create, read-back from
// the service, idempotency, an in-place update, import and destroy
// (servicehook-143). The service stores the subscription without calling
// Zapier, so a placeholder URL runs live.
func TestAccServicehookZapierSendNotification_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	node := zapierSendNotificationType + ".test"
	urlA := "https://hooks.zapier.com/hooks/standard/" + name + "/a/"
	urlB := "https://hooks.zapier.com/hooks/standard/" + name + "/b/"

	servicehookConsumerActionTest{
		resourceType: zapierSendNotificationType,
		node:         node,
		consumer:     "zapier",
		action:       "sendNotification",
		eventType:    "workitem.updated",
		evidence:     "acceptance-resource-servicehook-zapier-send-notification",
		configA:      zapierSendNotificationConfig(projectID, "workitem.updated", urlA, "first "+name, ""),
		configB:      zapierSendNotificationConfig(projectID, "workitem.updated", urlB, "second "+name, "disabledByUser"),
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
	}.run(t)
}

// TestAccServicehookZapierSendNotification_planValidation covers the plan-time
// rejection of a URL that is not absolute.
func TestAccServicehookZapierSendNotification_planValidation(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{{
			Config: `
resource "betterado_servicehook_zapier_send_notification" "test" {
  publisher_id = "tfs"
  event_type   = "git.push"
  url          = "hooks.zapier.com/abc"
}
`,
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`(?s)url.*absolute http or https URL`),
		}},
	})
}
