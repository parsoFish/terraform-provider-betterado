//go:build (all || data_git_pull_request_iterations) && !exclude_data_git_pull_request_iterations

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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	gitPullRequestIterationsFullNode  = "data.betterado_git_pull_request_iterations.full"
	gitPullRequestIterationsPlainNode = "data.betterado_git_pull_request_iterations.plain"
	gitPullRequestIterationsPRNode    = "betterado_git_pull_request.test"
)

// TestAccDataSourceGitPullRequestIterations_basic reads the iterations of a pull request that has had no
// push since it was created: iteration 1, with its commit and its change when those are asked for.
func TestAccDataSourceGitPullRequestIterations_basic(t *testing.T) {
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitPullRequestIterations(repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(gitPullRequestIterationsFullNode, "id"),
					resource.TestCheckResourceAttrPair(gitPullRequestIterationsFullNode, "pull_request_id", gitPullRequestIterationsPRNode, "pull_request_id"),
					resource.TestCheckResourceAttr(gitPullRequestIterationsFullNode, "iterations.#", "1"),
					resource.TestCheckResourceAttr(gitPullRequestIterationsFullNode, "iterations.0.id", "1"),
					resource.TestCheckResourceAttrSet(gitPullRequestIterationsFullNode, "iterations.0.reason"),
					resource.TestCheckResourceAttrPair(gitPullRequestIterationsFullNode, "iterations.0.author.id", gitPullRequestIterationsPRNode, "created_by.id"),
					resource.TestCheckResourceAttrSet(gitPullRequestIterationsFullNode, "iterations.0.author.display_name"),
					resource.TestCheckResourceAttrSet(gitPullRequestIterationsFullNode, "iterations.0.created_date"),
					resource.TestCheckResourceAttrSet(gitPullRequestIterationsFullNode, "iterations.0.updated_date"),
					resource.TestCheckResourceAttrSet(gitPullRequestIterationsFullNode, "iterations.0.source_commit_id"),
					resource.TestCheckResourceAttrSet(gitPullRequestIterationsFullNode, "iterations.0.target_commit_id"),
					resource.TestCheckResourceAttrSet(gitPullRequestIterationsFullNode, "iterations.0.common_ancestor_commit_id"),
					resource.TestCheckResourceAttr(gitPullRequestIterationsFullNode, "iterations.0.has_more_commits", "false"),
					// The one commit of change.md.
					resource.TestCheckResourceAttr(gitPullRequestIterationsFullNode, "iterations.0.commit_ids.#", "1"),
					resource.TestCheckResourceAttrPair(gitPullRequestIterationsFullNode, "iterations.0.commit_ids.0", gitPullRequestIterationsFullNode, "iterations.0.source_commit_id"),
					resource.TestCheckResourceAttr(gitPullRequestIterationsFullNode, "iterations.0.changes.#", "1"),
					resource.TestCheckResourceAttr(gitPullRequestIterationsFullNode, "iterations.0.changes.0.path", "/change.md"),
					resource.TestCheckResourceAttr(gitPullRequestIterationsFullNode, "iterations.0.changes.0.change_type", "add"),
					resource.TestCheckResourceAttrSet(gitPullRequestIterationsFullNode, "iterations.0.changes.0.change_id"),

					// Without include_commits and include_changes neither is read.
					resource.TestCheckResourceAttr(gitPullRequestIterationsPlainNode, "iterations.#", "1"),
					resource.TestCheckNoResourceAttr(gitPullRequestIterationsPlainNode, "iterations.0.commit_ids.#"),
					resource.TestCheckNoResourceAttr(gitPullRequestIterationsPlainNode, "iterations.0.changes.#"),

					checkGitPullRequestIterationsAgainstTheService(),
				),
			},
			{
				Config:             hclGitPullRequestIterations(repoName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkGitPullRequestIterationsAgainstTheService reads the iterations straight from the API and compares them.
func checkGitPullRequestIterationsAgainstTheService() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[gitPullRequestIterationsFullNode]
		if !ok {
			return fmt.Errorf("%s not found in the state", gitPullRequestIterationsFullNode)
		}
		attrs := res.Primary.Attributes
		id, err := strconv.Atoi(attrs["pull_request_id"])
		if err != nil {
			return fmt.Errorf("pull_request_id %q: %w", attrs["pull_request_id"], err)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %w", err)
		}
		iterations, err := clients.GitReposClient.GetPullRequestIterations(context.Background(), git.GetPullRequestIterationsArgs{
			Project:       converter.String(attrs["project_id"]),
			RepositoryId:  converter.String(attrs["repository_id"]),
			PullRequestId: converter.Int(id),
		})
		if err != nil {
			return fmt.Errorf("reading the iterations: %w", err)
		}
		if iterations == nil || len(*iterations) != 1 {
			return fmt.Errorf("the service lists %v iterations, want 1", iterations)
		}
		first := (*iterations)[0]
		if first.SourceRefCommit == nil || first.SourceRefCommit.CommitId == nil || *first.SourceRefCommit.CommitId != attrs["iterations.0.source_commit_id"] {
			return fmt.Errorf("source commit: the service says %v, the data source %s", first.SourceRefCommit, attrs["iterations.0.source_commit_id"])
		}
		url := fmt.Sprintf("%s/%s/_apis/git/repositories/%s/pullRequests/%s/iterations?api-version=7.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), attrs["project_id"], attrs["repository_id"], attrs["pull_request_id"])
		_ = testutils.CaptureLiveEvidence("acceptance-data-git_pull_request_iterations", url, iterations)
		return nil
	}
}

func hclGitPullRequestIterations(repoName string) string {
	return gitPullRequestIterationsBaseHCL(repoName) + `
data "betterado_git_pull_request_iterations" "full" {
  project_id      = data.betterado_project.test.id
  repository_id   = betterado_git_repository.test.id
  pull_request_id = betterado_git_pull_request.test.pull_request_id
  include_commits = true
  include_changes = true
}

data "betterado_git_pull_request_iterations" "plain" {
  project_id      = data.betterado_project.test.id
  repository_id   = betterado_git_repository.test.id
  pull_request_id = betterado_git_pull_request.test.pull_request_id
}
`
}
