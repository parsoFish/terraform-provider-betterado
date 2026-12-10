//go:build (all || data_git_pull_requests) && !exclude_data_git_pull_requests

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	gitPRsRepoNode    = "data.betterado_git_pull_requests.repo"
	gitPRsProjectNode = "data.betterado_git_pull_requests.project"
	gitPRsNoneNode    = "data.betterado_git_pull_requests.none"
)

// TestAccDataSourceGitPullRequests_basic searches the pull requests of a repository by status and branch,
// and of the project by creator and branch.
func TestAccDataSourceGitPullRequests_basic(t *testing.T) {
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitPRs(repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(gitPRsRepoNode, "id"),
					resource.TestCheckResourceAttr(gitPRsRepoNode, "pull_requests.#", "1"),
					resource.TestCheckResourceAttrPair(gitPRsRepoNode, "pull_requests.0.pull_request_id", "betterado_git_pull_request.test", "pull_request_id"),
					resource.TestCheckResourceAttr(gitPRsRepoNode, "pull_requests.0.title", "Search fixture"),
					resource.TestCheckResourceAttr(gitPRsRepoNode, "pull_requests.0.description", "Found by the data source"),
					resource.TestCheckResourceAttr(gitPRsRepoNode, "pull_requests.0.status", "active"),
					resource.TestCheckResourceAttr(gitPRsRepoNode, "pull_requests.0.is_draft", "true"),
					resource.TestCheckResourceAttr(gitPRsRepoNode, "pull_requests.0.source_branch", "refs/heads/feature"),
					resource.TestCheckResourceAttr(gitPRsRepoNode, "pull_requests.0.target_branch", "refs/heads/master"),
					resource.TestCheckResourceAttrPair(gitPRsRepoNode, "pull_requests.0.repository_id", "betterado_git_repository.test", "id"),
					resource.TestCheckResourceAttrPair(gitPRsRepoNode, "pull_requests.0.created_by.id", "betterado_git_pull_request.test", "created_by.id"),
					resource.TestCheckResourceAttrSet(gitPRsRepoNode, "pull_requests.0.created_by.display_name"),
					resource.TestCheckResourceAttrSet(gitPRsRepoNode, "pull_requests.0.creation_date"),
					resource.TestCheckResourceAttrSet(gitPRsRepoNode, "pull_requests.0.merge_status"),
					resource.TestCheckNoResourceAttr(gitPRsRepoNode, "pull_requests.0.closed_date"),
					// Another repository's pull requests, and a branch nothing is opened from, find nothing.
					resource.TestCheckResourceAttr(gitPRsNoneNode, "pull_requests.#", "0"),
					checkGitPRsProjectSearchFinds(),
					checkGitPRsAgainstTheService(),
				),
			},
			{
				Config:             hclGitPRs(repoName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkGitPRsProjectSearchFinds asserts the search of the whole project lists the pull request. The project
// is shared, so other pull requests may be listed with it.
func checkGitPRsProjectSearchFinds() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[gitPRsProjectNode]
		if !ok {
			return fmt.Errorf("%s not found in the state", gitPRsProjectNode)
		}
		pr, ok := s.RootModule().Resources["betterado_git_pull_request.test"]
		if !ok {
			return fmt.Errorf("the pull request is not in the state")
		}
		count, err := strconv.Atoi(ds.Primary.Attributes["pull_requests.#"])
		if err != nil {
			return fmt.Errorf("pull_requests.# %q: %w", ds.Primary.Attributes["pull_requests.#"], err)
		}
		for i := 0; i < count; i++ {
			if ds.Primary.Attributes[fmt.Sprintf("pull_requests.%d.pull_request_id", i)] == pr.Primary.Attributes["pull_request_id"] {
				return nil
			}
		}
		return fmt.Errorf("the project search lists %d pull requests, none is %s", count, pr.Primary.Attributes["pull_request_id"])
	}
}

// checkGitPRsAgainstTheService searches straight through the API and compares the answer.
func checkGitPRsAgainstTheService() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[gitPRsRepoNode]
		if !ok {
			return fmt.Errorf("%s not found in the state", gitPRsRepoNode)
		}
		attrs := ds.Primary.Attributes
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %w", err)
		}
		active := git.PullRequestStatusValues.Active
		found, err := clients.GitReposClient.GetPullRequests(context.Background(), git.GetPullRequestsArgs{
			Project:        converter.String(attrs["project_id"]),
			RepositoryId:   converter.String(attrs["repository_id"]),
			SearchCriteria: &git.GitPullRequestSearchCriteria{Status: &active},
		})
		if err != nil {
			return fmt.Errorf("searching the pull requests: %w", err)
		}
		if found == nil || strconv.Itoa(len(*found)) != attrs["pull_requests.#"] {
			return fmt.Errorf("the service lists %v pull requests, the data source %s", found, attrs["pull_requests.#"])
		}
		url := gitPRStatusFixtureEvidenceURL(attrs["project_id"], attrs["repository_id"], "pullRequests?searchCriteria.status=active&api-version=7.1")
		_ = testutils.CaptureLiveEvidence("acceptance-data-git_pull_requests", url, found)
		return nil
	}
}

// hclGitPRs is a draft pull request and the searches that find it, or not.
func hclGitPRs(repoName string) string {
	return gitPRStatusFixtureRepoHCL(repoName) + `
resource "betterado_git_pull_request" "test" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
  source_branch = "refs/heads/${betterado_git_repository_branch.feature.name}"
  target_branch = "refs/heads/master"
  title         = "Search fixture"
  description   = "Found by the data source"
  is_draft      = true
  depends_on    = [betterado_git_repository_file.change]
}

data "betterado_git_pull_requests" "repo" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
  status        = "active"
  source_branch = "refs/heads/feature"
  depends_on    = [betterado_git_pull_request.test]
}

data "betterado_git_pull_requests" "project" {
  project_id    = data.betterado_project.test.id
  creator_id    = betterado_git_pull_request.test.created_by.id
  source_branch = "refs/heads/feature"
  max_results   = 1000
  depends_on    = [betterado_git_pull_request.test]
}

data "betterado_git_pull_requests" "none" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
  source_branch = "refs/heads/no-such-branch"
  status        = "all"
  depends_on    = [betterado_git_pull_request.test]
}
`
}
