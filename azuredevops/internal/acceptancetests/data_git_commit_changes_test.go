//go:build (all || data_git_commit_changes) && !exclude_data_git_commit_changes

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func hclGitCommitChangesDataSource(repoName, filePath, message string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[4]q
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.fixture.id
  name       = %[1]q
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_git_repository_file" "test" {
  repository_id  = betterado_git_repository.test.id
  branch         = "refs/heads/master"
  file           = %[2]q
  content        = "hello"
  commit_message = %[3]q
}

resource "betterado_git_repository_branch" "tip" {
  repository_id = betterado_git_repository.test.id
  name          = "tip"
  ref_branch    = "master"
  depends_on    = [betterado_git_repository_file.test]
}

data "betterado_git_commit_changes" "test" {
  project_id    = data.betterado_project.fixture.id
  repository_id = betterado_git_repository.test.id
  commit_id     = betterado_git_repository_branch.tip.last_commit_id
}
`, repoName, filePath, message, SharedFixtureProjectName)
}

// checkGitCommitChangesLive compares the change list in state with the one read from the API.
func checkGitCommitChangesLive(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", tfNode)
		}
		clients, err := gitCommitAccClient()
		if err != nil {
			return err
		}
		got, err := clients.GitReposClient.GetChanges(context.Background(), git.GetChangesArgs{
			RepositoryId: converter.String(rs.Primary.Attributes["repository_id"]),
			CommitId:     converter.String(rs.Primary.Attributes["commit_id"]),
		})
		if err != nil {
			return fmt.Errorf("reading the changes: %w", err)
		}
		if got.Changes == nil || fmt.Sprint(len(*got.Changes)) != rs.Primary.Attributes["changes.#"] {
			return fmt.Errorf("changes.# is %s in state, the API lists %v", rs.Primary.Attributes["changes.#"], got.Changes)
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/_apis/git/repositories/%s/commits/%s/changes?api-version=7.1", orgURL, rs.Primary.Attributes["repository_id"], rs.Primary.Attributes["commit_id"])
		_ = testutils.CaptureLiveEvidence("acceptance-data-git-commit-changes", url, got)
		return nil
	}
}

func TestAccGitCommitChangesDataSource_basic(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	fileName := testutils.GenerateResourceName() + ".txt"
	filePath := "docs/" + fileName
	message := "commit " + testutils.GenerateResourceName()
	tf := "data.betterado_git_commit_changes.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitCommitRepositoryGone,
		Steps: []resource.TestStep{
			{
				Config: hclGitCommitChangesDataSource(repoName, filePath, message),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tf, "repository_id", "betterado_git_repository.test", "id"),
					resource.TestCheckResourceAttrWith(tf, "id", gitCommitIDHasRepositoryPrefix),
					resource.TestCheckResourceAttrSet(tf, "change_counts.Add"),
					// The commit adds the file and its folder.
					resource.TestCheckResourceAttr(tf, "changes.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(tf, "changes.*", map[string]string{
						"change_type":     "add",
						"path":            "/" + filePath,
						"is_folder":       "false",
						"git_object_type": "blob",
					}),
					resource.TestCheckTypeSetElemNestedAttrs(tf, "changes.*", map[string]string{
						"change_type":     "add",
						"path":            "/docs",
						"is_folder":       "true",
						"git_object_type": "tree",
					}),
					checkGitCommitChangesLive(tf),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclGitCommitChangesDataSource(repoName, filePath, message),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}
