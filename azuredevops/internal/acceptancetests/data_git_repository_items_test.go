//go:build (all || data_git_repository_items) && !exclude_data_git_repository_items

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccGitRepositoryItems_dataSource lists the folders and files of a repository
// with a file in a sub-folder: the root level, a recursive sub-folder listing, and a
// batch of explicit paths read at a branch.
func TestAccGitRepositoryItems_dataSource(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	root := "data.betterado_git_repository_items.root"
	docs := "data.betterado_git_repository_items.docs"
	batch := "data.betterado_git_repository_items.batch"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepositoryItems(repoName, "full"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(root, "repository_id", "betterado_git_repository.test", "id"),
					resource.TestCheckResourceAttr(root, "recursion_level", "oneLevel"),
					resource.TestCheckResourceAttr(root, "items.#", "3"),
					gitListingCheckElement(root, "items", "path", "/", map[string]string{"is_folder": "true", "git_object_type": "tree"}),
					gitListingCheckElement(root, "items", "path", "/README.md", map[string]string{"is_folder": "false", "git_object_type": "blob"}),
					gitListingCheckElement(root, "items", "path", "/docs", map[string]string{"is_folder": "true", "git_object_type": "tree"}),
					gitListingCheckNoElement(root, "items", "path", "/docs/guide.md"),
					resource.TestCheckResourceAttrSet(root, "items.0.object_id"),
					resource.TestCheckResourceAttrSet(root, "items.0.commit_id"),
					resource.TestCheckResourceAttrSet(root, "items.0.url"),

					resource.TestCheckResourceAttr(docs, "recursion_level", "full"),
					resource.TestCheckResourceAttr(docs, "items.#", "2"),
					gitListingCheckElement(docs, "items", "path", "/docs/guide.md", map[string]string{"is_folder": "false", "git_object_type": "blob"}),

					resource.TestCheckResourceAttr(batch, "items.#", "2"),
					gitListingCheckElement(batch, "items", "path", "/README.md", map[string]string{"git_object_type": "blob"}),
					gitListingCheckElement(batch, "items", "path", "/docs/guide.md", map[string]string{"git_object_type": "blob"}),
					gitRepositoryItemsEvidence(root),
				),
			},
			// Idempotency: the same configuration plans to no change.
			{
				Config:             hclGitRepositoryItems(repoName, "full"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Changing the recursion level of the sub-folder listing changes the result.
			{
				Config: hclGitRepositoryItems(repoName, "none"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(docs, "recursion_level", "none"),
					resource.TestCheckResourceAttr(docs, "items.#", "1"),
					gitListingCheckElement(docs, "items", "path", "/docs", map[string]string{"is_folder": "true"}),
				),
			},
		},
	})
}

// TestAccGitRepositoryItems_dataSourceUnknownRepository checks the error for a repository that does not exist.
func TestAccGitRepositoryItems_dataSourceUnknownRepository(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

data "betterado_git_repository_items" "missing" {
  project_id    = data.betterado_project.test.id
  repository_id = "00000000-0000-0000-0000-000000000001"
}
`, SharedFixtureProjectName),
				ExpectError: regexp.MustCompile(`(?s)Items not found|Error listing items`),
			},
		},
	})
}

// TestAccGitRepositoryItems_dataSourceRejectsConflictingScope checks that scope_path and paths cannot be combined.
func TestAccGitRepositoryItems_dataSourceRejectsConflictingScope(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_git_repository_items" "bad" {
  repository_id = "repo"
  scope_path    = "/"
  paths         = ["/a"]
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)(Invalid Attribute Combination|cannot be specified when)`),
			},
		},
	})
}

func hclGitRepositoryItems(repoName, docsLevel string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_git_repository_file" "guide" {
  repository_id = betterado_git_repository.test.id
  branch        = "refs/heads/master"
  file          = "docs/guide.md"
  content       = "# guide"
}

data "betterado_git_repository_items" "root" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
  depends_on    = [betterado_git_repository_file.guide]
}

data "betterado_git_repository_items" "docs" {
  project_id      = data.betterado_project.test.id
  repository_id   = betterado_git_repository.test.id
  scope_path      = "/docs"
  recursion_level = %[3]q
  depends_on      = [betterado_git_repository_file.guide]
}

data "betterado_git_repository_items" "batch" {
  project_id      = data.betterado_project.test.id
  repository_id   = betterado_git_repository.test.id
  paths           = ["/README.md", "/docs/guide.md"]
  recursion_level = "none"
  version_type    = "branch"
  version         = "master"
  depends_on      = [betterado_git_repository_file.guide]
}
`, SharedFixtureProjectName, repoName, docsLevel)
}

// gitRepositoryItemsEvidence captures one live response for the items route.
func gitRepositoryItemsEvidence(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		items, err := clients.GitReposClient.GetItems(context.Background(), git.GetItemsArgs{
			RepositoryId: converter.String(rs.Primary.Attributes["repository_id"]),
			Project:      converter.String(rs.Primary.Attributes["project_id"]),
			ScopePath:    converter.String("/"),
		})
		if err != nil {
			return fmt.Errorf("reading items for evidence: %w", err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-git_repository_items",
			fmt.Sprintf("%s/%s/_apis/git/repositories/%s/items?scopePath=/&recursionLevel=oneLevel", os.Getenv("AZDO_ORG_SERVICE_URL"), rs.Primary.Attributes["project_id"], rs.Primary.Attributes["repository_id"]), items)
		return nil
	}
}
