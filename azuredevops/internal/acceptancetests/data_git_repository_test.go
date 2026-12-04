package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccGitRepository_DataSource(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	tfNode := "data.betterado_git_repository.repository"
	byIDNode := "data.betterado_git_repository.by_id"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                  func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories:  testutils.GetProviderFactories(),
		PreventPostDestroyRefresh: true,
		CheckDestroy:              checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclDataRepository(repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "project_id"),
					resource.TestCheckResourceAttr(tfNode, "name", repoName),
					resource.TestCheckResourceAttrSet(tfNode, "disabled"),
					resource.TestCheckResourceAttrPair(tfNode, "repository_id", gitRepoNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "project_name", SharedFixtureProjectName),
					resource.TestCheckResourceAttr(tfNode, "is_in_maintenance", "false"),
					resource.TestCheckResourceAttrSet(tfNode, "valid_remote_urls.#"),
					resource.TestCheckNoResourceAttr(tfNode, "parent_repository_id"),
					// the same repository looked up by id
					resource.TestCheckResourceAttr(byIDNode, "name", repoName),
					resource.TestCheckResourceAttrPair(byIDNode, "id", gitRepoNode, "id"),
					resource.TestCheckResourceAttrPair(byIDNode, "valid_remote_urls.#", tfNode, "valid_remote_urls.#"),
					checkGitDataSourceEvidence(tfNode),
				),
			},
			{
				Config:             hclDataRepository(repoName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccGitRepository_DataSource_fork(t *testing.T) {
	parentName := testutils.GenerateResourceName()
	forkName := testutils.GenerateResourceName()
	tfNode := "data.betterado_git_repository.fork"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                  func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories:  testutils.GetProviderFactories(),
		PreventPostDestroyRefresh: true,
		CheckDestroy:              checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclDataRepositoryFork(parentName, forkName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", forkName),
					resource.TestCheckResourceAttr(tfNode, "is_fork", "true"),
					resource.TestCheckResourceAttrPair(tfNode, "parent_repository_id", gitRepoNode, "id"),
					resource.TestCheckResourceAttrPair(tfNode, "parent_repository.id", gitRepoNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "parent_repository.name", parentName),
					resource.TestCheckResourceAttrPair(tfNode, "parent_repository.project_id", gitRepoNode, "project_id"),
					resource.TestCheckResourceAttr(tfNode, "parent_repository.project_name", SharedFixtureProjectName),
					resource.TestCheckResourceAttrPair(tfNode, "parent_repository.remote_url", gitRepoNode, "remote_url"),
				),
			},
			{
				Config:             hclDataRepositoryFork(parentName, forkName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccGitRepository_DataSource_noLookupInput(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                  func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories:  testutils.GetProviderFactories(),
		PreventPostDestroyRefresh: true,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

data "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
}
`, SharedFixtureProjectName),
				ExpectError: regexp.MustCompile(`(?s)Exactly\s+one\s+of\s+these\s+attributes`),
			},
		},
	})
}

// checkGitDataSourceEvidence captures the live GET behind the data source once.
func checkGitDataSourceEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		repo, err := getGitRepoWithParent(s, tfNode)
		if err != nil {
			return err
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-git_repository",
			fmt.Sprintf("%s/_apis/git/repositories/%s?includeParent=true", os.Getenv("AZDO_ORG_SERVICE_URL"), rs.Primary.ID), repo)
		return nil
	}
}

func TestAccGitRepository_DataSource_notExist(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                  func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories:  testutils.GetProviderFactories(),
		PreventPostDestroyRefresh: true,
		Steps: []resource.TestStep{
			{
				Config:      hclDataRepositoryNotExist(),
				ExpectError: regexp.MustCompile(`Repository with name notExist does not exist`),
			},
		},
	})
}

// hclDataRepository creates a git repo in the shared project and reads it back
// via the data source. Uses shared fixture project to avoid creating new ADO projects
// (org is at the 1000-project cap).
func hclDataRepository(repoName string) string {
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

data "betterado_git_repository" "repository" {
  project_id = data.betterado_project.test.id
  name       = betterado_git_repository.test.name
}

data "betterado_git_repository" "by_id" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
}
`, SharedFixtureProjectName, repoName)
}

// hclDataRepositoryFork creates a repository and a fork of it and reads the fork back.
func hclDataRepositoryFork(parentName, forkName string) string {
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

data "betterado_git_repository" "fork" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.fork.id
}
`, SharedFixtureProjectName, parentName, forkName)
}

// hclDataRepositoryNotExist queries a data source for a non-existent repo in the
// shared project. No project creation needed.
func hclDataRepositoryNotExist() string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

data "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = "notExist"
}
`, SharedFixtureProjectName)
}
