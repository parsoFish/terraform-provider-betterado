//go:build (all || data_git_commit) && !exclude_data_git_commit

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

// hclGitCommitFixture creates a repository in the shared fixture project, commits one file to its
// default branch and branches from it, so the branch tip is a commit with a known message and change.
func hclGitCommitFixture(repoName, filePath, message string) string {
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
`, repoName, filePath, message, SharedFixtureProjectName)
}

func hclGitCommitDataSource(repoName, filePath, message string) string {
	return hclGitCommitFixture(repoName, filePath, message) + `
data "betterado_git_commit" "test" {
  project_id    = data.betterado_project.fixture.id
  repository_id = betterado_git_repository.test.id
  commit_id     = betterado_git_repository_branch.tip.last_commit_id
}
`
}

// checkGitCommitLive compares what the data source exposes with the commit read straight from the API.
func checkGitCommitLive(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", tfNode)
		}
		clients, err := gitCommitAccClient()
		if err != nil {
			return err
		}
		commit, err := clients.GitReposClient.GetCommit(context.Background(), git.GetCommitArgs{
			RepositoryId: converter.String(rs.Primary.Attributes["repository_id"]),
			CommitId:     converter.String(rs.Primary.Attributes["commit_id"]),
			ChangeCount:  converter.Int(1),
		})
		if err != nil {
			return fmt.Errorf("reading the commit: %w", err)
		}
		if commit.TreeId == nil || *commit.TreeId != rs.Primary.Attributes["tree_id"] {
			return fmt.Errorf("tree_id is %q in state, the API says %v", rs.Primary.Attributes["tree_id"], commit.TreeId)
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/_apis/git/repositories/%s/commits/%s?api-version=7.1", orgURL, rs.Primary.Attributes["repository_id"], rs.Primary.Attributes["commit_id"])
		_ = testutils.CaptureLiveEvidence("acceptance-data-git-commit", url, commit)
		return nil
	}
}

func TestAccGitCommitDataSource_basic(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	filePath := "docs/" + testutils.GenerateResourceName() + ".txt"
	message := "commit " + testutils.GenerateResourceName()
	tf := "data.betterado_git_commit.test"
	branch := "betterado_git_repository_branch.tip"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitCommitRepositoryGone,
		Steps: []resource.TestStep{
			{
				Config: hclGitCommitDataSource(repoName, filePath, message),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tf, "commit_id", branch, "last_commit_id"),
					resource.TestCheckResourceAttrPair(tf, "repository_id", "betterado_git_repository.test", "id"),
					resource.TestCheckResourceAttrWith(tf, "id", gitCommitIDHasRepositoryPrefix),
					resource.TestCheckResourceAttr(tf, "comment", message),
					resource.TestCheckResourceAttr(tf, "comment_truncated", "false"),
					resource.TestCheckResourceAttr(tf, "parents.#", "1"),
					resource.TestCheckResourceAttrSet(tf, "tree_id"),
					resource.TestCheckResourceAttrSet(tf, "author.name"),
					resource.TestCheckResourceAttrSet(tf, "author.email"),
					resource.TestCheckResourceAttrSet(tf, "author.date"),
					resource.TestCheckResourceAttrSet(tf, "committer.name"),
					resource.TestCheckResourceAttrSet(tf, "push.push_id"),
					resource.TestCheckResourceAttrSet(tf, "push.date"),
					resource.TestCheckResourceAttrSet(tf, "push.pushed_by"),
					resource.TestCheckResourceAttrSet(tf, "change_counts.Add"),
					resource.TestCheckResourceAttr(tf, "work_items.#", "0"),
					resource.TestCheckResourceAttr(tf, "statuses.#", "0"),
					resource.TestCheckResourceAttrSet(tf, "remote_url"),
					resource.TestCheckResourceAttrSet(tf, "url"),
					checkGitCommitLive(tf),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclGitCommitDataSource(repoName, filePath, message),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}
