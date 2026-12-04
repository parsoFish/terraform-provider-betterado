//go:build (all || resource_servicehook_vso_simulate_acr_push) && !exclude_resource_servicehook_vso_simulate_acr_push

package acceptancetests

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const vsoSimulateAcrPushType = "betterado_servicehook_vso_simulate_acr_push"

// TestAccServicehookVsoSimulateAcrPush_basic covers the lifecycle of the
// simulateACRPush action (servicehook-156). The action and the
// azurecontainerregistry publisher are served only by the release (vsrm) host.
// The publisher needs a real registry connection in the organisation, so the
// test skips unless AZDO_TEST_ACR_REGISTRY, AZDO_TEST_ACR_LOCATION,
// AZDO_TEST_ACR_REPOSITORY and AZDO_TEST_ACR_CONNECTION_ID are set.
func TestAccServicehookVsoSimulateAcrPush_basic(t *testing.T) {
	inputs := vsoSimulateEnvInputs(t, "azurecontainerregistry", map[string]string{
		"registry": "AZDO_TEST_ACR_REGISTRY", "location": "AZDO_TEST_ACR_LOCATION",
		"repository": "AZDO_TEST_ACR_REPOSITORY", "connectedServiceId": "AZDO_TEST_ACR_CONNECTION_ID",
	})
	name := testutils.GenerateResourceName()
	node := vsoSimulateAcrPushType + ".test"

	vsoSimulateLifecycle{
		resourceType: vsoSimulateAcrPushType,
		action:       "simulateACRPush",
		publisher:    "azurecontainerregistry",
		eventType:    "acr.push",
		evidence:     "acceptance-resource-servicehook-vso-simulate-acr-push",
		configA:      vsoSimulateConfig(vsoSimulateAcrPushType, "azurecontainerregistry", "acr.push", inputs, "first "+name, ""),
		configB:      vsoSimulateConfig(vsoSimulateAcrPushType, "azurecontainerregistry", "acr.push", inputs, "second "+name, "disabledByUser"),
		checksA: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "publisher_inputs.repository", inputs["repository"]),
			resource.TestCheckResourceAttr(node, "business_justification", "first "+name),
		},
		checksB: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "business_justification", "second "+name),
		},
		serviceA: map[string]string{"businessJustification": "first " + name},
		serviceB: map[string]string{"businessJustification": "second " + name},
	}.run(t)
}

// TestAccServicehookVsoSimulateAcrPush_planValidation covers the plan-time
// rejection of an event type the action does not support.
func TestAccServicehookVsoSimulateAcrPush_planValidation(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{{
			Config: `
resource "betterado_servicehook_vso_simulate_acr_push" "test" {
  publisher_id = "azurecontainerregistry"
  event_type   = "dockerhub.push"
}
`,
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`(?s)event_type.*acr\.push`),
		}},
	})
}
