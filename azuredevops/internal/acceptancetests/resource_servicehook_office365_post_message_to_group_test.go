//go:build (all || resource_servicehook_office365_post_message_to_group) && !exclude_resource_servicehook_office365_post_message_to_group

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const office365PostMessageToGroupType = "betterado_servicehook_office365_post_message_to_group"

func office365PostMessageToGroupConfig(projectID, url, justification, status string) string {
	statusLine := ""
	if status != "" {
		statusLine = fmt.Sprintf("status       = %q", status)
	}
	return fmt.Sprintf(`
resource "betterado_servicehook_office365_post_message_to_group" "test" {
  publisher_id = "tfs"
  event_type   = "git.push"
  %[4]s

  publisher_inputs = {
    projectId = %[1]q
  }

  office_connector_url   = %[2]q
  business_justification = %[3]q
}
`, projectID, url, justification, statusLine)
}

// TestAccServicehookOffice365PostMessageToGroup_basic covers create, read-back
// from the service, idempotency, an in-place update, import and destroy
// (servicehook-132). The service stores the subscription without calling
// Office 365, so the connector URL is a placeholder.
func TestAccServicehookOffice365PostMessageToGroup_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	node := office365PostMessageToGroupType + ".test"
	urlA := "https://outlook.office.com/webhook/" + name + "/a"
	urlB := "https://outlook.office.com/webhook/" + name + "/b"

	servicehookConsumerActionTest{
		resourceType: office365PostMessageToGroupType,
		node:         node,
		consumer:     "office365",
		action:       "postMessageToGroup",
		eventType:    "git.push",
		evidence:     "acceptance-resource-servicehook-office365-post-message-to-group",
		configA:      office365PostMessageToGroupConfig(projectID, urlA, "first "+name, ""),
		configB:      office365PostMessageToGroupConfig(projectID, urlB, "second "+name, "disabledByUser"),
		checksA: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "publisher_inputs.projectId", projectID),
			resource.TestCheckResourceAttr(node, "office_connector_url", urlA),
			resource.TestCheckResourceAttr(node, "business_justification", "first "+name),
		},
		checksB: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "office_connector_url", urlB),
			resource.TestCheckResourceAttr(node, "business_justification", "second "+name),
		},
		serviceA:   map[string]string{"officeConnectorUrl": urlA, "businessJustification": "first " + name},
		serviceB:   map[string]string{"officeConnectorUrl": urlB, "businessJustification": "second " + name},
		importKeys: []string{"office_connector_url"},
	}.run(t)
}

// TestAccServicehookOffice365PostMessageToGroup_planValidation covers the
// plan-time rejection of a URL without a scheme and of a missing URL.
func TestAccServicehookOffice365PostMessageToGroup_planValidation(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
resource "betterado_servicehook_office365_post_message_to_group" "test" {
  publisher_id         = "tfs"
  event_type           = "git.push"
  office_connector_url = "outlook.office.com/webhook/x"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)absolute http or https URL`),
			},
			{
				Config: `
resource "betterado_servicehook_office365_post_message_to_group" "test" {
  publisher_id = "tfs"
  event_type   = "git.push"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)"office_connector_url" is required`),
			},
		},
	})
}
