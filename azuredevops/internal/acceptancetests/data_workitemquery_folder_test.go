//go:build (all || data_workitemquery_folder) && !exclude_data_workitemquery_folder

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccWorkItemQueryFolderDataSource_ByIDAndPath reads one folder by id and by path and
// expects both to describe the resource that created it, including a child query.
func TestAccWorkItemQueryFolderDataSource_ByIDAndPath(t *testing.T) {
	folderName := testutils.GenerateResourceName()
	queryName := testutils.GenerateResourceName()
	resNode := "betterado_workitemquery_folder.folder"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkQueryFolderDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclWorkItemQueryFolderDataSources(folderName, queryName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.betterado_workitemquery_folder.by_id", "id", resNode, "id"),
					resource.TestCheckResourceAttr("data.betterado_workitemquery_folder.by_id", "name", folderName),
					resource.TestCheckResourceAttr("data.betterado_workitemquery_folder.by_id", "path", "My Queries/"+folderName),
					resource.TestCheckResourceAttr("data.betterado_workitemquery_folder.by_id", "is_public", "false"),
					resource.TestCheckResourceAttr("data.betterado_workitemquery_folder.by_id", "is_deleted", "false"),
					resource.TestCheckResourceAttrSet("data.betterado_workitemquery_folder.by_id", "created_by"),
					resource.TestCheckResourceAttrSet("data.betterado_workitemquery_folder.by_id", "created_date"),
					resource.TestCheckResourceAttrSet("data.betterado_workitemquery_folder.by_id", "last_modified_by"),
					resource.TestCheckResourceAttrSet("data.betterado_workitemquery_folder.by_id", "last_modified_date"),
					resource.TestCheckResourceAttrPair("data.betterado_workitemquery_folder.by_path", "id", resNode, "id"),
					resource.TestCheckResourceAttr("data.betterado_workitemquery_folder.by_path", "name", folderName),
					resource.TestCheckResourceAttr("data.betterado_workitemquery_folder.by_path", "has_children", "true"),
					resource.TestCheckResourceAttr("data.betterado_workitemquery_folder.by_path", "children.#", "1"),
					resource.TestCheckResourceAttr("data.betterado_workitemquery_folder.by_path", "children.0.name", queryName),
					resource.TestCheckResourceAttr("data.betterado_workitemquery_folder.by_path", "children.0.is_folder", "false"),
				),
			},
		},
	})
}

// TestAccWorkItemQueryFolderDataSource_RequiresIDOrPath rejects a configuration naming neither.
func TestAccWorkItemQueryFolderDataSource_RequiresIDOrPath(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_project" "test" {
  name = %q
}

data "betterado_workitemquery_folder" "none" {
  project_id = data.betterado_project.test.id
}
`, SharedFixtureProjectName),
				ExpectError: regexp.MustCompile(`Exactly one of these attributes`),
			},
		},
	})
}

// hclWorkItemQueryFolderDataSources creates a folder holding one query and reads the folder
// back by id and by path. The query is a dependency of the by-path read so the folder
// already lists it when the data source is read.
func hclWorkItemQueryFolderDataSources(folderName, queryName string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_workitemquery_folder" "folder" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
  area       = "My Queries"
}

resource "betterado_workitemquery" "query" {
  project_id = data.betterado_project.test.id
  name       = %[3]q
  parent_id  = betterado_workitemquery_folder.folder.id
  wiql       = "SELECT [System.Id] FROM WorkItems WHERE [System.TeamProject] = @project"
}

data "betterado_workitemquery_folder" "by_id" {
  project_id = data.betterado_project.test.id
  id         = betterado_workitemquery_folder.folder.id
}

data "betterado_workitemquery_folder" "by_path" {
  project_id = data.betterado_project.test.id
  path       = "My Queries/${betterado_workitemquery_folder.folder.name}"
  depends_on = [betterado_workitemquery.query]
}
`, SharedFixtureProjectName, folderName, queryName)
}
