package acceptancetests

import "fmt"

// hclProjectWidePolicyProjectAndRepo is a project of the test's own and a repository in it, for the tests
// that apply a repository policy to every repository of a project. A policy without repository_ids
// rejects the pushes of every repository in its project, so it must never be applied in the shared
// fixture project, where other tests create repositories and push to them at the same time.
func hclProjectWidePolicyProjectAndRepo(projectName, repoName string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_git_repository" "test" {
  project_id = betterado_project.test.id
  name       = %[2]q
  initialization {
    init_type = "Clean"
  }
}
`, projectName, repoName)
}
