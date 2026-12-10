//go:build (all || data_build_source_repositories) && !exclude_data_build_source_repositories

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func hclBuildSourceRepositoriesDataSource(repoName, branchName string, byRepository bool) string {
	repository := ""
	if byRepository {
		repository = "repository    = betterado_git_repository.test.id"
	}
	return build06AccRepoHCL(repoName, branchName) + fmt.Sprintf(`
data "betterado_build_source_repositories" "test" {
  project_id    = data.betterado_project.test.id
  provider_name = "TfsGit"
  %s
}
`, repository)
}

func checkBuildSourceRepositoryLive() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		repoID, err := build06AccStateAttr(s, "betterado_git_repository.test", "id")
		if err != nil {
			return err
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the ADO client: %w", err)
		}
		got, err := clients.BuildClient.ListRepositories(context.Background(), build.ListRepositoriesArgs{
			Project:      converter.String(SharedFixtureProjectName),
			ProviderName: converter.String("TfsGit"),
			Repository:   &repoID,
		})
		if err != nil {
			return fmt.Errorf("listing the repositories: %w", err)
		}
		if got == nil || got.Repositories == nil || len(*got.Repositories) != 1 {
			return fmt.Errorf("the API lists %v repositories for %s, want 1", got, repoID)
		}
		repo := (*got.Repositories)[0]
		_ = testutils.CaptureLiveEvidence("acceptance-data-build-source-repositories",
			fmt.Sprintf("sourceProviders/TfsGit/repositories?repository=%s", repoID), got)
		node := "data.betterado_build_source_repositories.test"
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr(node, "repositories.0.id", converter.ToString(repo.Id, "")),
			resource.TestCheckResourceAttr(node, "repositories.0.url", converter.ToString(repo.Url, "")),
			resource.TestCheckResourceAttr(node, "repositories.0.default_branch", converter.ToString(repo.DefaultBranch, "")),
		)(s)
	}
}

// TestAccBuildSourceRepositoriesDataSource_azureReposGit reads one Azure Repos Git repository
// through the build service. Azure Repos Git lists no repositories without a name (the service says
// it does not support the query), so the test asks for the one it created, then without a name.
// The GitHub and Bitbucket providers need a service connection to an external account, which a
// plain organisation has not got; the data source is the same code path for them.
func TestAccBuildSourceRepositoriesDataSource_azureReposGit(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	branchName := testutils.GenerateResourceName()
	node := "data.betterado_build_source_repositories.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             build06AccCheckRepoGone,
		Steps: []resource.TestStep{
			{
				Config: hclBuildSourceRepositoriesDataSource(repoName, branchName, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "repositories.#", "1"),
					resource.TestCheckResourceAttr(node, "repositories.0.name", repoName),
					resource.TestCheckResourceAttr(node, "repositories.0.full_name", repoName),
					resource.TestCheckResourceAttr(node, "repositories.0.source_provider_name", "TfsGit"),
					resource.TestCheckResourceAttrPair(node, "repositories.0.id", "betterado_git_repository.test", "id"),
					resource.TestCheckResourceAttrPair(node, "repositories.0.default_branch", "betterado_git_repository.test", "default_branch"),
					resource.TestCheckResourceAttrSet(node, "repositories.0.url"),
					resource.TestCheckResourceAttrSet(node, "repositories.0.properties.%"),
					checkBuildSourceRepositoryLive(),
				),
			},
			{
				Config:             hclBuildSourceRepositoriesDataSource(repoName, branchName, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclBuildSourceRepositoriesDataSource(repoName, branchName, false),
				Check:  resource.TestCheckResourceAttr(node, "repositories.#", "0"),
			},
		},
	})
}
