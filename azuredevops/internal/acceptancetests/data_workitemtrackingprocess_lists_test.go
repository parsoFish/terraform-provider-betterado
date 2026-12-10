//go:build (all || data_workitemtrackingprocess_lists) && !exclude_data_workitemtrackingprocess_lists

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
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
				// The listing endpoint lags a write: create the picklist alone and
				// wait until the service lists it, so the data source read in the
				// next step does not race the service.
				Config: hclDataSourceListsFixture(listName),
				Check:  waitForListInListing(resNode),
			},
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

func hclDataSourceListsFixture(name string) string {
	return fmt.Sprintf(`
resource "betterado_workitemtrackingprocess_list" "test" {
  name         = "%s"
  type         = "integer"
  items        = ["1", "2"]
  is_suggested = true
}
`, name)
}

func hclDataSourceLists(name string) string {
	return hclDataSourceListsFixture(name) + `
data "betterado_workitemtrackingprocess_lists" "all" {
  depends_on = [betterado_workitemtrackingprocess_list.test]
}
`
}

const (
	listsListingTimeout  = 5 * time.Minute
	listsListingInterval = 5 * time.Second
)

// waitForListInListing polls the picklist listing until it includes the
// picklist created by resNode, failing with a clear error on timeout. The
// listing endpoint is eventually consistent and can stay empty for a while
// after a picklist is created.
func waitForListInListing(resNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[resNode]
		if !ok {
			return fmt.Errorf("%s not found in state", resNode)
		}
		want, err := uuid.Parse(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("%s id %q: %w", resNode, res.Primary.ID, err)
		}
		agg, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), listsListingTimeout)
		defer cancel()
		for {
			metadata, err := agg.WorkItemTrackingProcessClient.GetListsMetadata(ctx, workitemtrackingprocess.GetListsMetadataArgs{})
			if err != nil {
				return fmt.Errorf("listing picklists: %w", err)
			}
			if metadata != nil {
				for _, m := range *metadata {
					if m.Id != nil && *m.Id == want {
						return nil
					}
				}
			}
			select {
			case <-ctx.Done():
				return fmt.Errorf("picklist %s did not appear in the listing within %s", want, listsListingTimeout)
			case <-time.After(listsListingInterval):
			}
		}
	}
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
		agg, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), orgURL)
		if err != nil {
			return err
		}
		apiResponse, err := agg.WorkItemTrackingProcessClient.GetListsMetadata(context.Background(), workitemtrackingprocess.GetListsMetadataArgs{})
		if err != nil {
			return err
		}
		url := fmt.Sprintf("%s/_apis/work/processes/lists?api-version=7.1-preview.1", strings.TrimRight(orgURL, "/"))
		_ = testutils.CaptureLiveEvidence("acceptance-data-workitemtrackingprocess-lists", url, apiResponse)
		return nil
	}
}
