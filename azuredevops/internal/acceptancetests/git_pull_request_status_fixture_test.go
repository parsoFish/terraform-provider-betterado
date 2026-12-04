//go:build all || resource_git_pull_request_status || data_git_pull_request_statuses || data_git_pull_requests || data_git_pushes || data_git_repository_blob || data_git_repository_branches

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
)

// gitPRStatusFixtureFileContent is the content of the one file the fixture commits to its branch.
const gitPRStatusFixtureFileContent = "a change"

// gitPRStatusFixtureRepoHCL is a repository in the shared fixture project with a branch `feature` that
// holds one commit (the file change.md) more than master.
func gitPRStatusFixtureRepoHCL(repoName string) string {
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
  content       = %[3]q
}
`, SharedFixtureProjectName, repoName, gitPRStatusFixtureFileContent)
}

// gitPRStatusFixturePullRequestHCL is the repository of the fixture with an open pull request from
// feature to master.
func gitPRStatusFixturePullRequestHCL(repoName string) string {
	return gitPRStatusFixtureRepoHCL(repoName) + `
resource "betterado_git_pull_request" "test" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
  source_branch = "refs/heads/${betterado_git_repository_branch.feature.name}"
  target_branch = "refs/heads/master"
  title         = "Status fixture"
  depends_on    = [betterado_git_repository_file.change]
}
`
}

// gitPRStatusFixtureEvidenceURL is the REST URL of a path below the repository the fixture creates.
func gitPRStatusFixtureEvidenceURL(projectID, repositoryID, rest string) string {
	return fmt.Sprintf("%s/%s/_apis/git/repositories/%s/%s",
		strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, repositoryID, rest)
}
