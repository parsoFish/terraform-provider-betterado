//go:build (all || resource_servicehook_vso_simulate_docker_push) && !exclude_resource_servicehook_vso_simulate_docker_push

package acceptancetests

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const vsoSimulateDockerPushType = "betterado_servicehook_vso_simulate_docker_push"

// TestAccServicehookVsoSimulateDockerPush_basic covers the lifecycle of the
// simulateDockerPush action (servicehook-155), served by the release host. The
// service rejects (TF400898) a dockerhub subscription whose connection does not
// exist, so the test skips unless AZDO_TEST_DOCKERHUB_REPO and
// AZDO_TEST_DOCKERHUB_CONNECTION_ID name a real Docker Hub repository and its
// service connection.
func TestAccServicehookVsoSimulateDockerPush_basic(t *testing.T) {
	inputs := vsoSimulateExternalEnvInputs(t, "dockerhub", map[string]string{"repo": "AZDO_TEST_DOCKERHUB_REPO", "connectedServiceId": "AZDO_TEST_DOCKERHUB_CONNECTION_ID"})
	name := testutils.GenerateResourceName()
	node := vsoSimulateDockerPushType + ".test"

	vsoSimulateExternalLifecycle{
		resourceType: vsoSimulateDockerPushType,
		action:       "simulateDockerPush",
		publisher:    "dockerhub",
		eventType:    "dockerhub.push",
		evidence:     "acceptance-resource-servicehook-vso-simulate-docker-push",
		configA:      vsoSimulateExternalConfig(vsoSimulateDockerPushType, "dockerhub", "dockerhub.push", inputs, "first "+name, ""),
		configB:      vsoSimulateExternalConfig(vsoSimulateDockerPushType, "dockerhub", "dockerhub.push", inputs, "second "+name, "disabledByUser"),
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

// TestAccServicehookVsoSimulateDockerPush_planValidation covers the plan-time
// rejection of an event type the action does not support and of a
// justification over the service's limit.
func TestAccServicehookVsoSimulateDockerPush_planValidation(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
resource "betterado_servicehook_vso_simulate_docker_push" "test" {
  publisher_id = "dockerhub"
  event_type   = "acr.push"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)event_type.*dockerhub\.push`),
			},
			{
				Config: fmt.Sprintf(`
resource "betterado_servicehook_vso_simulate_docker_push" "test" {
  publisher_id           = "dockerhub"
  event_type             = "dockerhub.push"
  business_justification = %q
}
`, strings.Repeat("j", 1025)),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)business_justification.*1024`),
			},
		},
	})
}
