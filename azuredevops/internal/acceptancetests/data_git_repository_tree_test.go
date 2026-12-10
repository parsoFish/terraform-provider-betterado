//go:build (all || data_git_repository_tree) && !exclude_data_git_repository_tree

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

// TestAccGitRepositoryTree_dataSource reads the root tree of a repository by the
// object ID the items data source reports, then the same tree recursively.
func TestAccGitRepositoryTree_dataSource(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	tree := "data.betterado_git_repository_tree.root"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepositoryTree(repoName, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tree, "repository_id", "betterado_git_repository.test", "id"),
					resource.TestCheckResourceAttrSet(tree, "object_id"),
					resource.TestCheckResourceAttrSet(tree, "url"),
					resource.TestCheckResourceAttrSet(tree, "size"),
					resource.TestCheckResourceAttr(tree, "tree_entries.#", "2"),
					gitListingCheckElement(tree, "tree_entries", "relative_path", "README.md", map[string]string{"git_object_type": "blob", "mode": "100644"}),
					gitListingCheckElement(tree, "tree_entries", "relative_path", "docs", map[string]string{"git_object_type": "tree"}),
					gitListingCheckNoElement(tree, "tree_entries", "relative_path", "docs/guide.md"),
					resource.TestMatchResourceAttr(tree, "tree_entries.0.object_id", regexp.MustCompile(`^[0-9a-f]{40}$`)),
					gitRepositoryTreeEvidence(tree),
				),
			},
			// Idempotency: the same configuration plans to no change.
			{
				Config:             hclGitRepositoryTree(repoName, false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Recursion adds the entries of the sub-folder.
			{
				Config: hclGitRepositoryTree(repoName, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tree, "recursive", "true"),
					resource.TestCheckResourceAttr(tree, "tree_entries.#", "3"),
					gitListingCheckElement(tree, "tree_entries", "relative_path", "docs/guide.md", map[string]string{"git_object_type": "blob"}),
				),
			},
		},
	})
}

// TestAccGitRepositoryTree_dataSourceUnknownTree checks the error for a tree that does not exist.
func TestAccGitRepositoryTree_dataSourceUnknownTree(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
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

data "betterado_git_repository_tree" "missing" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
  object_id     = "0123456789abcdef0123456789abcdef01234567"
}
`, SharedFixtureProjectName, repoName),
				ExpectError: regexp.MustCompile(`(?s)Tree not found|Error reading tree`),
			},
		},
	})
}

func hclGitRepositoryTree(repoName string, recursive bool) string {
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
  project_id      = data.betterado_project.test.id
  repository_id   = betterado_git_repository.test.id
  scope_path      = "/"
  recursion_level = "none"
  depends_on      = [betterado_git_repository_file.guide]
}

data "betterado_git_repository_tree" "root" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
  object_id     = [for i in data.betterado_git_repository_items.root.items : i.object_id if i.path == "/"][0]
  recursive     = %[3]t
}
`, SharedFixtureProjectName, repoName, recursive)
}

// gitRepositoryTreeEvidence captures one live response for the tree route.
func gitRepositoryTreeEvidence(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		tree, err := clients.GitReposClient.GetTree(context.Background(), git.GetTreeArgs{
			RepositoryId: converter.String(rs.Primary.Attributes["repository_id"]),
			Project:      converter.String(rs.Primary.Attributes["project_id"]),
			Sha1:         converter.String(rs.Primary.Attributes["object_id"]),
		})
		if err != nil {
			return fmt.Errorf("reading tree for evidence: %w", err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-git_repository_tree",
			fmt.Sprintf("%s/%s/_apis/git/repositories/%s/trees/%s", os.Getenv("AZDO_ORG_SERVICE_URL"), rs.Primary.Attributes["project_id"], rs.Primary.Attributes["repository_id"], rs.Primary.Attributes["object_id"]), tree)
		return nil
	}
}
