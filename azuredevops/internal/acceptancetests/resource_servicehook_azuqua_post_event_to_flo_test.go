//go:build (all || resource_servicehook_azuqua_post_event_to_flo) && !exclude_resource_servicehook_azuqua_post_event_to_flo

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const azuquaPostEventToFloType = "betterado_servicehook_azuqua_post_event_to_flo"

func azuquaPostEventToFloConfig(projectID, webhookID, token, justification, status string) string {
	statusLine := ""
	if status != "" {
		statusLine = fmt.Sprintf("status       = %q", status)
	}
	return fmt.Sprintf(`
resource "betterado_servicehook_azuqua_post_event_to_flo" "test" {
  publisher_id = "tfs"
  event_type   = "workitem.created"
  %[5]s

  publisher_inputs = {
    projectId = %[1]q
  }

  webhook_id             = %[2]q
  client_token           = %[3]q
  business_justification = %[4]q
}
`, projectID, webhookID, token, justification, statusLine)
}

// TestAccServicehookAzuquaPostEventToFlo_basic covers create, read-back from the
// service, idempotency, an in-place update including the secret client token,
// import, and destroy (servicehook-119).
func TestAccServicehookAzuquaPostEventToFlo_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	node := azuquaPostEventToFloType + ".test"

	servicehookConsumerActionTest{
		resourceType: azuquaPostEventToFloType,
		node:         node,
		consumer:     "azuqua",
		action:       "postEventToFlo",
		eventType:    "workitem.created",
		evidence:     "acceptance-resource-servicehook-azuqua-post-event-to-flo",
		configA:      azuquaPostEventToFloConfig(projectID, "flo-"+name, "token-a-"+name, "first "+name, ""),
		configB:      azuquaPostEventToFloConfig(projectID, "flo2-"+name, "token-b-"+name, "second "+name, "disabledByUser"),
		checksA: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "publisher_inputs.projectId", projectID),
			resource.TestCheckResourceAttr(node, "webhook_id", "flo-"+name),
			resource.TestCheckResourceAttr(node, "client_token", "token-a-"+name),
			resource.TestCheckResourceAttr(node, "business_justification", "first "+name),
		},
		checksB: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "webhook_id", "flo2-"+name),
			resource.TestCheckResourceAttr(node, "client_token", "token-b-"+name),
			resource.TestCheckResourceAttr(node, "business_justification", "second "+name),
		},
		serviceA:     map[string]string{"webhookId": "flo-" + name, "businessJustification": "first " + name},
		serviceB:     map[string]string{"webhookId": "flo2-" + name, "businessJustification": "second " + name},
		importKeys:   []string{"webhook_id"},
		importIgnore: []string{"client_token"},
	}.run(t)
}

// TestAccServicehookAzuquaPostEventToFlo_planValidation covers the plan-time
// rejection of a missing client token.
func TestAccServicehookAzuquaPostEventToFlo_planValidation(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{{
			Config: `
resource "betterado_servicehook_azuqua_post_event_to_flo" "test" {
  publisher_id = "tfs"
  event_type   = "workitem.created"
  webhook_id   = "x"
}
`,
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`(?s)client_token`),
		}},
	})
}
