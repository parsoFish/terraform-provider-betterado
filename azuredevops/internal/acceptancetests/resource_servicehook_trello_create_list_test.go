//go:build (all || resource_servicehook_trello_create_list) && !exclude_resource_servicehook_trello_create_list

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const trelloCreateListType = "betterado_servicehook_trello_create_list"

func trelloCreateListConfig(projectID, token, boardID string, addToBottom bool, listName, justification, status string) string {
	statusLine := ""
	if status != "" {
		statusLine = fmt.Sprintf("status       = %q", status)
	}
	return fmt.Sprintf(`
resource "betterado_servicehook_trello_create_list" "test" {
  publisher_id = "tfs"
  event_type   = "git.push"
  %[7]s

  publisher_inputs = {
    projectId = %[1]q
  }

  user_token             = %[2]q
  board_id               = %[3]q
  add_to_bottom          = %[4]t
  list_name              = %[5]q
  business_justification = %[6]q
}
`, projectID, token, boardID, addToBottom, listName, justification, statusLine)
}

// TestAccServicehookTrelloCreateList_basic covers create, read-back from the
// service, idempotency, an in-place update of every input including the secret
// user token and the boolean, import, and destroy (servicehook-136). The service
// stores the subscription without calling Trello, so placeholder values run live.
func TestAccServicehookTrelloCreateList_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	node := trelloCreateListType + ".test"

	servicehookConsumerActionTest{
		resourceType: trelloCreateListType,
		node:         node,
		consumer:     "trello",
		action:       "createList",
		eventType:    "git.push",
		evidence:     "acceptance-resource-servicehook-trello-create-list",
		configA:      trelloCreateListConfig(projectID, "token-a-"+name, "board-a-"+name, true, "List "+name, "first "+name, ""),
		configB:      trelloCreateListConfig(projectID, "token-b-"+name, "board-b-"+name, false, "List two "+name, "second "+name, "disabledByUser"),
		checksA: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "publisher_inputs.projectId", projectID),
			resource.TestCheckResourceAttr(node, "user_token", "token-a-"+name),
			resource.TestCheckResourceAttr(node, "board_id", "board-a-"+name),
			resource.TestCheckResourceAttr(node, "add_to_bottom", "true"),
			resource.TestCheckResourceAttr(node, "list_name", "List "+name),
			resource.TestCheckResourceAttr(node, "business_justification", "first "+name),
		},
		checksB: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "user_token", "token-b-"+name),
			resource.TestCheckResourceAttr(node, "board_id", "board-b-"+name),
			resource.TestCheckResourceAttr(node, "add_to_bottom", "false"),
			resource.TestCheckResourceAttr(node, "list_name", "List two "+name),
			resource.TestCheckResourceAttr(node, "business_justification", "second "+name),
		},
		serviceA:     map[string]string{"boardId": "board-a-" + name, "addToBottom": "true", "listName": "List " + name, "businessJustification": "first " + name},
		serviceB:     map[string]string{"boardId": "board-b-" + name, "addToBottom": "false", "listName": "List two " + name, "businessJustification": "second " + name},
		importKeys:   []string{"board_id", "list_name"},
		importIgnore: []string{"user_token"},
	}.run(t)
}

// TestAccServicehookTrelloCreateList_planValidation covers the plan-time
// rejection of what the service would reject.
func TestAccServicehookTrelloCreateList_planValidation(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
resource "betterado_servicehook_trello_create_list" "test" {
  publisher_id = "tfs"
  event_type   = "git.push"
  user_token   = "t"
  board_id     = "short"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)board_id.*between 8 and 64`),
			},
			{
				Config: `
resource "betterado_servicehook_trello_create_list" "test" {
  publisher_id = "tfs"
  event_type   = "git.push"
  board_id     = "12345678"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)user_token`),
			},
		},
	})
}
