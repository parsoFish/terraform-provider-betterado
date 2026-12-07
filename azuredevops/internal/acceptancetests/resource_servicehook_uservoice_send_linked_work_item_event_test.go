//go:build (all || resource_servicehook_uservoice_send_linked_work_item_event) && !exclude_resource_servicehook_uservoice_send_linked_work_item_event

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const uservoiceSendLinkedWorkItemEventType = "betterado_servicehook_uservoice_send_linked_work_item_event"

func uservoiceSendLinkedWorkItemEventConfig(projectID, eventType, url, token, justification, status string) string {
	statusLine := ""
	if status != "" {
		statusLine = fmt.Sprintf("status       = %q", status)
	}
	return fmt.Sprintf(`
resource "betterado_servicehook_uservoice_send_linked_work_item_event" "test" {
  publisher_id = "tfs"
  event_type   = %[2]q
  %[6]s

  publisher_inputs = {
    projectId = %[1]q
  }

  url                    = %[3]q
  auth_token             = %[4]q
  business_justification = %[5]q
}
`, projectID, eventType, url, token, justification, statusLine)
}

// testAccServicehookUservoiceSendLinkedWorkItemEvent runs the lifecycle of the
// UserVoice action for one of its two event types: create, read-back from the
// service, idempotency, an in-place update including the secret token, import,
// and destroy. The service stores the subscription without calling UserVoice,
// so placeholder values run live.
func testAccServicehookUservoiceSendLinkedWorkItemEvent(t *testing.T, eventType string) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	node := uservoiceSendLinkedWorkItemEventType + ".test"
	urlA := "https://a-" + name + ".example.com/hook"
	urlB := "https://b-" + name + ".example.com/hook"

	servicehookConsumerActionTest{
		resourceType: uservoiceSendLinkedWorkItemEventType,
		node:         node,
		consumer:     "userVoice",
		action:       "sendLinkedWorkItemEvent",
		eventType:    eventType,
		evidence:     "acceptance-resource-servicehook-uservoice-send-linked-work-item-event",
		configA:      uservoiceSendLinkedWorkItemEventConfig(projectID, eventType, urlA, "token-a-"+name, "first "+name, ""),
		configB:      uservoiceSendLinkedWorkItemEventConfig(projectID, eventType, urlB, "token-b-"+name, "second "+name, "disabledByUser"),
		checksA: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "publisher_inputs.projectId", projectID),
			resource.TestCheckResourceAttr(node, "url", urlA),
			resource.TestCheckResourceAttr(node, "auth_token", "token-a-"+name),
			resource.TestCheckResourceAttr(node, "business_justification", "first "+name),
		},
		checksB: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "url", urlB),
			resource.TestCheckResourceAttr(node, "auth_token", "token-b-"+name),
			resource.TestCheckResourceAttr(node, "business_justification", "second "+name),
		},
		serviceA:     map[string]string{"url": urlA, "businessJustification": "first " + name},
		serviceB:     map[string]string{"url": urlB, "businessJustification": "second " + name},
		importKeys:   []string{"url"},
		importIgnore: []string{"auth_token"},
	}.run(t)
}

// TestAccServicehookUservoiceSendLinkedWorkItemEvent_workItemCreated covers
// the lifecycle for workitem.created (servicehook-137).
func TestAccServicehookUservoiceSendLinkedWorkItemEvent_workItemCreated(t *testing.T) {
	testAccServicehookUservoiceSendLinkedWorkItemEvent(t, "workitem.created")
}

// TestAccServicehookUservoiceSendLinkedWorkItemEvent_workItemUpdated covers
// the lifecycle for workitem.updated.
func TestAccServicehookUservoiceSendLinkedWorkItemEvent_workItemUpdated(t *testing.T) {
	testAccServicehookUservoiceSendLinkedWorkItemEvent(t, "workitem.updated")
}

// TestAccServicehookUservoiceSendLinkedWorkItemEvent_planValidation covers the
// plan-time rejection of an event type the action does not support and of a
// URL that is not absolute.
func TestAccServicehookUservoiceSendLinkedWorkItemEvent_planValidation(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
resource "betterado_servicehook_uservoice_send_linked_work_item_event" "test" {
  publisher_id = "tfs"
  event_type   = "workitem.deleted"
  url          = "https://example.com"
  auth_token   = "t"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)event_type.*workitem\.created`),
			},
			{
				Config: `
resource "betterado_servicehook_uservoice_send_linked_work_item_event" "test" {
  publisher_id = "tfs"
  event_type   = "workitem.created"
  url          = "example.com/hook"
  auth_token   = "t"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)url.*absolute http or https URL`),
			},
		},
	})
}
