//go:build (all || data_git_commits) && !exclude_data_git_commits

package acceptancetests

import (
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

const (
	gitCommitsAllNode     = "data.betterado_git_commits.feature"
	gitCommitsAheadNode   = "data.betterado_git_commits.ahead"
	gitCommitsPathNode    = "data.betterado_git_commits.path"
	gitCommitsLimitedNode = "data.betterado_git_commits.limited"
	gitCommitsFutureNode  = "data.betterado_git_commits.future"
	gitCommitsPastNode    = "data.betterado_git_commits.past"
)

// TestAccDataSourceGitCommits_search reads the history of a branch with every kind of filter: all of it,
// only what the branch holds beyond master, only what touched one file, a limit and two date ranges that
// hold no commit.
func TestAccDataSourceGitCommits_search(t *testing.T) {
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitCommitsSearch(repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(gitCommitsAllNode, "id"),
					// The initial commit of the repository and the commit of change.md.
					resource.TestCheckResourceAttr(gitCommitsAllNode, "commits.#", "2"),
					resource.TestCheckResourceAttr(gitCommitsAllNode, "commit_ids.#", "2"),
					resource.TestCheckResourceAttrPair(gitCommitsAllNode, "commit_ids.0", gitCommitsAllNode, "commits.0.commit_id"),
					resource.TestCheckResourceAttrSet(gitCommitsAllNode, "commits.0.commit_id"),
					resource.TestCheckResourceAttrSet(gitCommitsAllNode, "commits.0.comment"),
					resource.TestCheckResourceAttr(gitCommitsAllNode, "commits.0.comment_truncated", "false"),
					resource.TestCheckResourceAttrSet(gitCommitsAllNode, "commits.0.author.name"),
					resource.TestCheckResourceAttrSet(gitCommitsAllNode, "commits.0.author.date"),
					resource.TestCheckResourceAttrSet(gitCommitsAllNode, "commits.0.committer.name"),
					resource.TestCheckResourceAttrSet(gitCommitsAllNode, "commits.0.remote_url"),
					resource.TestCheckResourceAttr(gitCommitsAllNode, "commits.0.parents.#", "1"),
					resource.TestCheckResourceAttrPair(gitCommitsAllNode, "commits.0.parents.0", gitCommitsAllNode, "commits.1.commit_id"),
					resource.TestCheckResourceAttr(gitCommitsAllNode, "commits.1.parents.#", "0"),

					// What feature holds beyond master: the one commit.
					resource.TestCheckResourceAttr(gitCommitsAheadNode, "commits.#", "1"),
					resource.TestCheckResourceAttrPair(gitCommitsAheadNode, "commits.0.commit_id", gitCommitsAllNode, "commits.0.commit_id"),

					// Only what touched change.md.
					resource.TestCheckResourceAttr(gitCommitsPathNode, "commits.#", "1"),
					resource.TestCheckResourceAttrPair(gitCommitsPathNode, "commits.0.commit_id", gitCommitsAllNode, "commits.0.commit_id"),

					resource.TestCheckResourceAttr(gitCommitsLimitedNode, "commits.#", "1"),
					resource.TestCheckResourceAttrPair(gitCommitsLimitedNode, "commits.0.commit_id", gitCommitsAllNode, "commits.0.commit_id"),

					resource.TestCheckResourceAttr(gitCommitsFutureNode, "commits.#", "0"),
					resource.TestCheckResourceAttr(gitCommitsPastNode, "commits.#", "0"),

					checkGitCommitsAgainstTheService(),
				),
			},
			{
				Config:             hclGitCommitsSearch(repoName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkGitCommitsAgainstTheService reads the history of feature straight from the API and compares it.
func checkGitCommitsAgainstTheService() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[gitCommitsAllNode]
		if !ok {
			return fmt.Errorf("%s not found in the state", gitCommitsAllNode)
		}
		attrs := res.Primary.Attributes
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %w", err)
		}
		commits, err := clients.GitReposClient.GetCommits(clients.Ctx, git.GetCommitsArgs{
			Project:      converter.String(attrs["project_id"]),
			RepositoryId: converter.String(attrs["repository_id"]),
			SearchCriteria: &git.GitQueryCommitsCriteria{
				ItemVersion: &git.GitVersionDescriptor{Version: converter.String("feature"), VersionType: &git.GitVersionTypeValues.Branch},
			},
		})
		if err != nil {
			return fmt.Errorf("reading the commits of feature: %w", err)
		}
		if commits == nil || len(*commits) != 2 {
			return fmt.Errorf("the service lists %v commits of feature, want 2", commits)
		}
		for i, c := range *commits {
			if got := attrs[fmt.Sprintf("commits.%d.commit_id", i)]; c.CommitId == nil || *c.CommitId != got {
				return fmt.Errorf("commit %d: the service says %v, the data source %s", i, c.CommitId, got)
			}
		}
		url := fmt.Sprintf("%s/%s/_apis/git/repositories/%s/commits?searchCriteria.itemVersion.version=feature&api-version=7.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), attrs["project_id"], attrs["repository_id"])
		_ = testutils.CaptureLiveEvidence("acceptance-data-git_commits", url, commits)
		return nil
	}
}

func hclGitCommitsSearch(repoName string) string {
	return gitCommitsFixtureHCL(repoName) + `
data "betterado_git_commits" "feature" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
  branch        = "feature"
  depends_on    = [betterado_git_repository_file.change]
}

data "betterado_git_commits" "ahead" {
  project_id     = data.betterado_project.test.id
  repository_id  = betterado_git_repository.test.id
  branch         = "feature"
  compare_branch = "master"
  depends_on     = [betterado_git_repository_file.change]
}

data "betterado_git_commits" "path" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
  branch        = "feature"
  path          = "/change.md"
  depends_on    = [betterado_git_repository_file.change]
}

data "betterado_git_commits" "limited" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
  branch        = "feature"
  max_commits   = 1
  depends_on    = [betterado_git_repository_file.change]
}

data "betterado_git_commits" "future" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
  branch        = "feature"
  from_date     = "2099-01-01T00:00:00Z"
  depends_on    = [betterado_git_repository_file.change]
}

data "betterado_git_commits" "past" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
  branch        = "feature"
  to_date       = "2000-01-01T00:00:00Z"
  depends_on    = [betterado_git_repository_file.change]
}
`
}
