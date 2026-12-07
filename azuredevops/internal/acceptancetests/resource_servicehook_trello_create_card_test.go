//go:build (all || resource_servicehook_trello_create_card) && !exclude_resource_servicehook_trello_create_card

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const (
	trelloCreateCardType = "betterado_servicehook_trello_create_card"

	// The Trello action checks its token, board and list against Trello when the
	// subscription is written, so a live run needs a real account's.
	trelloUserTokenEnv = "AZDO_TEST_TRELLO_USER_TOKEN"
	trelloBoardIDEnv   = "AZDO_TEST_TRELLO_BOARD_ID"
	trelloListIDEnv    = "AZDO_TEST_TRELLO_LIST_ID"
)

func trelloCreateCardConfig(projectID, token, boardID, listID, extra, status string) string {
	statusLine := ""
	if status != "" {
		statusLine = fmt.Sprintf("status       = %q", status)
	}
	return fmt.Sprintf(`
resource "betterado_servicehook_trello_create_card" "test" {
  publisher_id = "tfs"
  event_type   = "git.push"
  %[6]s

  publisher_inputs = {
    projectId = %[1]q
  }

  user_token = %[2]q
  board_id   = %[3]q
  list_id    = %[4]q
  %[5]s
}
`, projectID, token, boardID, listID, extra, statusLine)
}

// TestAccServicehookTrelloCreateCard_basic covers create, read-back from the
// service, idempotency, an in-place update of every optional input, import and
// destroy (servicehook-135). It needs a Trello account's token, board and list.
func TestAccServicehookTrelloCreateCard_basic(t *testing.T) {
	token := os.Getenv(trelloUserTokenEnv)
	boardID := os.Getenv(trelloBoardIDEnv)
	listID := os.Getenv(trelloListIDEnv)
	if token == "" || boardID == "" || listID == "" {
		t.Skipf("%s, %s and %s not set", trelloUserTokenEnv, trelloBoardIDEnv, trelloListIDEnv)
	}
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	node := trelloCreateCardType + ".test"

	extraA := fmt.Sprintf("labels = \"red,blue\"\n  add_to_top = true\n  card_name = %q\n  card_description = %q\n  business_justification = %q",
		"card "+name, "description "+name, "first "+name)
	extraB := fmt.Sprintf("labels = \"green\"\n  add_to_top = false\n  card_name = %q\n  card_description = %q\n  business_justification = %q",
		"renamed "+name, "changed "+name, "second "+name)

	servicehookConsumerActionTest{
		resourceType: trelloCreateCardType,
		node:         node,
		consumer:     "trello",
		action:       "createCard",
		eventType:    "git.push",
		evidence:     "acceptance-resource-servicehook-trello-create-card",
		configA:      trelloCreateCardConfig(projectID, token, boardID, listID, extraA, ""),
		configB:      trelloCreateCardConfig(projectID, token, boardID, listID, extraB, "disabledByUser"),
		checksA: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "publisher_inputs.projectId", projectID),
			resource.TestCheckResourceAttr(node, "board_id", boardID),
			resource.TestCheckResourceAttr(node, "list_id", listID),
			resource.TestCheckResourceAttr(node, "labels", "red,blue"),
			resource.TestCheckResourceAttr(node, "add_to_top", "true"),
			resource.TestCheckResourceAttr(node, "card_name", "card "+name),
			resource.TestCheckResourceAttr(node, "card_description", "description "+name),
			resource.TestCheckResourceAttr(node, "business_justification", "first "+name),
		},
		checksB: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "labels", "green"),
			resource.TestCheckResourceAttr(node, "add_to_top", "false"),
			resource.TestCheckResourceAttr(node, "card_name", "renamed "+name),
			resource.TestCheckResourceAttr(node, "card_description", "changed "+name),
			resource.TestCheckResourceAttr(node, "business_justification", "second "+name),
		},
		serviceA:     map[string]string{"boardId": boardID, "listId": listID, "labels": "red,blue", "cardName": "card " + name},
		serviceB:     map[string]string{"labels": "green", "cardName": "renamed " + name},
		importKeys:   []string{"board_id", "list_id"},
		importIgnore: []string{"user_token"},
	}.run(t)
}

// TestAccServicehookTrelloCreateCard_planValidation covers the plan-time
// rejection of a label that is not a Trello colour, of a board id that is too
// short, and of a missing token. It needs no Trello account.
func TestAccServicehookTrelloCreateCard_planValidation(t *testing.T) {
	config := func(token, board, labels string) string {
		return fmt.Sprintf(`
resource "betterado_servicehook_trello_create_card" "test" {
  publisher_id = "tfs"
  event_type   = "git.push"
  user_token   = %[1]q
  board_id     = %[2]q
  list_id      = "list-12345"
  labels       = %[3]q
}
`, token, board, labels)
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      config("token", "board-001", "pink"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)comma-separated list of red, orange`),
			},
			{
				Config:      config("token", "short", "red"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)string length must be between 8 and 64`),
			},
			{
				Config:      config("", "board-001", "red"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)string length must be at least 1`),
			},
		},
	})
}
