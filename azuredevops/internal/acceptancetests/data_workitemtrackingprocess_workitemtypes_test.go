//go:build (all || data_source_workitemtrackingprocess_workitemtypes) && !exclude_data_source_workitemtrackingprocess_workitemtypes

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

func TestAccWorkitemtrackingprocessWorkItemTypes_DataSource_List(t *testing.T) {
	workItemTypeName1 := testutils.GenerateWorkItemTypeName()
	workItemTypeName2 := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	tfDataNode := "data.betterado_workitemtrackingprocess_workitemtypes.test"
	tfResourceNode1 := "betterado_workitemtrackingprocess_workitemtype.test1"
	tfResourceNode2 := "betterado_workitemtrackingprocess_workitemtype.test2"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWorkItemTypeDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclDataSourceWorkItemTypes(workItemTypeName1, workItemTypeName2, processName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfDataNode, "id"),
					resource.TestCheckResourceAttrSet(tfDataNode, "process_id"),
					// It might contain an unknown amount of inherited work item types
					testutils.TestCheckAttrGreaterThan(tfDataNode, "work_item_types.#", 1),
					resource.TestCheckTypeSetElemNestedAttrs(tfDataNode, "work_item_types.*", map[string]string{
						"name":        workItemTypeName1,
						"description": "Test work item type 1",
					}),
					resource.TestCheckTypeSetElemAttrPair(tfDataNode, "work_item_types.*.reference_name", tfResourceNode1, "reference_name"),
					resource.TestCheckTypeSetElemNestedAttrs(tfDataNode, "work_item_types.*", map[string]string{
						"name":        workItemTypeName2,
						"description": "Test work item type 2",
					}),
					resource.TestCheckTypeSetElemAttrPair(tfDataNode, "work_item_types.*.reference_name", tfResourceNode2, "reference_name"),
				),
			},
		},
	})
}

func hclDataSourceWorkItemTypes(workItemTypeName1 string, workItemTypeName2 string, processName string) string {
	proc := process(processName)
	return fmt.Sprintf(`
%s

resource "betterado_workitemtrackingprocess_workitemtype" "test1" {
  name        = "%s"
  process_id  = betterado_workitemtrackingprocess_process.test.id
  description = "Test work item type 1"
}

resource "betterado_workitemtrackingprocess_workitemtype" "test2" {
  name        = "%s"
  process_id  = betterado_workitemtrackingprocess_process.test.id
  description = "Test work item type 2"
}

data "betterado_workitemtrackingprocess_workitemtypes" "test" {
  process_id = betterado_workitemtrackingprocess_process.test.id
  depends_on = [
    betterado_workitemtrackingprocess_workitemtype.test1,
    betterado_workitemtrackingprocess_workitemtype.test2
  ]
}
`, proc, workItemTypeName1, workItemTypeName2)
}

// TestAccWorkitemtrackingprocessWorkItemTypes_DataSource_Expanded reads the behaviors, states and
// layout of every work item type of a process: the inherited system types and a custom one.
func TestAccWorkitemtrackingprocessWorkItemTypes_DataSource_Expanded(t *testing.T) {
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	tfDataNode := "data.betterado_workitemtrackingprocess_workitemtypes.test"
	epic := "Microsoft.VSTS.WorkItemTypes.Epic"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             witp13CheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: witp13HclWorkItemTypesExpanded(workItemTypeName, processName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckTypeSetElemNestedAttrs(tfDataNode, "work_item_types.*", map[string]string{
						"reference_name":              epic,
						"customization":               "system",
						"behaviors.0.behavior_id":     "Microsoft.VSTS.Agile.EpicBacklogBehavior",
						"behaviors.0.is_default":      "true",
						"states.0.customization_type": "system",
						"states.0.hidden":             "false",
						"layout.pages.0.inherited":    "true",
						"layout.system_controls.0.id": "System.Title",
						"layout.pages.0.label":        "Details",
					}),
					resource.TestCheckTypeSetElemNestedAttrs(tfDataNode, "work_item_types.*", map[string]string{
						"name":                        workItemTypeName,
						"customization":               "custom",
						"layout.system_controls.0.id": "System.Title",
					}),
					witp13Evidence("acceptance-data-workitemtrackingprocess-workitemtypes",
						func(c *client.AggregatedClient, s *terraform.State) (string, interface{}, error) {
							processID, err := witp13ProcessID(s)
							if err != nil {
								return "", nil, err
							}
							expand := workitemtrackingprocess.GetWorkItemTypeExpandValues.States
							wits, err := c.WorkItemTrackingProcessClient.GetProcessWorkItemTypes(context.Background(), workitemtrackingprocess.GetProcessWorkItemTypesArgs{
								ProcessId: converter.UUID(processID),
								Expand:    &expand,
							})
							return fmt.Sprintf("_apis/work/processes/%s/workItemTypes?$expand=states&api-version=7.1", processID), wits, err
						}),
				),
			},
			{
				Config:             witp13HclWorkItemTypesExpanded(workItemTypeName, processName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func witp13HclWorkItemTypesExpanded(workItemTypeName, processName string) string {
	return fmt.Sprintf(`
%s

resource "betterado_workitemtrackingprocess_workitemtype" "test" {
  name       = "%s"
  process_id = betterado_workitemtrackingprocess_process.test.id
}

data "betterado_workitemtrackingprocess_workitemtypes" "test" {
  process_id = betterado_workitemtrackingprocess_process.test.id
  depends_on = [betterado_workitemtrackingprocess_workitemtype.test]
}
`, process(processName), workItemTypeName)
}
