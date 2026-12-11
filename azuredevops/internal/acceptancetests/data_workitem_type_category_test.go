//go:build (all || data_workitem_type_category) && !exclude_data_workitem_type_category

package acceptancetests

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccWorkitemTypeCategoryDataSource_Read(t *testing.T) {
	tfNode := "data.betterado_workitem_type_category.test"
	config := witTypeAccProjectHCL() + `
data "betterado_workitem_type_category" "test" {
  project_id     = data.betterado_project.project.id
  reference_name = "Microsoft.BugCategory"
}
`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "reference_name", "Microsoft.BugCategory"),
					resource.TestCheckResourceAttr(tfNode, "name", "Bug Category"),
					resource.TestCheckResourceAttr(tfNode, "default_work_item_type", "Bug"),
					resource.TestCheckResourceAttr(tfNode, "work_item_types.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "work_item_types.0", "Bug"),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccWorkitemTypeCategoryDataSource_UnknownCategory(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: witTypeAccProjectHCL() + `
data "betterado_workitem_type_category" "test" {
  project_id     = data.betterado_project.project.id
  reference_name = "Custom.DoesNotExistCategory"
}
`,
				ExpectError: witTypeAccNotFound,
			},
		},
	})
}
