//go:build (all || data_workitemtrackingprocess_list) && !exclude_data_workitemtrackingprocess_list

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccWorkitemtrackingprocessList_DataSource_Get(t *testing.T) {
	listName := testutils.GenerateResourceName()
	resNode := "betterado_workitemtrackingprocess_list.test"
	tfNode := "data.betterado_workitemtrackingprocess_list.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy: func(s *terraform.State) error {
			return testutils.EventuallyGone(func() error { return checkListDestroyed(s) })
		},
		Steps: []resource.TestStep{
			{
				Config: hclDataSourceList(listName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "id", resNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "name", listName),
					resource.TestCheckResourceAttr(tfNode, "type", "string"),
					resource.TestCheckResourceAttr(tfNode, "is_suggested", "true"),
					resource.TestCheckResourceAttr(tfNode, "items.#", "3"),
					resource.TestCheckResourceAttr(tfNode, "items.0", "Red"),
					resource.TestCheckResourceAttr(tfNode, "items.1", "Green"),
					resource.TestCheckResourceAttr(tfNode, "items.2", "Blue"),
					resource.TestCheckResourceAttrPair(tfNode, "url", resNode, "url"),
				),
			},
			{
				Config:             hclDataSourceList(listName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccWorkitemtrackingprocessList_DataSource_NotFound(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_workitemtrackingprocess_list" "test" {
  id = "%s"
}
`, uuid.NewString()),
				ExpectError: regexpNotFound,
			},
		},
	})
}

func hclDataSourceList(name string) string {
	return fmt.Sprintf(`
resource "betterado_workitemtrackingprocess_list" "test" {
  name         = "%s"
  items        = ["Red", "Green", "Blue"]
  is_suggested = true
}

data "betterado_workitemtrackingprocess_list" "test" {
  id = betterado_workitemtrackingprocess_list.test.id
}
`, name)
}
