//go:build (all || data_workitemtrackingprocess_behavior) && !exclude_data_workitemtrackingprocess_behavior

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// behaviorAccSystemRequirement is the Stories backlog behavior every inherited
// Agile process carries.
const behaviorAccSystemRequirement = "System.RequirementBacklogBehavior"

func TestAccWorkitemtrackingprocessBehavior_DataSource_Get(t *testing.T) {
	processName := testutils.GenerateResourceName()
	behaviorName := testutils.GenerateWorkItemTypeName()
	resNode := "betterado_workitemtrackingprocess_behavior.test"
	customNode := "data.betterado_workitemtrackingprocess_behavior.custom"
	systemNode := "data.betterado_workitemtrackingprocess_behavior.system"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             behaviorAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclDataSourceBehavior(processName, behaviorName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(customNode, "id", resNode, "id"),
					resource.TestCheckResourceAttrPair(customNode, "reference_name", resNode, "reference_name"),
					resource.TestCheckResourceAttr(customNode, "name", behaviorName),
					resource.TestCheckResourceAttr(customNode, "color", "AA5500"),
					resource.TestCheckResourceAttr(customNode, "customization", "custom"),
					resource.TestCheckResourceAttr(customNode, "inherits_behavior_ref_name", behaviorAccParent),
					resource.TestCheckResourceAttrPair(customNode, "rank", resNode, "rank"),
					resource.TestCheckResourceAttr(customNode, "expand", "combinedFields"),
					resource.TestCheckResourceAttr(customNode, "fields.#", "1"),
					resource.TestCheckResourceAttr(customNode, "fields.0.reference_name", "Microsoft.VSTS.Common.StackRank"),

					resource.TestCheckResourceAttr(systemNode, "name", "Stories"),
					resource.TestCheckResourceAttr(systemNode, "description", "Requirement level backlog and board"),
					resource.TestCheckResourceAttr(systemNode, "customization", "inherited"),
					resource.TestCheckResourceAttr(systemNode, "inherits_behavior_ref_name", "System.OrderedBehavior"),
					resource.TestCheckResourceAttrSet(systemNode, "color"),
					resource.TestCheckResourceAttrSet(systemNode, "rank"),
					resource.TestCheckResourceAttr(systemNode, "expand", "none"),
					resource.TestCheckResourceAttr(systemNode, "fields.#", "0"),
					behaviorAccCaptureEvidence(resNode),
				),
			},
			{
				Config:             hclDataSourceBehavior(processName, behaviorName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccWorkitemtrackingprocessBehavior_DataSource_NotFound(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_workitemtrackingprocess_behavior" "test" {
  process_id     = "%s"
  reference_name = "Custom.DoesNotExist%s"
}
`, agileSystemProcessTypeId, uuid.NewString()[:8]),
				ExpectError: regexpNotFound,
			},
		},
	})
}

func hclDataSourceBehavior(processName, behaviorName string) string {
	return fmt.Sprintf(`
%s

resource "betterado_workitemtrackingprocess_behavior" "test" {
  process_id                 = betterado_workitemtrackingprocess_process.test.id
  name                       = "%s"
  color                      = "AA5500"
  inherits_behavior_ref_name = "%s"
}

data "betterado_workitemtrackingprocess_behavior" "custom" {
  process_id     = betterado_workitemtrackingprocess_process.test.id
  reference_name = betterado_workitemtrackingprocess_behavior.test.reference_name
}

data "betterado_workitemtrackingprocess_behavior" "system" {
  process_id     = betterado_workitemtrackingprocess_process.test.id
  reference_name = "%s"
  expand         = "none"
}
`, process(processName), behaviorName, behaviorAccParent, behaviorAccSystemRequirement)
}
