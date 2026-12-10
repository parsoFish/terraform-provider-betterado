//go:build (all || data_workitemtrackingprocess_state) && !exclude_data_workitemtrackingprocess_state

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

// TestAccWorkitemtrackingprocessState_DataSource reads a system state of the Agile process by name
// and by id (how a configuration looks up the id of a system or inherited state) and a custom
// state created in the test, by id.
func TestAccWorkitemtrackingprocessState_DataSource(t *testing.T) {
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	byName := "data.betterado_workitemtrackingprocess_state.system_by_name"
	byID := "data.betterado_workitemtrackingprocess_state.system_by_id"
	custom := "data.betterado_workitemtrackingprocess_state.custom"
	customResource := "betterado_workitemtrackingprocess_state.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             witp13CheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: witp13HclStateDS(workItemTypeName, processName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(byName, "name", "New"),
					resource.TestCheckResourceAttrSet(byName, "id"),
					resource.TestCheckResourceAttr(byName, "state_category", "Proposed"),
					resource.TestCheckResourceAttr(byName, "customization_type", "system"),
					resource.TestCheckResourceAttr(byName, "hidden", "false"),
					resource.TestCheckResourceAttrSet(byName, "order"),
					resource.TestCheckResourceAttrSet(byName, "color"),
					resource.TestCheckResourceAttrSet(byName, "url"),
					resource.TestCheckResourceAttrPair(byID, "id", byName, "id"),
					resource.TestCheckResourceAttrPair(byID, "name", byName, "name"),
					resource.TestCheckResourceAttrPair(byID, "color", byName, "color"),
					resource.TestCheckResourceAttrPair(byID, "customization_type", byName, "customization_type"),
					resource.TestCheckResourceAttrPair(custom, "id", customResource, "id"),
					resource.TestCheckResourceAttr(custom, "name", "Ready"),
					resource.TestCheckResourceAttr(custom, "color", "#b2b2b2"),
					resource.TestCheckResourceAttr(custom, "state_category", "Proposed"),
					resource.TestCheckResourceAttr(custom, "order", "2"),
					resource.TestCheckResourceAttr(custom, "customization_type", "custom"),
					resource.TestCheckResourceAttr(custom, "hidden", "false"),
					resource.TestCheckResourceAttrPair(custom, "url", customResource, "url"),
					witp13Evidence("acceptance-data-workitemtrackingprocess-state",
						func(c *client.AggregatedClient, _ *terraform.State) (string, interface{}, error) {
							states, err := c.WorkItemTrackingProcessClient.GetStateDefinitions(context.Background(), workitemtrackingprocess.GetStateDefinitionsArgs{
								ProcessId:  converter.UUID(agileSystemProcessTypeId),
								WitRefName: converter.String("Microsoft.VSTS.WorkItemTypes.Epic"),
							})
							return fmt.Sprintf("_apis/work/processes/%s/workItemTypes/Microsoft.VSTS.WorkItemTypes.Epic/states?api-version=7.1", agileSystemProcessTypeId), states, err
						}),
				),
			},
			{
				Config:             witp13HclStateDS(workItemTypeName, processName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func witp13HclStateDS(workItemTypeName, processName string) string {
	return fmt.Sprintf(`
%s

resource "betterado_workitemtrackingprocess_workitemtype" "test" {
  name       = "%s"
  process_id = betterado_workitemtrackingprocess_process.test.id
}

resource "betterado_workitemtrackingprocess_state" "test" {
  process_id        = betterado_workitemtrackingprocess_process.test.id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype.test.reference_name
  name              = "Ready"
  color             = "#b2b2b2"
  state_category    = "Proposed"
  order             = 2
}

data "betterado_workitemtrackingprocess_state" "custom" {
  process_id        = betterado_workitemtrackingprocess_state.test.process_id
  work_item_type_id = betterado_workitemtrackingprocess_state.test.work_item_type_id
  id                = betterado_workitemtrackingprocess_state.test.id
}

data "betterado_workitemtrackingprocess_state" "system_by_name" {
  process_id        = "%s"
  work_item_type_id = "Microsoft.VSTS.WorkItemTypes.Epic"
  name              = "New"
}

data "betterado_workitemtrackingprocess_state" "system_by_id" {
  process_id        = "%s"
  work_item_type_id = "Microsoft.VSTS.WorkItemTypes.Epic"
  id                = data.betterado_workitemtrackingprocess_state.system_by_name.id
}
`, process(processName), workItemTypeName, agileSystemProcessTypeId, agileSystemProcessTypeId)
}
