//go:build (all || data_workitemtrackingprocess_fields) && !exclude_data_workitemtrackingprocess_fields

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccWorkitemtrackingprocessFields_DataSource lists the fields of a system work item type of
// the Agile process and of a custom work item type created in the test.
func TestAccWorkitemtrackingprocessFields_DataSource(t *testing.T) {
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	system := "data.betterado_workitemtrackingprocess_fields.system"
	custom := "data.betterado_workitemtrackingprocess_fields.custom"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             witp13CheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: witp13HclFieldsDS(workItemTypeName, processName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(system, "id", agileSystemProcessTypeId+"/Microsoft.VSTS.WorkItemTypes.Epic"),
					testutils.TestCheckAttrGreaterThan(system, "fields.#", 10),
					witp13NestedListHas(system, "fields", "reference_name", "System.Title", map[string]string{
						"name":          "Title",
						"type":          "string",
						"required":      "true",
						"customization": "system",
					}),
					witp13NestedListHas(system, "fields", "reference_name", "System.State", map[string]string{"name": "State"}),
					testutils.TestCheckAttrGreaterThan(custom, "fields.#", 5),
					witp13NestedListHas(custom, "fields", "reference_name", "System.Title", map[string]string{"name": "Title"}),
					witp13Evidence("acceptance-data-workitemtrackingprocess-fields",
						func(c *client.AggregatedClient, _ *terraform.State) (string, interface{}, error) {
							fields, err := c.WorkItemTrackingProcessClient.GetAllWorkItemTypeFields(context.Background(), workitemtrackingprocess.GetAllWorkItemTypeFieldsArgs{
								ProcessId:  converter.UUID(agileSystemProcessTypeId),
								WitRefName: converter.String("Microsoft.VSTS.WorkItemTypes.Epic"),
							})
							return fmt.Sprintf("_apis/work/processes/%s/workItemTypes/Microsoft.VSTS.WorkItemTypes.Epic/fields?api-version=7.1", agileSystemProcessTypeId), fields, err
						}),
				),
			},
			{
				Config:             witp13HclFieldsDS(workItemTypeName, processName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func witp13HclFieldsDS(workItemTypeName, processName string) string {
	return fmt.Sprintf(`
%s

resource "betterado_workitemtrackingprocess_workitemtype" "test" {
  name       = "%s"
  process_id = betterado_workitemtrackingprocess_process.test.id
}

data "betterado_workitemtrackingprocess_fields" "custom" {
  process_id        = betterado_workitemtrackingprocess_workitemtype.test.process_id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype.test.reference_name
}

data "betterado_workitemtrackingprocess_fields" "system" {
  process_id        = "%s"
  work_item_type_id = "Microsoft.VSTS.WorkItemTypes.Epic"
}
`, process(processName), workItemTypeName, agileSystemProcessTypeId)
}
