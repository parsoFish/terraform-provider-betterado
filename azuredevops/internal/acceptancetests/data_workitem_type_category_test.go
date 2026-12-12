//go:build (all || data_workitem_type_category) && !exclude_data_workitem_type_category

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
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
					checkWorkitemTypeCategoryReadBack(tfNode),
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

// checkWorkitemTypeCategoryReadBack reads the category straight from the API and fails when the
// data source is not in the state, the client cannot be built or the read fails.
func checkWorkitemTypeCategoryReadBack(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		agg, err := witTypeAccClient()
		if err != nil {
			return err
		}
		project := res.Primary.Attributes["project_id"]
		category := res.Primary.Attributes["reference_name"]
		_, err = agg.WorkItemTrackingClient.GetWorkItemTypeCategory(context.Background(), workitemtracking.GetWorkItemTypeCategoryArgs{Project: &project, Category: &category})
		if err != nil {
			return err
		}
		return nil
	}
}
