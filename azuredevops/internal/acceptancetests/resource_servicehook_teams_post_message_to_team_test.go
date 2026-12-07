//go:build (all || resource_servicehook_teams_post_message_to_team) && !exclude_resource_servicehook_teams_post_message_to_team

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const teamsPostMessageToTeamType = "betterado_servicehook_teams_post_message_to_team"

func teamsPostMessageToTeamConfig(projectID, url, justification, status string) string {
	statusLine := ""
	if status != "" {
		statusLine = fmt.Sprintf("status       = %q", status)
	}
	return fmt.Sprintf(`
resource "betterado_servicehook_teams_post_message_to_team" "test" {
  publisher_id = "tfs"
  event_type   = "git.push"
  %[4]s

  publisher_inputs = {
    projectId = %[1]q
  }

  teams_url              = %[2]q
  business_justification = %[3]q
}
`, projectID, url, justification, statusLine)
}

// TestAccServicehookTeamsPostMessageToTeam_basic covers create, read-back
// from the service, idempotency, an in-place update, import and destroy
// (servicehook-134). The service stores the subscription without calling
// Microsoft Teams, so the connector URL is a placeholder.
func TestAccServicehookTeamsPostMessageToTeam_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	node := teamsPostMessageToTeamType + ".test"
	urlA := "https://example.webhook.office.com/webhookb2/" + name + "/a"
	urlB := "https://example.webhook.office.com/webhookb2/" + name + "/b"

	servicehookConsumerActionTest{
		resourceType: teamsPostMessageToTeamType,
		node:         node,
		consumer:     "teams",
		action:       "postMessageToTeam",
		eventType:    "git.push",
		evidence:     "acceptance-resource-servicehook-teams-post-message-to-team",
		configA:      teamsPostMessageToTeamConfig(projectID, urlA, "first "+name, ""),
		configB:      teamsPostMessageToTeamConfig(projectID, urlB, "second "+name, "disabledByUser"),
		checksA: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "publisher_inputs.projectId", projectID),
			resource.TestCheckResourceAttr(node, "teams_url", urlA),
			resource.TestCheckResourceAttr(node, "business_justification", "first "+name),
		},
		checksB: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "teams_url", urlB),
			resource.TestCheckResourceAttr(node, "business_justification", "second "+name),
		},
		serviceA:   map[string]string{"teamsUrl": urlA, "businessJustification": "first " + name},
		serviceB:   map[string]string{"teamsUrl": urlB, "businessJustification": "second " + name},
		importKeys: []string{"teams_url"},
	}.run(t)
}

// TestAccServicehookTeamsPostMessageToTeam_planValidation covers the
// plan-time rejection of a URL without a scheme and of a missing URL.
func TestAccServicehookTeamsPostMessageToTeam_planValidation(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
resource "betterado_servicehook_teams_post_message_to_team" "test" {
  publisher_id = "tfs"
  event_type   = "git.push"
  teams_url    = "example.webhook.office.com/webhookb2/x"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)absolute http or https URL`),
			},
			{
				Config: `
resource "betterado_servicehook_teams_post_message_to_team" "test" {
  publisher_id = "tfs"
  event_type   = "git.push"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)"teams_url" is required`),
			},
		},
	})
}
