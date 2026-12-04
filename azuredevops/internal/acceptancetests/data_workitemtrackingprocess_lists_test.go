//go:build (all || data_workitemtrackingprocess_lists) && !exclude_data_workitemtrackingprocess_lists

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

func TestAccWorkitemtrackingprocessLists_DataSource_All(t *testing.T) {
	listName := testutils.GenerateResourceName()
	resNode := "betterado_workitemtrackingprocess_list.test"
	tfNode := "data.betterado_workitemtrackingprocess_lists.all"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy: func(s *terraform.State) error {
			return testutils.EventuallyGone(func() error { return checkListDestroyed(s) })
		},
		Steps: []resource.TestStep{
			{
				Config: hclDataSourceLists(listName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					checkNestedListHasAtLeast(tfNode, "lists", 1),
					checkListsContains(tfNode, resNode, listName),
					captureListsDataSourceEvidence(),
				),
			},
			{
				Config:             hclDataSourceLists(listName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclDataSourceLists(name string) string {
	return fmt.Sprintf(`
resource "betterado_workitemtrackingprocess_list" "test" {
  name         = "%s"
  type         = "integer"
  items        = ["1", "2"]
  is_suggested = true
}

data "betterado_workitemtrackingprocess_lists" "all" {
  depends_on = [betterado_workitemtrackingprocess_list.test]
}
`, name)
}

// checkListsContains asserts the picklist created by resNode appears in the
// data source with the metadata that was configured.
func checkListsContains(tfNode, resNode, listName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[resNode]
		if !ok {
			return fmt.Errorf("%s not found in state", resNode)
		}
		return checkNestedListEntry(tfNode, "lists", "id", res.Primary.ID, map[string]string{
			"name":         listName,
			"type":         "integer",
			"is_suggested": "true",
			"url":          res.Primary.Attributes["url"],
		})(s)
	}
}

// captureListsDataSourceEvidence records the metadata listing the API returns.
func captureListsDataSourceEvidence() resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
		agg, err := client.GetAzdoClient(azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), orgURL)
		if err != nil {
			return err
		}
		apiResponse, err := agg.WorkItemTrackingProcessClient.GetListsMetadata(agg.Ctx, workitemtrackingprocess.GetListsMetadataArgs{})
		if err != nil {
			return err
		}
		url := fmt.Sprintf("%s/_apis/work/processes/lists?api-version=7.1-preview.1", strings.TrimRight(orgURL, "/"))
		_ = testutils.CaptureLiveEvidence("acceptance-data-workitemtrackingprocess-lists", url, apiResponse)
		return nil
	}
}
