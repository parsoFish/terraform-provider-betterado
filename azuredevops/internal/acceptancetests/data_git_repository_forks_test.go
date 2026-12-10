//go:build (all || data_git_repository_forks) && !exclude_data_git_repository_forks

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccGitRepositoryForks_dataSource lists the forks of a repository: one with
// no fork yet, and the same repository after a fork is created from it.
func TestAccGitRepositoryForks_dataSource(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	forkName := testutils.GenerateResourceName()
	forks := "data.betterado_git_repository_forks.test"
	explicit := "data.betterado_git_repository_forks.explicit"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepositoryForks(repoName, forkName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(forks, "repository_id", "betterado_git_repository.test", "id"),
					resource.TestCheckResourceAttrPair(forks, "id", "betterado_git_repository.test", "id"),
					resource.TestCheckResourceAttrSet(forks, "collection_id"),
					resource.TestCheckResourceAttr(forks, "forks.#", "1"),
					resource.TestCheckResourceAttrPair(forks, "forks.0.id", "betterado_git_repository.fork", "id"),
					resource.TestCheckResourceAttr(forks, "forks.0.name", forkName),
					resource.TestCheckResourceAttr(forks, "forks.0.is_fork", "true"),
					resource.TestCheckResourceAttrPair(forks, "forks.0.project_id", "betterado_git_repository.fork", "project_id"),
					resource.TestCheckResourceAttr(forks, "forks.0.project_name", SharedFixtureProjectName),
					resource.TestCheckResourceAttrPair(forks, "forks.0.collection_id", forks, "collection_id"),
					resource.TestCheckResourceAttrSet(forks, "forks.0.remote_url"),
					resource.TestCheckResourceAttrSet(forks, "forks.0.url"),
					// The same listing with the collection named explicitly.
					resource.TestCheckResourceAttrPair(explicit, "collection_id", forks, "collection_id"),
					resource.TestCheckResourceAttr(explicit, "forks.#", "1"),
					gitRepositoryForksEvidence(forks),
				),
			},
			// Idempotency: the same configuration plans to no change.
			{
				Config:             hclGitRepositoryForks(repoName, forkName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccGitRepositoryForks_dataSourceNoForks reads a repository nobody has forked.
func TestAccGitRepositoryForks_dataSourceNoForks(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	forks := "data.betterado_git_repository_forks.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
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

data "betterado_git_repository_forks" "test" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
}
`, SharedFixtureProjectName, repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(forks, "forks.#", "0"),
					resource.TestCheckResourceAttrSet(forks, "collection_id"),
				),
			},
		},
	})
}

func hclGitRepositoryForks(repoName, forkName string) string {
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

data "betterado_git_repository_forks" "test" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
  depends_on    = [betterado_git_repository.fork]
}

data "betterado_git_repository_forks" "explicit" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
  collection_id = data.betterado_git_repository_forks.test.collection_id
}
`, SharedFixtureProjectName, repoName, forkName)
}

// gitRepositoryForksEvidence captures one live response for the forks route.
func gitRepositoryForksEvidence(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		collection, err := uuid.Parse(rs.Primary.Attributes["collection_id"])
		if err != nil {
			return err
		}
		forks, err := clients.GitReposClient.GetForks(context.Background(), git.GetForksArgs{
			RepositoryNameOrId: converter.String(rs.Primary.Attributes["repository_id"]),
			Project:            converter.String(rs.Primary.Attributes["project_id"]),
			CollectionId:       &collection,
		})
		if err != nil {
			return fmt.Errorf("reading forks for evidence: %w", err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-git_repository_forks",
			fmt.Sprintf("%s/%s/_apis/git/repositories/%s/forks/%s", os.Getenv("AZDO_ORG_SERVICE_URL"), rs.Primary.Attributes["project_id"], rs.Primary.Attributes["repository_id"], collection), forks)
		return nil
	}
}
