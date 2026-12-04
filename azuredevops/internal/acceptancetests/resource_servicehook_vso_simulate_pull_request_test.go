//go:build (all || resource_servicehook_vso_simulate_pull_request) && !exclude_resource_servicehook_vso_simulate_pull_request

package acceptancetests

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const vsoSimulatePullRequestType = "betterado_servicehook_vso_simulate_pull_request"

// TestAccServicehookVsoSimulatePullRequest_basic covers the lifecycle of the
// simulatePullRequest action (servicehook-141). The github publisher it listens
// to needs a real GitHub connection in the organisation (the service rejects a
// subscription with TF400898 otherwise), so the test skips unless
// AZDO_TEST_GITHUB_REPO and AZDO_TEST_GITHUB_CONNECTION_ID are set.
func TestAccServicehookVsoSimulatePullRequest_basic(t *testing.T) {
	inputs := vsoSimulateExternalEnvInputs(t, "github", map[string]string{"repo": "AZDO_TEST_GITHUB_REPO", "connectedServiceId": "AZDO_TEST_GITHUB_CONNECTION_ID"})
	name := testutils.GenerateResourceName()
	node := vsoSimulatePullRequestType + ".test"

	vsoSimulateExternalLifecycle{
		resourceType: vsoSimulatePullRequestType,
		action:       "simulatePullRequest",
		publisher:    "github",
		eventType:    "externalgit.pullrequest",
		evidence:     "acceptance-resource-servicehook-vso-simulate-pull-request",
		configA:      vsoSimulateExternalConfig(vsoSimulatePullRequestType, "github", "externalgit.pullrequest", inputs, "first "+name, ""),
		configB:      vsoSimulateExternalConfig(vsoSimulatePullRequestType, "github", "externalgit.pullrequest", inputs, "second "+name, "disabledByUser"),
		checksA: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "publisher_inputs.repo", inputs["repo"]),
			resource.TestCheckResourceAttr(node, "business_justification", "first "+name),
		},
		checksB: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "business_justification", "second "+name),
		},
		serviceA: map[string]string{"businessJustification": "first " + name},
		serviceB: map[string]string{"businessJustification": "second " + name},
	}.run(t)
}

// TestAccServicehookVsoSimulatePullRequest_planValidation covers the plan-time
// rejection of an event type the action does not support.
func TestAccServicehookVsoSimulatePullRequest_planValidation(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{{
			Config: `
resource "betterado_servicehook_vso_simulate_pull_request" "test" {
  publisher_id = "github"
  event_type   = "git.pullrequest.created"
}
`,
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`(?s)event_type.*externalgit\.pullrequest`),
		}},
	})
}
