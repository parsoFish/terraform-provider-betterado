//go:build (all || data_workitemtrackingprocess_workitemtype_behavior) && !exclude_data_workitemtrackingprocess_workitemtype_behavior

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func witTypeBehaviorAccDataHCL(processName, witName string) string {
	return witTypeBehaviorAccHCL(processName, witName, true, true) + `
data "betterado_workitemtrackingprocess_workitemtype_behavior" "test" {
  process_id        = betterado_workitemtrackingprocess_workitemtype_behavior.test.process_id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype_behavior.test.work_item_type_id
  behavior_ref_name = betterado_workitemtrackingprocess_workitemtype_behavior.test.behavior_ref_name
}
`
}

// Serial: it marks a work item type default, see the resource test.
func TestAccWorkitemtrackingprocessWorkItemTypeBehavior_DataSource_Get(t *testing.T) {
	testutils.LockSharedObjects(t)
	processName := testutils.GenerateResourceName()
	witName := testutils.GenerateWorkItemTypeName()
	tfResourceNode := "betterado_workitemtrackingprocess_workitemtype_behavior.test"
	tfDataNode := "data.betterado_workitemtrackingprocess_workitemtype_behavior.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWorkItemTypeDestroyed,
		Steps: []resource.TestStep{
			{
				Config: witTypeBehaviorAccDataHCL(processName, witName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfDataNode, "id", tfResourceNode, "id"),
					resource.TestCheckResourceAttrPair(tfDataNode, "process_id", tfResourceNode, "process_id"),
					resource.TestCheckResourceAttrPair(tfDataNode, "work_item_type_id", tfResourceNode, "work_item_type_id"),
					resource.TestCheckResourceAttr(tfDataNode, "behavior_ref_name", witTypeBehaviorAccBehavior),
					resource.TestCheckResourceAttr(tfDataNode, "is_default", "true"),
					resource.TestCheckResourceAttrSet(tfDataNode, "is_legacy_default"),
					resource.TestCheckResourceAttrSet(tfDataNode, "url"),
				),
			},
		},
	})
}

// A behavior the work item type is not associated with is an error, not an empty result.
func TestAccWorkitemtrackingprocessWorkItemTypeBehavior_DataSource_NotAssociated(t *testing.T) {
	processName := testutils.GenerateResourceName()
	witName := testutils.GenerateWorkItemTypeName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWorkItemTypeDestroyed,
		Steps: []resource.TestStep{
			{
				Config: witTypeBehaviorAccHCL(processName, witName, false, false) + fmt.Sprintf(`
data "betterado_workitemtrackingprocess_workitemtype_behavior" "test" {
  process_id        = betterado_workitemtrackingprocess_process.test.id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype.test.reference_name
  behavior_ref_name = "%s"
}
`, witTypeBehaviorAccBehavior),
				ExpectError: regexp.MustCompile(`(?s)Not found.*is not associated`),
			},
		},
	})
}
