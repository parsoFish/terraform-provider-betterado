//go:build (all || resource_workitemquery) && !exclude_resource_workitemquery

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// getQueryDirectClient builds an AggregatedClient directly from AZDO env vars for
// use in CheckDestroy and evidence helpers (ProtoV6ProviderFactories does not expose Meta).
func getQueryDirectClient() (*client.AggregatedClient, error) {
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(pat), orgURL)
}

// checkQueryDestroyed verifies all betterado_workitemquery resources in state have
// been deleted from ADO after a destroy step.
func checkQueryDestroyed(s *terraform.State) error {
	clients, err := getQueryDirectClient()
	if err != nil {
		return fmt.Errorf("checkQueryDestroyed: failed to build ADO client: %v", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_workitemquery" {
			continue
		}
		id := res.Primary.ID
		projectID := res.Primary.Attributes["project_id"]
		err := testutils.EventuallyGone(func() error {
			_, err := clients.WorkItemTrackingClient.GetQuery(context.Background(), workitemtracking.GetQueryArgs{
				Project: &projectID,
				Query:   &id,
			})
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil // expected
				}
				return fmt.Errorf("error reading query %s after destroy: %v", id, err)
			}
			return fmt.Errorf("query %s still exists after destroy", id)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// captureQueryEvidence performs a live API GET of the created query and persists
// the response as forge demo live-evidence. Best-effort: failure never fails the test.
func captureQueryEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		id := res.Primary.ID
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getQueryDirectClient()
		if err != nil {
			return nil //nolint:nilerr // best-effort
		}
		q, err := clients.WorkItemTrackingClient.GetQuery(context.Background(), workitemtracking.GetQueryArgs{
			Project: &projectID,
			Query:   &id,
		})
		if err != nil || q == nil {
			return nil //nolint:nilerr // best-effort
		}
		orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
		if len(orgURL) > 0 && orgURL[len(orgURL)-1] == '/' {
			orgURL = orgURL[:len(orgURL)-1]
		}
		url := fmt.Sprintf("%s/%s/_apis/wit/queries/%s?api-version=7.1", orgURL, projectID, id)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-workitemquery", url, q)
		return nil
	}
}

// workItemQueryFlatWiql is a flat query used by most tests of this resource.
const workItemQueryFlatWiql = "SELECT [System.Id] FROM WorkItems WHERE [System.TeamProject] = @project"

// workItemQueryRememberID stores the id of the resource so a later step can
// assert an update or a move kept the same query.
func workItemQueryRememberID(tfNode string, id *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		*id = res.Primary.ID
		return nil
	}
}

// workItemQuerySameID asserts the resource still has the remembered id.
func workItemQuerySameID(tfNode string, id *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		if res.Primary.ID != *id {
			return fmt.Errorf("query was replaced: id %s, want %s", res.Primary.ID, *id)
		}
		return nil
	}
}

// TestAccWorkItemQuery_UnderArea creates a work item query under "My Queries" in the
// shared fixture project, reads every attribute back, captures live evidence,
// verifies idempotency, renames it and changes its WIQL in place, imports it,
// then destroys.
func TestAccWorkItemQuery_UnderArea(t *testing.T) {
	queryName := testutils.GenerateResourceName()
	renamed := testutils.GenerateResourceName()
	updatedWiql := workItemQueryFlatWiql + " AND [System.WorkItemType] = 'Bug'"
	tfNode := "betterado_workitemquery.query"
	var id string

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkQueryDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclWorkItemQueryShared(queryName, workItemQueryFlatWiql),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrSet(tfNode, "project_id"),
					resource.TestCheckResourceAttr(tfNode, "name", queryName),
					resource.TestCheckResourceAttr(tfNode, "wiql", workItemQueryFlatWiql),
					resource.TestCheckResourceAttr(tfNode, "area", "My Queries"),
					resource.TestCheckResourceAttr(tfNode, "path", "My Queries/"+queryName),
					resource.TestCheckResourceAttr(tfNode, "is_deleted", "false"),
					resource.TestCheckResourceAttr(tfNode, "is_public", "false"),
					resource.TestCheckResourceAttr(tfNode, "query_type", "flat"),
					resource.TestCheckNoResourceAttr(tfNode, "filter_options"),
					resource.TestCheckNoResourceAttr(tfNode, "query_recursion_option"),
					resource.TestCheckResourceAttr(tfNode, "is_invalid_syntax", "false"),
					resource.TestCheckResourceAttrSet(tfNode, "clauses"),
					resource.TestCheckNoResourceAttr(tfNode, "link_clauses"),
					resource.TestCheckNoResourceAttr(tfNode, "source_clauses"),
					resource.TestCheckNoResourceAttr(tfNode, "target_clauses"),
					resource.TestCheckResourceAttrSet(tfNode, "created_by"),
					resource.TestCheckResourceAttrSet(tfNode, "created_date"),
					resource.TestCheckResourceAttrSet(tfNode, "last_modified_by"),
					resource.TestCheckResourceAttrSet(tfNode, "last_modified_date"),
					captureQueryEvidence(tfNode),
					workItemQueryRememberID(tfNode, &id),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclWorkItemQueryShared(queryName, workItemQueryFlatWiql),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Rename and change the WIQL: updated in place.
			{
				Config: hclWorkItemQueryShared(renamed, updatedWiql),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", renamed),
					resource.TestCheckResourceAttr(tfNode, "wiql", updatedWiql),
					resource.TestCheckResourceAttr(tfNode, "path", "My Queries/"+renamed),
					resource.TestCheckResourceAttrSet(tfNode, "clauses"),
					workItemQuerySameID(tfNode, &id),
				),
			},
			{
				Config:             hclWorkItemQueryShared(renamed, updatedWiql),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(tfNode),
				// The service lowercases WIQL keywords, so an import reads
				// "select ... from ..." where the configuration says "SELECT ... FROM".
				ImportStateVerifyIgnore: []string{"wiql"},
				ImportStateCheck:        workItemQueryImportedWiql(updatedWiql),
			},
		},
	})
}

// workItemQueryImportedWiql asserts the imported query carries the WIQL, up to
// the keyword case the service normalises.
func workItemQueryImportedWiql(want string) resource.ImportStateCheckFunc {
	return func(states []*terraform.InstanceState) error {
		if len(states) != 1 {
			return fmt.Errorf("imported %d instances, want 1", len(states))
		}
		got := states[0].Attributes["wiql"]
		if !strings.EqualFold(got, want) {
			return fmt.Errorf("imported wiql %q, want %q (ignoring case)", got, want)
		}
		return nil
	}
}

// hclWorkItemQueryShared creates a work item query in the PERSISTENT shared fixture project
// (SharedFixtureProjectName) to avoid the 1000-project ADO org cap.
func hclWorkItemQueryShared(queryName, wiql string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_workitemquery" "query" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
  area       = "My Queries"
  wiql       = %[3]q
}
`, SharedFixtureProjectName, queryName, wiql)
}
