//go:build (all || data_workitemquery) && !exclude_data_workitemquery

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// checkWorkItemQueryDataDestroyed verifies the query the data source test
// created has been deleted.
func checkWorkItemQueryDataDestroyed(s *terraform.State) error {
	clients, err := client.GetAzdoClient(
		context.Background(),
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
	if err != nil {
		return fmt.Errorf("building ADO client: %v", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_workitemquery" {
			continue
		}
		id, projectID := res.Primary.ID, res.Primary.Attributes["project_id"]
		err := testutils.EventuallyGone(func() error {
			_, err := clients.WorkItemTrackingClient.GetQuery(context.Background(), workitemtracking.GetQueryArgs{Project: &projectID, Query: &id})
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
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

// TestAccWorkItemQueryDataSource_ByIdAndPath reads a query by id and by path
// and expects the same attributes as the resource that created it.
func TestAccWorkItemQueryDataSource_ByIdAndPath(t *testing.T) {
	name := testutils.GenerateResourceName()
	wiql := "SELECT [System.Id], [System.Title] FROM WorkItems WHERE [System.TeamProject] = @project ORDER BY [System.Title]"
	config := fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_workitemquery" "query" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
  area       = "My Queries"
  wiql       = %[3]q
}

data "betterado_workitemquery" "by_id" {
  project_id = data.betterado_project.test.id
  id         = betterado_workitemquery.query.id
}

data "betterado_workitemquery" "by_path" {
  project_id = data.betterado_project.test.id
  path       = betterado_workitemquery.query.path
}
`, SharedFixtureProjectName, name, wiql)

	checks := func(node string) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttrPair(node, "id", "betterado_workitemquery.query", "id"),
			resource.TestCheckResourceAttr(node, "name", name),
			resource.TestCheckResourceAttr(node, "path", "My Queries/"+name),
			resource.TestCheckResourceAttr(node, "is_public", "false"),
			resource.TestCheckResourceAttr(node, "query_type", "flat"),
			resource.TestCheckResourceAttr(node, "columns.#", "2"),
			resource.TestCheckResourceAttr(node, "columns.1", "System.Title"),
			resource.TestCheckResourceAttr(node, "sort_columns.#", "1"),
			resource.TestCheckResourceAttr(node, "sort_columns.0.field", "System.Title"),
			resource.TestCheckResourceAttr(node, "sort_columns.0.descending", "false"),
			resource.TestCheckResourceAttr(node, "is_invalid_syntax", "false"),
			resource.TestCheckResourceAttrSet(node, "wiql"),
			resource.TestCheckResourceAttrSet(node, "clauses"),
			resource.TestCheckResourceAttrSet(node, "created_by"),
			resource.TestCheckResourceAttrSet(node, "created_date"),
			resource.TestCheckResourceAttrSet(node, "last_modified_by"),
			resource.TestCheckResourceAttrSet(node, "last_modified_date"),
		)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWorkItemQueryDataDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					checks("data.betterado_workitemquery.by_id"),
					checks("data.betterado_workitemquery.by_path"),
				),
			},
		},
	})
}

// TestAccWorkItemQueryDataSource_NeedsIdOrPath rejects a configuration with
// neither id nor path.
func TestAccWorkItemQueryDataSource_NeedsIdOrPath(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

data "betterado_workitemquery" "none" {
  project_id = data.betterado_project.test.id
}
`, SharedFixtureProjectName),
				ExpectError: regexp.MustCompile(`(?s)id.*path`),
			},
		},
	})
}
