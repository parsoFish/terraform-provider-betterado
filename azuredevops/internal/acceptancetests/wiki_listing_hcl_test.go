//go:build (all || resource_wiki_attachment || data_wikis || data_wiki_pages) && !exclude_resource_wiki_attachment && !exclude_data_wikis && !exclude_data_wiki_pages

package acceptancetests

import "fmt"

// hclWikiBranchCodeWiki returns the HCL for a code wiki that is published from
// a throwaway branch of the fixture project's own repository. The wiki maps a
// folder named after it (a repository path can be published as one wiki only,
// and other tests share the repository); a file creates that folder. Every
// commit the tests make lands on the throwaway branch, so parallel tests never
// share a ref, and branch, file and wiki are removed with the configuration.
func hclWikiBranchCodeWiki(wikiName, branchName string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[3]q
}

data "betterado_git_repository" "fixture" {
  project_id = data.betterado_project.fixture.id
  name       = %[3]q
}

resource "betterado_git_repository_branch" "test" {
  repository_id = data.betterado_git_repository.fixture.id
  name          = %[2]q
  ref_branch    = trimprefix(data.betterado_git_repository.fixture.default_branch, "refs/heads/")
}

resource "betterado_git_repository_file" "folder" {
  repository_id  = data.betterado_git_repository.fixture.id
  branch         = "refs/heads/${betterado_git_repository_branch.test.name}"
  file           = "/%[1]s/Home.md"
  content        = "# Home"
  commit_message = "test-acc wiki folder"

  # The file resource reads the commit message of the branch tip, so every
  # later commit to the branch (pages, attachments) would show as a diff.
  lifecycle {
    ignore_changes = [commit_message]
  }
}

resource "betterado_wiki" "test" {
  project_id    = data.betterado_project.fixture.id
  repository_id = data.betterado_git_repository.fixture.id
  name          = %[1]q
  version       = betterado_git_repository_branch.test.name
  type          = "codeWiki"
  mapped_path   = "/%[1]s"
  depends_on    = [betterado_git_repository_file.folder]
}
`, wikiName, branchName, SharedFixtureProjectName)
}
