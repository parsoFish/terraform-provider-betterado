//go:build (all || data_workitemtrackingprocess_list) && !exclude_data_workitemtrackingprocess_list

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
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
					captureListDataSourceEvidence(tfNode),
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

// captureListDataSourceEvidence reads the picklist back from the API and
// records the response next to the data source's own read.
func captureListDataSourceEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		listID, err := uuid.Parse(res.Primary.ID)
		if err != nil {
			return err
		}
		orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
		agg, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), orgURL)
		if err != nil {
			return err
		}
		apiResponse, err := agg.WorkItemTrackingProcessClient.GetList(context.Background(), workitemtrackingprocess.GetListArgs{ListId: &listID})
		if err != nil {
			return err
		}
		url := fmt.Sprintf("%s/_apis/work/processes/lists/%s?api-version=7.1-preview.1", strings.TrimRight(orgURL, "/"), listID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-workitemtrackingprocess-list", url, apiResponse)
		return nil
	}
}
