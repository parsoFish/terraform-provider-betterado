//go:build (all || data_workitemqueries) && !exclude_data_workitemqueries

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// witQueriesDataSourceHCL creates a query in the shared fixture project's
// "My Queries" and reads it back through the three modes of the data source.
func witQueriesDataSourceHCL(queryName, wiql string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

resource "betterado_workitemquery" "query" {
  project_id = data.betterado_project.project.id
  name       = %[2]q
  area       = "My Queries"
  wiql       = %[3]q
}

data "betterado_workitemqueries" "roots" {
  project_id = data.betterado_project.project.id
  depth      = 0
  depends_on = [betterado_workitemquery.query]
}

data "betterado_workitemqueries" "mine" {
  project_id = data.betterado_project.project.id
  depth      = 1
  depends_on = [betterado_workitemquery.query]
}

data "betterado_workitemqueries" "by_name" {
  project_id  = data.betterado_project.project.id
  name_filter = betterado_workitemquery.query.name
  top         = 5
}

data "betterado_workitemqueries" "by_id" {
  project_id = data.betterado_project.project.id
  ids        = [betterado_workitemquery.query.id]
  expand     = "all"
}
`, SharedFixtureProjectName, queryName, wiql)
}

func witQueriesCheckDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("building the ADO client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_workitemquery" {
			continue
		}
		id := res.Primary.ID
		projectID := res.Primary.Attributes["project_id"]
		err := testutils.EventuallyGone(func() error {
			_, err := clients.WorkItemTrackingClient.GetQuery(context.Background(), workitemtracking.GetQueryArgs{Project: &projectID, Query: &id})
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return fmt.Errorf("reading query %s after destroy: %w", id, err)
			}
			return fmt.Errorf("query %s still exists after destroy", id)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// witQueriesCheckWiql asserts the WIQL of the first query of a data source. The
// service normalises the keyword case of the text it stores, so the comparison
// ignores case.
func witQueriesCheckWiql(tfNode, want string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		got := res.Primary.Attributes["queries.0.wiql"]
		if !strings.EqualFold(got, want) {
			return fmt.Errorf("%s queries.0.wiql = %q, want %q (ignoring case)", tfNode, got, want)
		}
		return nil
	}
}

// witQueriesCaptureEvidence reads the query from the API and keeps the response
// as live evidence. Best-effort: it never fails the test.
func witQueriesCaptureEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		id := res.Primary.ID
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return nil //nolint:nilerr // best-effort
		}
		expand := workitemtracking.QueryExpandValues.Wiql
		q, err := clients.WorkItemTrackingClient.GetQuery(context.Background(), workitemtracking.GetQueryArgs{Project: &projectID, Query: &id, Expand: &expand})
		if err != nil || q == nil {
			return nil //nolint:nilerr // best-effort
		}
		url := fmt.Sprintf("%s/%s/_apis/wit/queries/%s?$expand=wiql&api-version=7.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, id)
		_ = testutils.CaptureLiveEvidence("acceptance-data-workitemqueries", url, q)
		return nil
	}
}

// TestAccWorkItemQueriesDataSource_Read creates a query, then reads the query
// hierarchy (roots, and one level down), searches the query by name and reads it
// by id.
func TestAccWorkItemQueriesDataSource_Read(t *testing.T) {
	queryName := testutils.GenerateResourceName()
	wiql := "SELECT [System.Id] FROM WorkItems WHERE [System.TeamProject] = @project"
	queryNode := "betterado_workitemquery.query"
	rootsNode := "data.betterado_workitemqueries.roots"
	mineNode := "data.betterado_workitemqueries.mine"
	nameNode := "data.betterado_workitemqueries.by_name"
	idNode := "data.betterado_workitemqueries.by_id"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             witQueriesCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: witQueriesDataSourceHCL(queryName, wiql),
				Check: resource.ComposeTestCheckFunc(
					// Depth 0: the two root folders only.
					resource.TestCheckResourceAttr(rootsNode, "queries.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(rootsNode, "queries.*", map[string]string{
						"name": "Shared Queries", "path": "Shared Queries", "is_folder": "true", "is_public": "true", "has_children": "true",
					}),
					resource.TestCheckTypeSetElemNestedAttrs(rootsNode, "queries.*", map[string]string{
						"name": "My Queries", "path": "My Queries", "is_folder": "true", "is_public": "false",
					}),
					// Depth 1: the new query sits below My Queries, wiql included.
					resource.TestCheckTypeSetElemNestedAttrs(mineNode, "queries.*", map[string]string{
						"name":      queryName,
						"path":      "My Queries/" + queryName,
						"is_folder": "false",
					}),
					// Search by name finds exactly that query.
					resource.TestCheckResourceAttr(nameNode, "queries.#", "1"),
					resource.TestCheckResourceAttrPair(nameNode, "queries.0.id", queryNode, "id"),
					resource.TestCheckResourceAttr(nameNode, "queries.0.name", queryName),
					resource.TestCheckResourceAttr(nameNode, "queries.0.query_type", "flat"),
					witQueriesCheckWiql(nameNode, wiql),
					// Read by id, everything expanded.
					resource.TestCheckResourceAttr(idNode, "queries.#", "1"),
					resource.TestCheckResourceAttrPair(idNode, "queries.0.id", queryNode, "id"),
					resource.TestCheckResourceAttr(idNode, "queries.0.path", "My Queries/"+queryName),
					resource.TestCheckResourceAttr(idNode, "queries.0.is_folder", "false"),
					witQueriesCheckWiql(idNode, wiql),
					resource.TestCheckResourceAttrSet(idNode, "queries.0.created_date"),
					resource.TestCheckResourceAttrSet(idNode, "queries.0.created_by"),
					witQueriesCaptureEvidence(queryNode),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             witQueriesDataSourceHCL(queryName, wiql),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}
