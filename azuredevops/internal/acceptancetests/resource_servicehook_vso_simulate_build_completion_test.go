//go:build (all || resource_servicehook_vso_simulate_build_completion) && !exclude_resource_servicehook_vso_simulate_build_completion

package acceptancetests

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const vsoSimulateBuildCompletionType = "betterado_servicehook_vso_simulate_build_completion"

// TestAccServicehookVsoSimulateBuildCompletion_basic covers create, read-back
// from the service, idempotency, an in-place update of the Jenkins publisher
// inputs, the justification and the status, import, and destroy (servicehook-138).
// The jenkins publisher takes the server and the job without a registered
// connection, so the lifecycle runs live.
func TestAccServicehookVsoSimulateBuildCompletion_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	node := vsoSimulateBuildCompletionType + ".test"
	inputsA := map[string]string{"server": "https://jenkins-a.example.com", "job.name": "job-a-" + name, "job.result": "SUCCESS"}
	inputsB := map[string]string{"server": "https://jenkins-b.example.com", "job.name": "job-b-" + name, "job.result": "FAILURE"}

	vsoSimulateLifecycle{
		resourceType: vsoSimulateBuildCompletionType,
		action:       "simulateBuildCompletion",
		publisher:    "jenkins",
		eventType:    "externalbuild.completed",
		evidence:     "acceptance-resource-servicehook-vso-simulate-build-completion",
		configA:      vsoSimulateConfig(vsoSimulateBuildCompletionType, "jenkins", "externalbuild.completed", inputsA, "first "+name, ""),
		configB:      vsoSimulateConfig(vsoSimulateBuildCompletionType, "jenkins", "externalbuild.completed", inputsB, "second "+name, "disabledByUser"),
		checksA: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "publisher_inputs.server", "https://jenkins-a.example.com"),
			resource.TestCheckResourceAttr(node, "publisher_inputs.job.name", "job-a-"+name),
			resource.TestCheckResourceAttr(node, "business_justification", "first "+name),
		},
		checksB: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "publisher_inputs.server", "https://jenkins-b.example.com"),
			resource.TestCheckResourceAttr(node, "publisher_inputs.job.result", "FAILURE"),
			resource.TestCheckResourceAttr(node, "business_justification", "second "+name),
		},
		serviceA: map[string]string{"businessJustification": "first " + name},
		serviceB: map[string]string{"businessJustification": "second " + name},
	}.run(t)
}

// TestAccServicehookVsoSimulateBuildCompletion_planValidation covers the
// plan-time rejection of an event type the action does not support.
func TestAccServicehookVsoSimulateBuildCompletion_planValidation(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{{
			Config: `
resource "betterado_servicehook_vso_simulate_build_completion" "test" {
  publisher_id = "jenkins"
  event_type   = "build.complete"
}
`,
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`(?s)event_type.*externalbuild\.completed`),
		}},
	})
}
