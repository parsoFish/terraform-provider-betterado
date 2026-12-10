//go:build (all || data_workitems) && !exclude_data_workitems

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// witWorkItemsDataSourceHCL creates two work items and a saved query for them in
// the shared fixture project, and reads them through the three modes of the
// data source.
func witWorkItemsDataSourceHCL(title, queryName string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

resource "betterado_workitem" "one" {
  project_id = data.betterado_project.project.id
  type       = "Issue"
  title      = "%[2]s-one"
}

resource "betterado_workitem" "two" {
  project_id = data.betterado_project.project.id
  type       = "Issue"
  title      = "%[2]s-two"
  # Created second, so its ID is the higher one: the data source returns ascending IDs.
  depends_on = [betterado_workitem.one]
}

resource "betterado_workitemquery" "saved" {
  project_id = data.betterado_project.project.id
  name       = %[3]q
  area       = "My Queries"
  wiql       = "SELECT [System.Id] FROM WorkItems WHERE [System.TeamProject] = @project AND [System.Title] CONTAINS '%[2]s' ORDER BY [System.Id]"
}

data "betterado_workitems" "by_ids" {
  ids    = [betterado_workitem.two.id, betterado_workitem.one.id]
  fields = ["System.Title", "System.WorkItemType", "System.State"]
}

data "betterado_workitems" "by_wiql" {
  project_id = data.betterado_project.project.id
  wiql       = "SELECT [System.Id] FROM WorkItems WHERE [System.TeamProject] = @project AND [System.Title] CONTAINS '%[2]s' ORDER BY [System.Id]"
  top        = 10
  fields     = ["System.Title"]
  depends_on = [betterado_workitem.one, betterado_workitem.two]
}

data "betterado_workitems" "by_query" {
  project_id = data.betterado_project.project.id
  query_id   = betterado_workitemquery.saved.id
  expand     = "relations"
  depends_on = [betterado_workitem.one, betterado_workitem.two]
}
`, SharedFixtureProjectName, title, queryName)
}

func witWorkItemsCheckDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("building the ADO client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		switch res.Type {
		case "betterado_workitem":
			id, err := strconv.Atoi(res.Primary.ID)
			if err != nil {
				return fmt.Errorf("invalid work item ID %q: %w", res.Primary.ID, err)
			}
			projectID := res.Primary.Attributes["project_id"]
			if err := testutils.EventuallyGone(func() error {
				_, err := clients.WorkItemTrackingClient.GetWorkItem(context.Background(), workitemtracking.GetWorkItemArgs{Project: &projectID, Id: &id})
				if err != nil {
					if utils.ResponseWasNotFound(err) {
						return nil
					}
					return fmt.Errorf("reading work item %d after destroy: %w", id, err)
				}
				return fmt.Errorf("work item %d still exists after destroy", id)
			}); err != nil {
				return err
			}
		case "betterado_workitemquery":
			id := res.Primary.ID
			projectID := res.Primary.Attributes["project_id"]
			if err := testutils.EventuallyGone(func() error {
				_, err := clients.WorkItemTrackingClient.GetQuery(context.Background(), workitemtracking.GetQueryArgs{Project: &projectID, Query: &id})
				if err != nil {
					if utils.ResponseWasNotFound(err) {
						return nil
					}
					return fmt.Errorf("reading query %s after destroy: %w", id, err)
				}
				return fmt.Errorf("query %s still exists after destroy", id)
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// witWorkItemsCaptureEvidence reads the work item from the API and keeps the
// response as live evidence. Best-effort: it never fails the test.
func witWorkItemsCaptureEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		id, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return nil //nolint:nilerr // best-effort
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return nil //nolint:nilerr // best-effort
		}
		wi, err := clients.WorkItemTrackingClient.GetWorkItem(context.Background(), workitemtracking.GetWorkItemArgs{Project: &projectID, Id: &id})
		if err != nil || wi == nil {
			return nil //nolint:nilerr // best-effort
		}
		url := fmt.Sprintf("%s/%s/_apis/wit/workitems/%d?api-version=7.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, id)
		_ = testutils.CaptureLiveEvidence("acceptance-data-workitems", url, wi)
		return nil
	}
}

// TestAccWorkItemsDataSource_Read reads two work items by id, by WIQL and by a
// saved query.
func TestAccWorkItemsDataSource_Read(t *testing.T) {
	title := testutils.GenerateResourceName()
	queryName := testutils.GenerateResourceName()
	oneNode := "betterado_workitem.one"
	twoNode := "betterado_workitem.two"
	idsNode := "data.betterado_workitems.by_ids"
	wiqlNode := "data.betterado_workitems.by_wiql"
	queryNode := "data.betterado_workitems.by_query"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             witWorkItemsCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: witWorkItemsDataSourceHCL(title, queryName),
				Check: resource.ComposeTestCheckFunc(
					// By ids: ascending id order, only the requested fields.
					resource.TestCheckResourceAttr(idsNode, "work_item_ids.#", "2"),
					resource.TestCheckResourceAttr(idsNode, "work_items.#", "2"),
					resource.TestCheckResourceAttrPair(idsNode, "work_items.0.id", oneNode, "id"),
					resource.TestCheckResourceAttrPair(idsNode, "work_items.1.id", twoNode, "id"),
					resource.TestCheckResourceAttr(idsNode, "work_items.0.fields.System.Title", title+"-one"),
					resource.TestCheckResourceAttr(idsNode, "work_items.1.fields.System.Title", title+"-two"),
					resource.TestCheckResourceAttr(idsNode, "work_items.0.fields.System.WorkItemType", "Issue"),
					resource.TestCheckResourceAttrSet(idsNode, "work_items.0.fields.System.State"),
					resource.TestCheckResourceAttrSet(idsNode, "work_items.0.rev"),
					resource.TestCheckResourceAttrSet(idsNode, "work_items.0.url"),
					// By WIQL: both items, sorted by id.
					resource.TestCheckResourceAttr(wiqlNode, "work_items.#", "2"),
					resource.TestCheckResourceAttrPair(wiqlNode, "work_items.0.id", oneNode, "id"),
					resource.TestCheckResourceAttrPair(wiqlNode, "work_items.1.id", twoNode, "id"),
					resource.TestCheckResourceAttr(wiqlNode, "work_items.1.fields.System.Title", title+"-two"),
					// By saved query: same items, all fields.
					resource.TestCheckResourceAttr(queryNode, "work_items.#", "2"),
					resource.TestCheckResourceAttrPair(queryNode, "work_item_ids.0", oneNode, "id"),
					resource.TestCheckResourceAttrPair(queryNode, "work_item_ids.1", twoNode, "id"),
					resource.TestCheckResourceAttr(queryNode, "work_items.0.fields.System.Title", title+"-one"),
					resource.TestCheckResourceAttrSet(queryNode, "work_items.0.fields.System.AreaPath"),
					witWorkItemsCaptureEvidence(oneNode),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             witWorkItemsDataSourceHCL(title, queryName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}
