//go:build (all || data_git_pull_request) && !exclude_data_git_pull_request

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccGitPullRequest_DataSource reads a pull request by repository and by ID alone and compares
// every attribute with the resource that created it.
func TestAccGitPullRequest_DataSource(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	const (
		byRepoNode = "data.betterado_git_pull_request.by_repository"
		byIDNode   = "data.betterado_git_pull_request.by_id"
	)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitPullRequestAbandoned,
		Steps: []resource.TestStep{
			{
				Config: hclGitPullRequestDataSource(repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(byRepoNode, "title", "Data source"),
					resource.TestCheckResourceAttr(byRepoNode, "description", "read me"),
					resource.TestCheckResourceAttr(byRepoNode, "is_draft", "true"),
					resource.TestCheckResourceAttr(byRepoNode, "status", "active"),
					resource.TestCheckResourceAttr(byRepoNode, "source_branch", "refs/heads/feature"),
					resource.TestCheckResourceAttr(byRepoNode, "target_branch", "refs/heads/master"),
					resource.TestCheckResourceAttr(byRepoNode, "properties.%", "1"),
					resource.TestCheckResourceAttr(byRepoNode, "properties.betterado.read", "me"),
					resource.TestCheckResourceAttr(byRepoNode, "merge_options.disable_renames", "true"),
					resource.TestCheckResourceAttr(byRepoNode, "merge_status", "succeeded"),
					resource.TestCheckResourceAttr(byRepoNode, "commit_ids.#", "1"),
					resource.TestCheckResourceAttr(byRepoNode, "reviewers.#", "0"),
					resource.TestCheckResourceAttr(byRepoNode, "work_item_ids.#", "0"),
					resource.TestCheckResourceAttrPair(byRepoNode, "id", gitPullRequestNode, "id"),
					resource.TestCheckResourceAttrPair(byRepoNode, "project_id", gitPullRequestNode, "project_id"),
					resource.TestCheckResourceAttrPair(byRepoNode, "repository_id", gitPullRequestNode, "repository_id"),
					resource.TestCheckResourceAttrPair(byRepoNode, "pull_request_id", gitPullRequestNode, "pull_request_id"),
					resource.TestCheckResourceAttrPair(byRepoNode, "artifact_id", gitPullRequestNode, "artifact_id"),
					resource.TestCheckResourceAttrPair(byRepoNode, "created_by.id", gitPullRequestNode, "created_by.id"),
					resource.TestCheckResourceAttrPair(byRepoNode, "creation_date", gitPullRequestNode, "creation_date"),
					resource.TestCheckResourceAttrPair(byRepoNode, "last_merge_commit_id", gitPullRequestNode, "last_merge_commit_id"),
					resource.TestCheckResourceAttrPair(byRepoNode, "last_merge_source_commit_id", gitPullRequestNode, "last_merge_source_commit_id"),
					resource.TestCheckResourceAttrPair(byRepoNode, "last_merge_target_commit_id", gitPullRequestNode, "last_merge_target_commit_id"),
					resource.TestCheckResourceAttrPair(byRepoNode, "supports_iterations", gitPullRequestNode, "supports_iterations"),
					// the same pull request found by its ID alone
					resource.TestCheckResourceAttrPair(byIDNode, "id", gitPullRequestNode, "id"),
					resource.TestCheckResourceAttrPair(byIDNode, "repository_id", gitPullRequestNode, "repository_id"),
					resource.TestCheckResourceAttrPair(byIDNode, "project_id", gitPullRequestNode, "project_id"),
					resource.TestCheckResourceAttr(byIDNode, "title", "Data source"),
					resource.TestCheckResourceAttr(byIDNode, "properties.betterado.read", "me"),
					captureGitPullRequestDataSourceEvidence(byRepoNode),
				),
			},
			{
				Config:             hclGitPullRequestDataSource(repoName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func captureGitPullRequestDataSourceEvidence(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		pr, err := gitPullRequestLive(s)
		if err != nil {
			return err
		}
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in the state", node)
		}
		url := fmt.Sprintf("%s/%s/_apis/git/repositories/%s/pullRequests/%s?api-version=7.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"),
			res.Primary.Attributes["project_id"], res.Primary.Attributes["repository_id"], res.Primary.Attributes["pull_request_id"])
		_ = testutils.CaptureLiveEvidence("acceptance-data-git_pull_request", url, pr)
		return nil
	}
}

func hclGitPullRequestDataSource(repoName string) string {
	return hclGitPullRequest(repoName, `
  title       = "Data source"
  description = "read me"
  is_draft    = true
  merge_options = {
    disable_renames = true
  }
  properties = {
    "betterado.read" = "me"
  }
`) + `
data "betterado_git_pull_request" "by_repository" {
  project_id      = data.betterado_project.test.id
  repository_id   = betterado_git_repository.test.id
  pull_request_id = betterado_git_pull_request.test.pull_request_id
}

data "betterado_git_pull_request" "by_id" {
  pull_request_id = betterado_git_pull_request.test.pull_request_id
}
`
}
