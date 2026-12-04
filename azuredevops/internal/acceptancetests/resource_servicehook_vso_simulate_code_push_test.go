//go:build (all || resource_servicehook_vso_simulate_code_push) && !exclude_resource_servicehook_vso_simulate_code_push

package acceptancetests

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const vsoSimulateCodePushType = "betterado_servicehook_vso_simulate_code_push"

// TestAccServicehookVsoSimulateCodePush_basic covers the lifecycle of the
// simulateCodePush action (servicehook-139). The github publisher this action
// listens to needs a real GitHub connection in the organisation, so the test
// skips unless AZDO_TEST_GITHUB_REPO and AZDO_TEST_GITHUB_CONNECTION_ID are set.
func TestAccServicehookVsoSimulateCodePush_basic(t *testing.T) {
	inputs := vsoSimulateEnvInputs(t, "github", map[string]string{"repo": "AZDO_TEST_GITHUB_REPO", "connectedServiceId": "AZDO_TEST_GITHUB_CONNECTION_ID"})
	name := testutils.GenerateResourceName()
	node := vsoSimulateCodePushType + ".test"

	vsoSimulateLifecycle{
		resourceType: vsoSimulateCodePushType,
		action:       "simulateCodePush",
		publisher:    "github",
		eventType:    "externalgit.push",
		evidence:     "acceptance-resource-servicehook-vso-simulate-code-push",
		configA:      vsoSimulateConfig(vsoSimulateCodePushType, "github", "externalgit.push", inputs, "first "+name, ""),
		configB:      vsoSimulateConfig(vsoSimulateCodePushType, "github", "externalgit.push", inputs, "second "+name, "disabledByUser"),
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

// TestAccServicehookVsoSimulateCodePush_planValidation covers the plan-time
// rejection of an event type the action does not support.
func TestAccServicehookVsoSimulateCodePush_planValidation(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{{
			Config: `
resource "betterado_servicehook_vso_simulate_code_push" "test" {
  publisher_id = "github"
  event_type   = "git.push"
}
`,
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`(?s)event_type.*externalgit\.push`),
		}},
	})
}
