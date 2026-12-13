//go:build (all || data_check_azure_function) && !exclude_data_check_azure_function

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccDataCheckAzureFunction_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	endpointName := testutils.GenerateResourceName()
	groupName := testutils.GenerateResourceName()
	displayName := testutils.GenerateResourceName()
	res := "betterado_check_azure_function.test"
	data := "data.betterado_check_azure_function.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTaskLiveDestroyed("betterado_check_azure_function"),
		Steps: []resource.TestStep{{
			Config: hclCheckAzureFunction(projectID, endpointName, groupName, displayName, true) + fmt.Sprintf(`
data "betterado_check_azure_function" "test" {
  project_id = %q
  id         = betterado_check_azure_function.test.id
}
`, projectID),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrPair(data, "id", res, "id"),
				resource.TestCheckResourceAttr(data, "display_name", displayName),
				resource.TestCheckResourceAttr(data, "function_url", "https://contoso.example/api/other"),
				// the service echoes the key; a data source returns no secret value
				resource.TestCheckNoResourceAttr(data, "function_key"),
				resource.TestCheckResourceAttr(data, "method", "PUT"),
				resource.TestCheckResourceAttr(data, "headers", "{\"Content-Type\":\"application/json\"}"),
				resource.TestCheckResourceAttr(data, "query_parameters", "env=test"),
				resource.TestCheckResourceAttr(data, "body", "{\"gate\":\"deploy\"}"),
				resource.TestCheckResourceAttr(data, "completion_event", "ApiResponse"),
				resource.TestCheckResourceAttr(data, "success_criteria", "eq(root['status'], 'ok')"),
				resource.TestCheckResourceAttr(data, "variable_group_name", groupName),
				resource.TestCheckResourceAttr(data, "retry_interval", "20"),
				resource.TestCheckResourceAttr(data, "timeout", "200"),
				resource.TestCheckResourceAttrPair(data, "version", res, "version"),
			),
		}},
	})
}
