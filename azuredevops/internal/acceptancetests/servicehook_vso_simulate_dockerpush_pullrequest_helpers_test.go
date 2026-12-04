//go:build all || resource_servicehook_vso_simulate_docker_push || resource_servicehook_vso_simulate_pull_request

package acceptancetests

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// vsoSimulateExternalConfig renders one vso simulate resource whose publisher
// is an external-connection publisher. The status and justification are left
// out when empty.
func vsoSimulateExternalConfig(resourceType, publisher, eventType string, publisherInputs map[string]string, justification, status string) string {
	keys := make([]string, 0, len(publisherInputs))
	for k := range publisherInputs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var inputs strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&inputs, "    %q = %q\n", k, publisherInputs[k])
	}
	extra := ""
	if status != "" {
		extra += fmt.Sprintf("  status       = %q\n", status)
	}
	if justification != "" {
		extra += fmt.Sprintf("  business_justification = %q\n", justification)
	}
	return fmt.Sprintf(`
resource %[1]q "test" {
  publisher_id = %[2]q
  event_type   = %[3]q
%[5]s
  publisher_inputs = {
%[4]s  }
}
`, resourceType, publisher, eventType, inputs.String(), extra)
}

// vsoSimulateExternalEnvInputs reads the publisher inputs from the environment
// variables that name a real connection, and skips the test when one is
// missing: the service rejects (TF400898) a subscription of an
// external-connection publisher whose connection does not exist.
func vsoSimulateExternalEnvInputs(t *testing.T, publisher string, inputs map[string]string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for input, env := range inputs {
		value := os.Getenv(env)
		if value == "" {
			t.Skipf("Skip test: %s not set (the %s publisher needs a real connection)", env, publisher)
		}
		out[input] = value
	}
	return out
}

// vsoSimulateExternalLifecycle is the lifecycle test of one vso simulate
// action on an external-connection publisher: create, read back from the
// service, idempotency, update (justification and status), idempotency,
// import, destroy.
type vsoSimulateExternalLifecycle struct {
	resourceType string
	action       string
	publisher    string
	eventType    string
	evidence     string
	configA      string
	configB      string
	checksA      []resource.TestCheckFunc
	checksB      []resource.TestCheckFunc
	serviceA     map[string]string
	serviceB     map[string]string
}

func (c vsoSimulateExternalLifecycle) run(t *testing.T) {
	node := c.resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookConsumerActionDestroyed(c.resourceType),
		Steps: []resource.TestStep{
			{
				Config: c.configA,
				Check: resource.ComposeTestCheckFunc(append(
					c.checksA,
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttr(node, "publisher_id", c.publisher),
					resource.TestCheckResourceAttr(node, "event_type", c.eventType),
					resource.TestCheckResourceAttr(node, "status", "enabled"),
					resource.TestCheckResourceAttrSet(node, "event_description"),
					checkServicehookConsumerActionOnService(node, "vso", c.action, c.eventType, servicehooks.SubscriptionStatusValues.Enabled, c.serviceA),
					captureServicehookConsumerActionEvidence(c.evidence, node),
				)...),
			},
			{Config: c.configA, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: c.configB,
				Check: resource.ComposeTestCheckFunc(append(
					c.checksB,
					resource.TestCheckResourceAttr(node, "status", "disabledByUser"),
					checkServicehookConsumerActionOnService(node, "vso", c.action, c.eventType, servicehooks.SubscriptionStatusValues.DisabledByUser, c.serviceB),
				)...),
			},
			{Config: c.configB, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"publisher_inputs"}, // the service adds inputs of its own
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 {
						return fmt.Errorf("imported %d resources, want 1", len(states))
					}
					if got := states[0].Attributes["publisher_id"]; got != c.publisher {
						return fmt.Errorf("import read publisher %q, want %q", got, c.publisher)
					}
					return nil
				},
			},
		},
	})
}
