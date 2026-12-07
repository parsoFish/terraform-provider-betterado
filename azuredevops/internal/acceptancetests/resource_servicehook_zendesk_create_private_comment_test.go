//go:build (all || resource_servicehook_zendesk_create_private_comment) && !exclude_resource_servicehook_zendesk_create_private_comment

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const zendeskCreatePrivateCommentType = "betterado_servicehook_zendesk_create_private_comment"

func zendeskCreatePrivateCommentConfig(projectID, account, user, token, justification, status string) string {
	statusLine := ""
	if status != "" {
		statusLine = fmt.Sprintf("status       = %q", status)
	}
	return fmt.Sprintf(`
resource "betterado_servicehook_zendesk_create_private_comment" "test" {
  publisher_id = "tfs"
  event_type   = "workitem.commented"
  %[6]s

  publisher_inputs = {
    projectId = %[1]q
  }

  account_name           = %[2]q
  username               = %[3]q
  api_token              = %[4]q
  business_justification = %[5]q
}
`, projectID, account, user, token, justification, statusLine)
}

// TestAccServicehookZendeskCreatePrivateComment_basic covers create, read-back
// from the service, idempotency, an in-place update including the secret API
// token, import and destroy (servicehook-144). The service stores the
// subscription without calling Zendesk, so placeholder values on a reserved
// example domain run live.
func TestAccServicehookZendeskCreatePrivateComment_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	node := zendeskCreatePrivateCommentType + ".test"

	servicehookConsumerActionTest{
		resourceType: zendeskCreatePrivateCommentType,
		node:         node,
		consumer:     "zendesk",
		action:       "createPrivateComment",
		eventType:    "workitem.commented",
		evidence:     "acceptance-resource-servicehook-zendesk-create-private-comment",
		configA:      zendeskCreatePrivateCommentConfig(projectID, "acct-a", "agent-a@example.com", "token-a-"+name, "first "+name, ""),
		configB:      zendeskCreatePrivateCommentConfig(projectID, "acct-b", "agent-b@example.com", "token-b-"+name, "second "+name, "disabledByUser"),
		checksA: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "publisher_inputs.projectId", projectID),
			resource.TestCheckResourceAttr(node, "account_name", "acct-a"),
			resource.TestCheckResourceAttr(node, "username", "agent-a@example.com"),
			resource.TestCheckResourceAttr(node, "api_token", "token-a-"+name),
			resource.TestCheckResourceAttr(node, "business_justification", "first "+name),
		},
		checksB: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "account_name", "acct-b"),
			resource.TestCheckResourceAttr(node, "username", "agent-b@example.com"),
			resource.TestCheckResourceAttr(node, "api_token", "token-b-"+name),
			resource.TestCheckResourceAttr(node, "business_justification", "second "+name),
		},
		serviceA:     map[string]string{"accountName": "acct-a", "username": "agent-a@example.com", "businessJustification": "first " + name},
		serviceB:     map[string]string{"accountName": "acct-b", "username": "agent-b@example.com", "businessJustification": "second " + name},
		importKeys:   []string{"account_name", "username"},
		importIgnore: []string{"api_token"},
	}.run(t)
}

// TestAccServicehookZendeskCreatePrivateComment_planValidation covers the
// plan-time rejection of an event type the action does not support, of an
// account name that is not a subdomain and of a username that is not an e-mail
// address.
func TestAccServicehookZendeskCreatePrivateComment_planValidation(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
resource "betterado_servicehook_zendesk_create_private_comment" "test" {
  publisher_id = "tfs"
  event_type   = "workitem.updated"
  account_name = "acct"
  username     = "agent@example.com"
  api_token    = "t"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)event_type.*workitem\.commented`),
			},
			{
				Config: `
resource "betterado_servicehook_zendesk_create_private_comment" "test" {
  publisher_id = "tfs"
  event_type   = "workitem.commented"
  account_name = "my.company"
  username     = "agent@example.com"
  api_token    = "t"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)account_name.*letters, numbers and hyphens`),
			},
			{
				Config: `
resource "betterado_servicehook_zendesk_create_private_comment" "test" {
  publisher_id = "tfs"
  event_type   = "workitem.commented"
  account_name = "acct"
  username     = "agent"
  api_token    = "t"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)username.*e-mail address`),
			},
		},
	})
}
