//go:build (all || data_git_deleted_repositories) && !exclude_data_git_deleted_repositories

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	gitDeletedRepositoriesNode    = "data.betterado_git_deleted_repositories.test"
	gitDeletedRepositoriesBinNode = "data.betterado_git_deleted_repositories.bin"
)

// TestAccDataSourceGitDeletedRepositories_afterDelete creates a repository, deletes it (a later step
// leaves it out of the configuration) and finds it in the deleted repositories of the project, by name:
// with who deleted it and when, and in the recycle bin.
func TestAccDataSourceGitDeletedRepositories_afterDelete(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	var repoID string

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				// A repository that exists is not a deleted one.
				Config: hclGitDeletedRepositories(repoName, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitDeletedRepositoriesNode, "repositories.#", "0"),
					func(s *terraform.State) error {
						res, ok := s.RootModule().Resources["betterado_git_repository.test"]
						if !ok {
							return fmt.Errorf("betterado_git_repository.test not found in the state")
						}
						repoID = res.Primary.ID
						return nil
					},
				),
			},
			{
				// The repository is deleted by this step; the data source was read before that.
				Config: hclGitDeletedRepositories(repoName, false),
			},
			{
				PreConfig: func() { waitForGitDeletedRepository(t, repoName) },
				Config:    hclGitDeletedRepositories(repoName, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitDeletedRepositoriesNode, "repositories.#", "1"),
					resource.TestCheckResourceAttr(gitDeletedRepositoriesNode, "repositories.0.name", repoName),
					func(s *terraform.State) error {
						return resource.TestCheckResourceAttr(gitDeletedRepositoriesNode, "repositories.0.id", repoID)(s)
					},
					resource.TestCheckResourceAttrSet(gitDeletedRepositoriesNode, "repositories.0.project_id"),
					resource.TestCheckResourceAttrSet(gitDeletedRepositoriesNode, "repositories.0.created_date"),
					resource.TestCheckResourceAttrSet(gitDeletedRepositoriesNode, "repositories.0.deleted_date"),
					resource.TestCheckResourceAttrSet(gitDeletedRepositoriesNode, "repositories.0.deleted_by.id"),
					resource.TestCheckResourceAttrSet(gitDeletedRepositoriesNode, "repositories.0.deleted_by.display_name"),
					resource.TestCheckResourceAttr(gitDeletedRepositoriesBinNode, "repositories.#", "1"),
					resource.TestCheckResourceAttr(gitDeletedRepositoriesBinNode, "repositories.0.name", repoName),
					checkGitDeletedRepositoriesAgainstTheService(repoName),
				),
			},
			{
				Config:             hclGitDeletedRepositories(repoName, false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// waitForGitDeletedRepository waits until the service lists the repository as deleted: it lags a delete.
func waitForGitDeletedRepository(t *testing.T, name string) {
	t.Helper()
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("building direct client: %v", err)
	}
	deadline := time.Now().Add(2 * time.Minute)
	for {
		repos, err := clients.GitReposClient.GetRecycleBinRepositories(context.Background(), git.GetRecycleBinRepositoriesArgs{Project: converter.String(SharedFixtureProjectName)})
		if err != nil {
			t.Fatalf("reading the recycle bin: %v", err)
		}
		if repos != nil {
			for _, r := range *repos {
				if r.Name != nil && *r.Name == name {
					return
				}
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("repository %s is not in the recycle bin after 2 minutes", name)
		}
		time.Sleep(3 * time.Second)
	}
}

// checkGitDeletedRepositoriesAgainstTheService reads the recycle bin straight from the API and compares it.
func checkGitDeletedRepositoriesAgainstTheService(name string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[gitDeletedRepositoriesBinNode]
		if !ok {
			return fmt.Errorf("%s not found in the state", gitDeletedRepositoriesBinNode)
		}
		attrs := res.Primary.Attributes
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %w", err)
		}
		repos, err := clients.GitReposClient.GetRecycleBinRepositories(context.Background(), git.GetRecycleBinRepositoriesArgs{Project: converter.String(attrs["project_id"])})
		if err != nil {
			return fmt.Errorf("reading the recycle bin: %w", err)
		}
		if repos != nil {
			for _, r := range *repos {
				if r.Name != nil && *r.Name == name {
					if r.DeletedBy == nil || r.DeletedBy.Id == nil || *r.DeletedBy.Id != attrs["repositories.0.deleted_by.id"] {
						return fmt.Errorf("deleted_by: the service says %v, the data source %s", r.DeletedBy, attrs["repositories.0.deleted_by.id"])
					}
					url := fmt.Sprintf("%s/%s/_apis/git/recycleBin/repositories?api-version=7.1",
						strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), attrs["project_id"])
					_ = testutils.CaptureLiveEvidence("acceptance-data-git_deleted_repositories", url, r)
					return nil
				}
			}
		}
		return fmt.Errorf("repository %s is not in the recycle bin", name)
	}
}

// hclGitDeletedRepositories reads the repositories deleted from the shared fixture project that carry the
// name; the repository itself is in the configuration only when withRepository is set.
func hclGitDeletedRepositories(repoName string, withRepository bool) string {
	hcl := fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

data "betterado_git_deleted_repositories" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
}

data "betterado_git_deleted_repositories" "bin" {
  project_id       = data.betterado_project.test.id
  name             = %[2]q
  recycle_bin_only = true
}
`, SharedFixtureProjectName, repoName)
	if withRepository {
		hcl += fmt.Sprintf(`
resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %q
  initialization {
    init_type = "Clean"
  }
}
`, repoName)
	}
	return hcl
}
