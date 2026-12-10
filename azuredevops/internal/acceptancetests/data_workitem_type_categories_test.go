//go:build (all || data_workitem_type_categories) && !exclude_data_workitem_type_categories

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
					captureWorkitemTypeCategoriesEvidence(tfNode),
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

// captureWorkitemTypeCategoriesEvidence records what the service returns for
// the project's work item type categories.
func captureWorkitemTypeCategoriesEvidence(tfNode string) resource.TestCheckFunc {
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
		apiResponse, err := agg.WorkItemTrackingClient.GetWorkItemTypeCategories(context.Background(), workitemtracking.GetWorkItemTypeCategoriesArgs{Project: &project})
		if err != nil {
			return err
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-workitem-type-categories", witTypeAccAPIURL("wit/workitemtypecategories?api-version=7.1-preview.2"), apiResponse)
		return nil
	}
}
