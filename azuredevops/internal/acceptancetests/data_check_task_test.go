//go:build (all || data_check_task) && !exclude_data_check_task

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccDataCheckTask_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	endpointName := testutils.GenerateResourceName()
	groupName := testutils.GenerateResourceName()
	displayName := testutils.GenerateResourceName()
	res := "betterado_check_task.test"
	data := "data.betterado_check_task.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTaskLiveDestroyed("betterado_check_task"),
		Steps: []resource.TestStep{{
			Config: hclCheckTask(projectID, endpointName, groupName, displayName, true) + fmt.Sprintf(`
data "betterado_check_task" "test" {
  project_id = %q
  id         = betterado_check_task.test.id
}
`, projectID),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrPair(data, "id", res, "id"),
				resource.TestCheckResourceAttrPair(data, "target_resource_id", res, "target_resource_id"),
				resource.TestCheckResourceAttr(data, "target_resource_type", "endpoint"),
				resource.TestCheckResourceAttr(data, "display_name", displayName),
				resource.TestCheckResourceAttr(data, "definition_id", checkTaskQueryWorkItemsDefinitionID),
				resource.TestCheckResourceAttr(data, "definition_name", "queryWorkItems"),
				resource.TestCheckResourceAttr(data, "definition_version", checkTaskQueryWorkItemsVersion),
				resource.TestCheckResourceAttr(data, "inputs.queryId", checkTaskQueryWorkItemsQueryID),
				resource.TestCheckResourceAttr(data, "inputs.maxThreshold", "5"),
				resource.TestCheckResourceAttr(data, "inputs.minThreshold", "1"),
				resource.TestCheckResourceAttrPair(data, "linked_variable_group", res, "linked_variable_group"),
				resource.TestCheckResourceAttr(data, "retry_interval", "20"),
				resource.TestCheckResourceAttr(data, "timeout", "200"),
				resource.TestCheckResourceAttrPair(data, "version", res, "version"),
			),
		}},
	})
}
