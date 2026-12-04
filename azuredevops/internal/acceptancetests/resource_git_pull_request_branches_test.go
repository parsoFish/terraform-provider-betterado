//go:build (all || resource_git_pull_request) && !exclude_resource_git_pull_request

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccGitPullRequest_retarget changes the target branch of a pull request in place.
func TestAccGitPullRequest_retarget(t *testing.T) {
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitPullRequestAbandoned,
		Steps: []resource.TestStep{
			{
				Config: hclGitPullRequestRetarget(repoName, "refs/heads/master"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPullRequestNode, "target_branch", "refs/heads/master"),
					checkGitPullRequestLive(func(pr *git.GitPullRequest) error {
						if *pr.TargetRefName != "refs/heads/master" {
							return fmt.Errorf("live target branch %q", *pr.TargetRefName)
						}
						return nil
					}),
				),
			},
			{
				Config: hclGitPullRequestRetarget(repoName, "refs/heads/release"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(gitPullRequestNode, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPullRequestNode, "target_branch", "refs/heads/release"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "status", "active"),
					checkGitPullRequestLive(func(pr *git.GitPullRequest) error {
						if *pr.TargetRefName != "refs/heads/release" {
							return fmt.Errorf("live target branch after retarget %q", *pr.TargetRefName)
						}
						return nil
					}),
				),
			},
			{
				Config:             hclGitPullRequestRetarget(repoName, "refs/heads/release"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      gitPullRequestNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccGitPullRequest_mergeConflict reads the merge fields of a pull request whose merge conflicts: the
// same file is added with different content on the source and on the target branch.
func TestAccGitPullRequest_mergeConflict(t *testing.T) {
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitPullRequestAbandoned,
		Steps: []resource.TestStep{
			{
				Config: hclGitPullRequestConflict(repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPullRequestNode, "merge_status", "conflicts"),
					// The service reports a conflict through the merge status alone: it fills in the failure type
					// and message for no case this provider can build (a merge that fails for another reason).
					resource.TestCheckNoResourceAttr(gitPullRequestNode, "merge_failure_type"),
					resource.TestCheckNoResourceAttr(gitPullRequestNode, "merge_failure_message"),
					resource.TestCheckNoResourceAttr(gitPullRequestNode, "last_merge_commit_id"),
					checkGitPullRequestLive(func(pr *git.GitPullRequest) error {
						if pr.MergeStatus == nil || *pr.MergeStatus != git.PullRequestAsyncStatusValues.Conflicts {
							return fmt.Errorf("live merge status %v", pr.MergeStatus)
						}
						return nil
					}),
				),
			},
			{
				Config:             hclGitPullRequestConflict(repoName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      gitPullRequestNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccGitPullRequest_fork opens a pull request from a fork to its upstream repository.
func TestAccGitPullRequest_fork(t *testing.T) {
	repoName, forkName := testutils.GenerateResourceName(), testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitPullRequestAbandoned,
		Steps: []resource.TestStep{
			{
				Config: hclGitPullRequestFork(repoName, forkName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(gitPullRequestNode, "source_repository_id", "betterado_git_repository.fork", "id"),
					resource.TestCheckResourceAttrPair(gitPullRequestNode, "repository_id", "betterado_git_repository.test", "id"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "source_branch", "refs/heads/feature"),
					checkGitPullRequestLive(func(pr *git.GitPullRequest) error {
						if pr.ForkSource == nil || pr.ForkSource.Repository == nil || pr.ForkSource.Repository.Id == nil {
							return fmt.Errorf("live pull request has no fork source")
						}
						return nil
					}),
				),
			},
			{
				Config:             hclGitPullRequestFork(repoName, forkName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      gitPullRequestNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// hclGitPullRequestRetarget is a pull request from feature to the given target, with release and
// master branches that both lack the change.
func hclGitPullRequestRetarget(repoName, target string) string {
	return hclGitPullRequestBase(repoName) + fmt.Sprintf(`
resource "betterado_git_repository_branch" "release" {
  repository_id = betterado_git_repository.test.id
  name          = "release"
  ref_branch    = "master"
}

resource "betterado_git_pull_request" "test" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
  source_branch = "refs/heads/${betterado_git_repository_branch.feature.name}"
  target_branch = %q
  title         = "Retarget"
  depends_on    = [betterado_git_repository_file.change, betterado_git_repository_branch.release]
}
`, target)
}

// hclGitPullRequestConflict adds conflict.md on master after the feature branch was cut, and a
// different conflict.md on the feature branch.
func hclGitPullRequestConflict(repoName string) string {
	return hclGitPullRequestBase(repoName) + `
resource "betterado_git_repository_file" "target_side" {
  repository_id = betterado_git_repository.test.id
  branch        = "refs/heads/master"
  file          = "conflict.md"
  content       = "the target side"
  depends_on    = [betterado_git_repository_branch.feature]
}

resource "betterado_git_repository_file" "source_side" {
  repository_id = betterado_git_repository.test.id
  branch        = "refs/heads/${betterado_git_repository_branch.feature.name}"
  file          = "conflict.md"
  content       = "the source side"
  depends_on    = [betterado_git_repository_file.change]
}

resource "betterado_git_pull_request" "test" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
  source_branch = "refs/heads/${betterado_git_repository_branch.feature.name}"
  target_branch = "refs/heads/master"
  title         = "Conflict"
  depends_on    = [betterado_git_repository_file.source_side, betterado_git_repository_file.target_side]
}
`
}

// hclGitPullRequestFork is a pull request from a branch of a fork to the master branch of the repository
// the fork was made from.
func hclGitPullRequestFork(repoName, forkName string) string {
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

resource "betterado_git_repository" "fork" {
  project_id           = data.betterado_project.test.id
  parent_repository_id = betterado_git_repository.test.id
  name                 = %[3]q
  initialization {
    init_type = "Fork"
  }
}

resource "betterado_git_repository_branch" "feature" {
  repository_id = betterado_git_repository.fork.id
  name          = "feature"
  ref_branch    = "master"
}

resource "betterado_git_repository_file" "change" {
  repository_id = betterado_git_repository.fork.id
  branch        = "refs/heads/${betterado_git_repository_branch.feature.name}"
  file          = "change.md"
  content       = "a change from the fork"
}

resource "betterado_git_pull_request" "test" {
  project_id           = data.betterado_project.test.id
  repository_id        = betterado_git_repository.test.id
  source_repository_id = betterado_git_repository.fork.id
  source_branch        = "refs/heads/${betterado_git_repository_branch.feature.name}"
  target_branch        = "refs/heads/master"
  title                = "From the fork"
  depends_on           = [betterado_git_repository_file.change]
}
`, SharedFixtureProjectName, repoName, forkName)
}
