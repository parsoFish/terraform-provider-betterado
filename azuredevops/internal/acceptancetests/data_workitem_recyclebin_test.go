//go:build (all || data_workitem_recyclebin) && !exclude_data_workitem_recyclebin

package acceptancetests

import (
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// hclWorkItemRecyclebinFixture creates the work item that the test then deletes.
func hclWorkItemRecyclebinFixture(title string) string {
	return witCatalogAccProject() + fmt.Sprintf(`
resource "betterado_workitem" "doomed" {
  project_id = data.betterado_project.project.id
  type       = "Issue"
  title      = %q
}
`, title)
}

// hclWorkItemRecyclebinRead is the configuration after the work item is gone:
// the whole recycle bin and, through the first entry, one deleted item.
func hclWorkItemRecyclebinRead() string {
	return witCatalogAccProject() + `
data "betterado_workitem_recyclebin" "all" {
  project_id = data.betterado_project.project.id
}

data "betterado_workitem_recyclebin" "one" {
  project_id   = data.betterado_project.project.id
  work_item_id = data.betterado_workitem_recyclebin.all.items[0].id
}
`
}

// TestAccWorkItemRecyclebinDataSource_read deletes a work item by removing it
// from the configuration, then reads it back from the recycle bin.
func TestAccWorkItemRecyclebinDataSource_read(t *testing.T) {
	title := testutils.GenerateResourceName()
	const all = "data.betterado_workitem_recyclebin.all"
	const one = "data.betterado_workitem_recyclebin.one"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWorkItemRecyclebinFixtureDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclWorkItemRecyclebinFixture(title),
				Check:  resource.TestCheckResourceAttr("betterado_workitem.doomed", "title", title),
			},
			// The work item is removed here; the data sources read the bin in the
			// next step, once the delete has been applied.
			{
				Config: hclWorkItemRecyclebinRead(),
			},
			{
				Config: hclWorkItemRecyclebinRead(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(all, "id", "data.betterado_project.project", "id"),
					witCatalogAccListHas(all, "items", "name", title),
					witCatalogAccListHas(all, "items", "type", "Issue"),
					witCatalogAccListHas(all, "items", "project", SharedFixtureProjectName),
					resource.TestCheckResourceAttrSet(all, "items.0.id"),
					resource.TestCheckResourceAttrSet(all, "items.0.deleted_by"),
					resource.TestCheckResourceAttrSet(all, "items.0.deleted_date"),
					resource.TestCheckResourceAttrSet(all, "items.0.url"),
					witCatalogAccCount(all, "items", witRecyclebinCountFromAPI),
					resource.TestCheckResourceAttr(one, "items.#", "1"),
					resource.TestCheckResourceAttrPair(one, "items.0.id", all, "items.0.id"),
					resource.TestCheckResourceAttrPair(one, "items.0.name", all, "items.0.name"),
					resource.TestCheckResourceAttrPair(one, "items.0.type", all, "items.0.type"),
					resource.TestCheckResourceAttrPair(one, "items.0.deleted_by", all, "items.0.deleted_by"),
					resource.TestCheckResourceAttrPair(one, "items.0.fields.System.Title", all, "items.0.name"),
					resource.TestCheckResourceAttrSet(one, "items.0.fields.%"),
					captureWorkItemRecyclebinEvidence(all),
				),
			},
		},
	})
}

func witRecyclebinCountFromAPI() (int, error) {
	clients, err := witCatalogAccClient()
	if err != nil {
		return 0, err
	}
	project := SharedFixtureProjectName
	refs, err := clients.WorkItemTrackingClient.GetDeletedWorkItemShallowReferences(clients.Ctx,
		workitemtracking.GetDeletedWorkItemShallowReferencesArgs{Project: &project})
	if err != nil || refs == nil {
		return 0, fmt.Errorf("GetDeletedWorkItemShallowReferences: %v", err)
	}
	return len(*refs), nil
}

// checkWorkItemRecyclebinFixtureDestroyed asserts no active work item of the
// test remains. The work item was removed from the configuration in step 2, so
// state holds none by the end; the check also covers an aborted run.
func checkWorkItemRecyclebinFixtureDestroyed(s *terraform.State) error {
	clients, err := witCatalogAccClient()
	if err != nil {
		return fmt.Errorf("building the ADO client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_workitem" {
			continue
		}
		id, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("invalid work item ID %q: %w", res.Primary.ID, err)
		}
		projectID := res.Primary.Attributes["project_id"]
		if err := testutils.EventuallyGone(func() error {
			_, err := clients.WorkItemTrackingClient.GetWorkItem(clients.Ctx, workitemtracking.GetWorkItemArgs{Project: &projectID, Id: &id})
			if err == nil {
				return fmt.Errorf("work item %d still exists after destroy", id)
			}
			if utils.ResponseWasNotFound(err) {
				return nil
			}
			return fmt.Errorf("reading work item %d after destroy: %w", id, err)
		}); err != nil {
			return err
		}
	}
	return nil
}

// captureWorkItemRecyclebinEvidence persists a live GET of the recycle bin as
// demo evidence. Best-effort: a failure never fails the test.
func captureWorkItemRecyclebinEvidence(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return nil
		}
		clients, err := witCatalogAccClient()
		if err != nil {
			return nil //nolint:nilerr
		}
		project := SharedFixtureProjectName
		refs, err := clients.WorkItemTrackingClient.GetDeletedWorkItemShallowReferences(clients.Ctx,
			workitemtracking.GetDeletedWorkItemShallowReferencesArgs{Project: &project})
		if err != nil || refs == nil {
			return nil //nolint:nilerr
		}
		url := fmt.Sprintf("%s/%s/_apis/wit/recyclebin?api-version=7.1", witCatalogAccOrgURL(), res.Primary.ID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-workitem-recyclebin", url, refs)
		return nil
	}
}
