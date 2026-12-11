//go:build (all || data_workitem_type_categories) && !exclude_data_workitem_type_categories

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccWorkitemTypeCategoriesDataSource_Read(t *testing.T) {
	tfNode := "data.betterado_workitem_type_categories.test"
	config := witTypeAccProjectHCL() + `
data "betterado_workitem_type_categories" "test" {
  project_id = data.betterado_project.project.id
}
`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "id", "data.betterado_project.project", "id"),
					witTypeAccListAtLeast(tfNode, "categories", 5),
					witTypeAccEntryEquals(tfNode, "categories", "reference_name", "Microsoft.BugCategory", map[string]string{
						"name":                   "Bug Category",
						"default_work_item_type": "Bug",
					}),
					witTypeAccEntryListHas(tfNode, "categories", "reference_name", "Microsoft.BugCategory", "work_item_types", "Bug"),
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

func TestAccWorkitemTypeCategoriesDataSource_UnknownProject(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_workitem_type_categories" "test" {
  project_id = %q
}
`, testutils.GenerateResourceName()),
				ExpectError: witTypeAccNotFound,
			},
		},
	})
}
