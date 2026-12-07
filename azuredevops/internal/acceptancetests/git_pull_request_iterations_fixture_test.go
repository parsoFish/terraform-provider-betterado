//go:build all || data_git_commits || data_git_merge_bases || data_git_pull_request_iterations || data_git_pull_request_reviewers || resource_git_pull_request_iteration_status

package acceptancetests

import (
	"fmt"
)

// gitCommitsFixtureHCL is a repository in the shared fixture project with a branch `feature` that holds one
// commit (the file change.md) more than master.
func gitCommitsFixtureHCL(repoName string) string {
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

resource "betterado_git_repository_branch" "feature" {
  repository_id = betterado_git_repository.test.id
  name          = "feature"
  ref_branch    = "master"
}

resource "betterado_git_repository_file" "change" {
  repository_id = betterado_git_repository.test.id
  branch        = "refs/heads/${betterado_git_repository_branch.feature.name}"
  file          = "change.md"
  content       = "a change"
}
`, SharedFixtureProjectName, repoName)
}

// gitPullRequestIterationsBaseHCL adds an open pull request from feature to master to the fixture:
// iteration 1 of the pull request exists once it is applied.
func gitPullRequestIterationsBaseHCL(repoName string) string {
	return gitCommitsFixtureHCL(repoName) + `
resource "betterado_git_pull_request" "test" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
  source_branch = "refs/heads/${betterado_git_repository_branch.feature.name}"
  target_branch = "refs/heads/master"
  title         = "Iteration test"
  depends_on    = [betterado_git_repository_file.change]
}
`
}
