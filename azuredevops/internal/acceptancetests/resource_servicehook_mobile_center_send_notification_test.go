//go:build (all || resource_servicehook_mobile_center_send_notification) && !exclude_resource_servicehook_mobile_center_send_notification

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const mobileCenterSendNotificationType = "betterado_servicehook_mobile_center_send_notification"

func mobileCenterSendNotificationConfig(projectID, url, justification, status string) string {
	statusLine := ""
	if status != "" {
		statusLine = fmt.Sprintf("status       = %q", status)
	}
	return fmt.Sprintf(`
resource "betterado_servicehook_mobile_center_send_notification" "test" {
  publisher_id = "tfs"
  event_type   = "workitem.updated"
  %[4]s

  publisher_inputs = {
    projectId = %[1]q
  }

  url                    = %[2]q
  business_justification = %[3]q
}
`, projectID, url, justification, statusLine)
}

// TestAccServicehookMobileCenterSendNotification_basic covers create, read-back
// from the service, idempotency, an in-place update, import, and destroy
// (servicehook-129).
func TestAccServicehookMobileCenterSendNotification_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	node := mobileCenterSendNotificationType + ".test"
	urlA := "https://appcenter.example.com/hooks/" + name
	urlB := "https://appcenter.example.com/hooks/" + name + "-b"

	servicehookConsumerActionTest{
		resourceType: mobileCenterSendNotificationType,
		node:         node,
		consumer:     "mobileCenter",
		action:       "sendNotification",
		eventType:    "workitem.updated",
		evidence:     "acceptance-resource-servicehook-mobile-center-send-notification",
		configA:      mobileCenterSendNotificationConfig(projectID, urlA, "first "+name, ""),
		configB:      mobileCenterSendNotificationConfig(projectID, urlB, "second "+name, "disabledByUser"),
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

// TestAccServicehookMobileCenterSendNotification_planValidation covers the
// plan-time rejection of an event type the action does not support.
func TestAccServicehookMobileCenterSendNotification_planValidation(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{{
			Config: `
resource "betterado_servicehook_mobile_center_send_notification" "test" {
  publisher_id = "tfs"
  event_type   = "git.push"
  url          = "https://appcenter.example.com/hooks/x"
}
`,
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`(?s)event_type`),
		}},
	})
}
