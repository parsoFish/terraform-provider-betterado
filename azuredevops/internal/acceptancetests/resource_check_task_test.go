//go:build (all || resource_check_task || data_check_task) && !exclude_resource_check_task

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccCheckTask_refusesATaskDefinitionThatHasATypedResource: the generic resource does not manage an
// Invoke Azure Function check, whose key the service returns in clear text; the plan names the typed resource.
func TestAccCheckTask_refusesATaskDefinitionThatHasATypedResource(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
resource "betterado_check_task" "typed" {
  project_id           = %q
  target_resource_id   = "00000000-0000-0000-0000-000000000000"
  target_resource_type = "endpoint"
  display_name         = "typed"
  definition_id        = %q
  definition_name      = "AzureFunction"
  definition_version   = "2.282.0"
}
`, projectID, checkTaskAzureFunctionDefinitionID),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`(?s)betterado_check_azure_function`),
		}},
	})
}

func TestAccCheckTask_lifecycle(t *testing.T) {
	// Every task definition the check service resolves in the test organisation (Invoke Azure Function,
	// Invoke REST API, Query Azure Monitor, Evaluate artifact, Branch control, Business hours) has a typed
	// resource, which betterado_check_task refuses; the service answers "No task definition found" for the
	// Query work items and Azure Policy gates. A definition from an installed extension is needed.
	t.Skip("no task definition without a typed resource is resolvable by the check service in this organisation")
	projectID := SharedFixtureProjectID(t)
	endpointName := testutils.GenerateResourceName()
	groupName := testutils.GenerateResourceName()
	displayName := testutils.GenerateResourceName()
	renamed := testutils.GenerateResourceName()
	node := "betterado_check_task.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTaskLiveDestroyed("betterado_check_task"),
		Steps: []resource.TestStep{
			{
				Config: hclCheckTask(projectID, endpointName, groupName, displayName, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttr(node, "display_name", displayName),
					resource.TestCheckResourceAttr(node, "target_resource_type", "endpoint"),
					resource.TestCheckResourceAttr(node, "definition_id", checkTaskGateDefinitionID),
					resource.TestCheckResourceAttr(node, "definition_name", checkTaskGateName),
					resource.TestCheckResourceAttr(node, "definition_version", checkTaskGateVersion),
					resource.TestCheckResourceAttr(node, "inputs.ConnectedServiceName", checkTaskGateConnection),
					resource.TestCheckResourceAttr(node, "inputs.ResourceGroupName", "rg-initial"),
					resource.TestCheckResourceAttr(node, "inputs.RetryDuration", "00:02:00"),
					resource.TestCheckNoResourceAttr(node, "linked_variable_group"),
					resource.TestCheckResourceAttr(node, "retry_interval", "0"),
					resource.TestCheckResourceAttr(node, "timeout", "1440"),
					checkTaskLiveInputs(node, checkTaskGateDefinitionID,
						map[string]string{"ConnectedServiceName": checkTaskGateConnection, "ResourceGroupName": "rg-initial", "RetryDuration": "00:02:00"},
						map[string]interface{}{"displayName": displayName}),
					checkTaskLiveEvidence("acceptance-resource-check-task", node),
				),
			},
			// Idempotency.
			{
				Config:             hclCheckTask(projectID, endpointName, groupName, displayName, false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update every writable attribute to a non-default value.
			{
				Config: hclCheckTask(projectID, endpointName, groupName, renamed, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "display_name", renamed),
					resource.TestCheckResourceAttr(node, "inputs.ResourceGroupName", "rg-updated"),
					resource.TestCheckResourceAttr(node, "inputs.RetryDuration", "00:05:00"),
					resource.TestCheckResourceAttr(node, "linked_variable_group", groupName),
					resource.TestCheckResourceAttr(node, "retry_interval", "20"),
					resource.TestCheckResourceAttr(node, "timeout", "200"),
					checkTaskLiveTimeout(node, 200),
					checkTaskLiveInputs(node, checkTaskGateDefinitionID,
						map[string]string{"ResourceGroupName": "rg-updated", "RetryDuration": "00:05:00"},
						map[string]interface{}{"displayName": renamed, "linkedVariableGroup": groupName, "retryInterval": 20}),
				),
			},
			{
				Config:             hclCheckTask(projectID, endpointName, groupName, renamed, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: checkTaskImportID(node),
			},
		},
	})
}

func hclCheckTask(projectID, endpointName, groupName, displayName string, updated bool) string {
	inputs := fmt.Sprintf(`{
    ConnectedServiceName = %q
    ResourceGroupName    = "rg-initial"
    RetryDuration        = "00:02:00"
  }`, checkTaskGateConnection)
	linkedGroup, retry, timeout := "null", 0, 1440
	if updated {
		inputs = fmt.Sprintf(`{
    ConnectedServiceName = %q
    ResourceGroupName    = "rg-updated"
    RetryDuration        = "00:05:00"
  }`, checkTaskGateConnection)
		linkedGroup, retry, timeout = "betterado_variable_group.test.name", 20, 200
	}
	return checkTaskEndpointHCL(projectID, endpointName) + checkTaskVariableGroupHCL(projectID, groupName) + fmt.Sprintf(`
resource "betterado_check_task" "test" {
  project_id            = %[1]q
  target_resource_id    = betterado_serviceendpoint_generic.test.id
  target_resource_type  = "endpoint"
  display_name          = %[2]q
  definition_id         = %[3]q
  definition_name       = %[9]q
  definition_version    = %[8]q
  inputs                = %[4]s
  linked_variable_group = %[5]s
  retry_interval        = %[6]d
  timeout               = %[7]d
}
`, projectID, displayName, checkTaskGateDefinitionID, inputs, linkedGroup, retry, timeout, checkTaskGateVersion, checkTaskGateName)
}
