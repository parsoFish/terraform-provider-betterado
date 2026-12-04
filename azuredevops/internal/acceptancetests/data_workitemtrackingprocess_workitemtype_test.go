//go:build (all || data_source_workitemtrackingprocess_workitemtype) && !exclude_data_source_workitemtrackingprocess_workitemtype

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccWorkitemtrackingprocessWorkItemType_DataSource_Get(t *testing.T) {
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	tfResourceNode := "betterado_workitemtrackingprocess_workitemtype.test"
	tfDataNode := "data.betterado_workitemtrackingprocess_workitemtype.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWorkItemTypeDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclDataSourceWorkItemType(workItemTypeName, processName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfDataNode, "id", tfResourceNode, "id"),
					resource.TestCheckResourceAttrPair(tfDataNode, "process_id", tfResourceNode, "process_id"),
					resource.TestCheckResourceAttrPair(tfDataNode, "reference_name", tfResourceNode, "id"),
					resource.TestCheckResourceAttrPair(tfDataNode, "name", tfResourceNode, "name"),
					resource.TestCheckResourceAttrPair(tfDataNode, "description", tfResourceNode, "description"),
					resource.TestCheckResourceAttrPair(tfDataNode, "color", tfResourceNode, "color"),
					resource.TestCheckResourceAttrPair(tfDataNode, "icon", tfResourceNode, "icon"),
					resource.TestCheckResourceAttrPair(tfDataNode, "is_enabled", tfResourceNode, "is_enabled"),
					resource.TestCheckResourceAttrPair(tfDataNode, "url", tfResourceNode, "url"),
					resource.TestCheckResourceAttrPair(tfDataNode, "customization", tfResourceNode, "customization"),
					resource.TestCheckResourceAttrPair(tfDataNode, "states.#", tfResourceNode, "states.#"),
					resource.TestCheckResourceAttrPair(tfDataNode, "states.0.id", tfResourceNode, "states.0.id"),
					resource.TestCheckResourceAttrPair(tfDataNode, "behaviors.#", tfResourceNode, "behaviors.#"),
					resource.TestCheckResourceAttrPair(tfDataNode, "layout.pages.#", tfResourceNode, "pages.#"),
					resource.TestCheckResourceAttrPair(tfDataNode, "layout.pages.0.id", tfResourceNode, "pages.0.id"),
					resource.TestCheckResourceAttrPair(tfDataNode, "layout.system_controls.#", tfResourceNode, "layout.system_controls.#"),
					resource.TestCheckResourceAttrPair(tfDataNode, "layout.extensions.#", tfResourceNode, "layout.extensions.#"),
					captureWorkItemTypeEvidence(tfResourceNode),
				),
			},
			{
				Config:             hclDataSourceWorkItemType(workItemTypeName, processName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclDataSourceWorkItemType(workItemTypeName string, processName string) string {
	proc := process(processName)
	return fmt.Sprintf(`
%s

resource "betterado_workitemtrackingprocess_workitemtype" "test" {
  name        = "%s"
  process_id  = betterado_workitemtrackingprocess_process.test.id
  description = "Test work item type"
}

data "betterado_workitemtrackingprocess_workitemtype" "test" {
  process_id     = betterado_workitemtrackingprocess_workitemtype.test.process_id
  reference_name = betterado_workitemtrackingprocess_workitemtype.test.reference_name
}
`, proc, workItemTypeName)
}

// TestAccWorkitemtrackingprocessWorkItemType_DataSource_System reads an inherited system work
// item type of the Agile process: nothing is created, so the layout, states and behaviors it
// shows are the ones a configuration needs to look up (page, group and control ids, states).
func TestAccWorkitemtrackingprocessWorkItemType_DataSource_System(t *testing.T) {
	tfDataNode := "data.betterado_workitemtrackingprocess_workitemtype.system"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSourceSystemWorkItemType(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfDataNode, "customization", "system"),
					resource.TestCheckResourceAttr(tfDataNode, "reference_name", "Microsoft.VSTS.WorkItemTypes.Epic"),
					resource.TestCheckResourceAttr(tfDataNode, "behaviors.#", "1"),
					resource.TestCheckResourceAttr(tfDataNode, "behaviors.0.behavior_id", "Microsoft.VSTS.Agile.EpicBacklogBehavior"),
					resource.TestCheckResourceAttr(tfDataNode, "behaviors.0.is_default", "true"),
					resource.TestCheckResourceAttrSet(tfDataNode, "behaviors.0.is_legacy_default"),
					resource.TestCheckResourceAttrSet(tfDataNode, "states.#"),
					resource.TestCheckResourceAttrSet(tfDataNode, "states.0.id"),
					resource.TestCheckResourceAttrSet(tfDataNode, "states.0.name"),
					resource.TestCheckResourceAttr(tfDataNode, "states.0.customization_type", "system"),
					resource.TestCheckResourceAttrSet(tfDataNode, "layout.pages.#"),
					resource.TestCheckResourceAttr(tfDataNode, "layout.pages.0.inherited", "true"),
					resource.TestCheckResourceAttr(tfDataNode, "layout.pages.0.visible", "true"),
					resource.TestCheckResourceAttr(tfDataNode, "layout.pages.0.locked", "false"),
					resource.TestCheckResourceAttrSet(tfDataNode, "layout.pages.0.label"),
					resource.TestCheckResourceAttrSet(tfDataNode, "layout.pages.0.order"),
					resource.TestCheckResourceAttrSet(tfDataNode, "layout.pages.0.sections.0.groups.0.label"),
					resource.TestCheckResourceAttrSet(tfDataNode, "layout.pages.0.sections.0.groups.0.visible"),
					resource.TestCheckResourceAttrSet(tfDataNode, "layout.pages.0.sections.0.groups.0.controls.0.control_type"),
					resource.TestCheckResourceAttrSet(tfDataNode, "layout.pages.0.id"),
					resource.TestCheckResourceAttrSet(tfDataNode, "layout.pages.0.sections.0.id"),
					resource.TestCheckResourceAttrSet(tfDataNode, "layout.pages.0.sections.0.groups.0.id"),
					resource.TestCheckResourceAttrSet(tfDataNode, "layout.pages.0.sections.0.groups.0.controls.0.id"),
					resource.TestCheckResourceAttr(tfDataNode, "layout.system_controls.0.id", "System.Title"),
					resource.TestCheckResourceAttrSet(tfDataNode, "layout.extensions.#"),
				),
			},
			{
				Config:             hclDataSourceSystemWorkItemType(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclDataSourceSystemWorkItemType() string {
	return fmt.Sprintf(`
data "betterado_workitemtrackingprocess_workitemtype" "system" {
  process_id     = "%s"
  reference_name = "Microsoft.VSTS.WorkItemTypes.Epic"
}
`, agileSystemProcessTypeId)
}
