//go:build (all || resource_check_azure_function || data_check_azure_function) && !exclude_resource_check_azure_function

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccCheckAzureFunction_lifecycle(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	endpointName := testutils.GenerateResourceName()
	groupName := testutils.GenerateResourceName()
	displayName := testutils.GenerateResourceName()
	renamed := testutils.GenerateResourceName()
	node := "betterado_check_azure_function.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTaskLiveDestroyed("betterado_check_azure_function"),
		Steps: []resource.TestStep{
			{
				Config: hclCheckAzureFunction(projectID, endpointName, groupName, displayName, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttr(node, "display_name", displayName),
					resource.TestCheckResourceAttr(node, "function_url", "https://contoso.example/api/gate"),
					resource.TestCheckResourceAttr(node, "function_key", "key-one"),
					resource.TestCheckResourceAttr(node, "method", "POST"),
					resource.TestCheckResourceAttr(node, "completion_event", "Callback"),
					resource.TestCheckNoResourceAttr(node, "success_criteria"),
					resource.TestCheckResourceAttr(node, "retry_interval", "0"),
					resource.TestCheckResourceAttr(node, "timeout", "1440"),
					checkTaskLiveInputs(node, checkTaskAzureFunctionDefinitionID,
						map[string]string{"function": "https://contoso.example/api/gate", "key": "key-one", "method": "POST", "waitForCompletion": "true"},
						map[string]interface{}{"displayName": displayName}),
					checkTaskLiveEvidence("acceptance-resource-check-azure-function", node),
				),
			},
			{
				Config:             hclCheckAzureFunction(projectID, endpointName, groupName, displayName, false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclCheckAzureFunction(projectID, endpointName, groupName, renamed, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "display_name", renamed),
					resource.TestCheckResourceAttr(node, "function_url", "https://contoso.example/api/other"),
					resource.TestCheckResourceAttr(node, "function_key", "key-two"),
					resource.TestCheckResourceAttr(node, "method", "PUT"),
					resource.TestCheckResourceAttr(node, "headers", "{\"Content-Type\":\"application/json\"}"),
					resource.TestCheckResourceAttr(node, "query_parameters", "env=test"),
					resource.TestCheckResourceAttr(node, "body", "{\"gate\":\"deploy\"}"),
					resource.TestCheckResourceAttr(node, "completion_event", "ApiResponse"),
					resource.TestCheckResourceAttr(node, "success_criteria", "eq(root['status'], 'ok')"),
					resource.TestCheckResourceAttr(node, "variable_group_name", groupName),
					resource.TestCheckResourceAttr(node, "retry_interval", "20"),
					resource.TestCheckResourceAttr(node, "timeout", "200"),
					checkTaskLiveTimeout(node, 200),
					checkTaskLiveInputs(node, checkTaskAzureFunctionDefinitionID,
						map[string]string{
							"function": "https://contoso.example/api/other", "method": "PUT", "waitForCompletion": "false",
							"headers": "{\"Content-Type\":\"application/json\"}", "queryParameters": "env=test",
							"body": "{\"gate\":\"deploy\"}", "successCriteria": "eq(root['status'], 'ok')",
						},
						map[string]interface{}{"displayName": renamed, "linkedVariableGroup": groupName, "retryInterval": 20}),
				),
			},
			{
				Config:             hclCheckAzureFunction(projectID, endpointName, groupName, renamed, true),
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

func hclCheckAzureFunction(projectID, endpointName, groupName, displayName string, updated bool) string {
	url, key := "https://contoso.example/api/gate", "key-one"
	method, headers, query, body := "", "", "", ""
	event, criteria, group := "", "", "null"
	retry, timeout := 0, 1440
	if updated {
		url, key = "https://contoso.example/api/other", "key-two"
		method, headers, query, body = "PUT", `{"Content-Type":"application/json"}`, "env=test", `{"gate":"deploy"}`
		event, criteria, group = "ApiResponse", "eq(root['status'], 'ok')", "betterado_variable_group.test.name"
		retry, timeout = 20, 200
	}
	return checkTaskEndpointHCL(projectID, endpointName) + checkTaskVariableGroupHCL(projectID, groupName) + fmt.Sprintf(`
resource "betterado_check_azure_function" "test" {
  project_id           = %[1]q
  target_resource_id   = betterado_serviceendpoint_generic.test.id
  target_resource_type = "endpoint"
  display_name         = %[2]q
  function_url         = %[3]q
  function_key         = %[4]q
  method               = %[5]s
  headers              = %[6]s
  query_parameters     = %[7]s
  body                 = %[8]s
  completion_event     = %[9]s
  success_criteria     = %[10]s
  variable_group_name  = %[11]s
  retry_interval       = %[12]d
  timeout              = %[13]d
}
`, projectID, displayName, url, key,
		checkTaskHCLString(method), checkTaskHCLString(headers), checkTaskHCLString(query), checkTaskHCLString(body),
		checkTaskHCLString(event), checkTaskHCLString(criteria), group, retry, timeout)
}
