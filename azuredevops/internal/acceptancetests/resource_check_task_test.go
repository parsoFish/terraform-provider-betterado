//go:build (all || resource_check_task || data_check_task) && !exclude_resource_check_task

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccCheckTask_lifecycle(t *testing.T) {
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
					resource.TestCheckResourceAttr(node, "definition_id", checkTaskAzureFunctionDefinitionID),
					resource.TestCheckResourceAttr(node, "definition_name", "AzureFunction"),
					resource.TestCheckResourceAttr(node, "definition_version", "2.282.0"),
					resource.TestCheckResourceAttr(node, "inputs.function", "https://contoso.example/api/gate"),
					resource.TestCheckResourceAttr(node, "inputs.method", "POST"),
					resource.TestCheckResourceAttr(node, "inputs.waitForCompletion", "true"),
					resource.TestCheckNoResourceAttr(node, "linked_variable_group"),
					resource.TestCheckResourceAttr(node, "retry_interval", "0"),
					resource.TestCheckResourceAttr(node, "timeout", "1440"),
					checkTaskLiveInputs(node, checkTaskAzureFunctionDefinitionID,
						map[string]string{"function": "https://contoso.example/api/gate", "method": "POST", "waitForCompletion": "true"},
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
					resource.TestCheckResourceAttr(node, "inputs.method", "GET"),
					resource.TestCheckResourceAttr(node, "inputs.waitForCompletion", "false"),
					resource.TestCheckResourceAttr(node, "inputs.successCriteria", "eq(root['status'], '200')"),
					resource.TestCheckResourceAttr(node, "linked_variable_group", groupName),
					resource.TestCheckResourceAttr(node, "retry_interval", "20"),
					resource.TestCheckResourceAttr(node, "timeout", "200"),
					checkTaskLiveTimeout(node, 200),
					checkTaskLiveInputs(node, checkTaskAzureFunctionDefinitionID,
						map[string]string{"method": "GET", "waitForCompletion": "false", "successCriteria": "eq(root['status'], '200')"},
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
	inputs := `{
    function          = "https://contoso.example/api/gate"
    method            = "POST"
    waitForCompletion = "true"
  }`
	linkedGroup, retry, timeout := "null", 0, 1440
	if updated {
		inputs = `{
    function          = "https://contoso.example/api/gate"
    method            = "GET"
    waitForCompletion = "false"
    successCriteria   = "eq(root['status'], '200')"
  }`
		linkedGroup, retry, timeout = "betterado_variable_group.test.name", 20, 200
	}
	return checkTaskEndpointHCL(projectID, endpointName) + checkTaskVariableGroupHCL(projectID, groupName) + fmt.Sprintf(`
resource "betterado_check_task" "test" {
  project_id            = %[1]q
  target_resource_id    = betterado_serviceendpoint_generic.test.id
  target_resource_type  = "endpoint"
  display_name          = %[2]q
  definition_id         = %[3]q
  definition_name       = "AzureFunction"
  definition_version    = "2.282.0"
  inputs                = %[4]s
  linked_variable_group = %[5]s
  retry_interval        = %[6]d
  timeout               = %[7]d
}
`, projectID, displayName, checkTaskAzureFunctionDefinitionID, inputs, linkedGroup, retry, timeout)
}
