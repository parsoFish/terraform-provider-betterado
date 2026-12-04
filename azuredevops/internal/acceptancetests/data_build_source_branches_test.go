//go:build (all || data_build_source_branches) && !exclude_data_build_source_branches

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func hclBuildSourceBranchesDataSource(repoName, branchName string, byName bool) string {
	name := ""
	if byName {
		name = `branch_name    = "refs/heads/${betterado_git_repository_branch.test.name}"`
	}
	return build06AccRepoHCL(repoName, branchName) + fmt.Sprintf(`
data "betterado_build_source_branches" "test" {
  project_id    = data.betterado_project.test.id
  provider_name = "TfsGit"
  repository    = betterado_git_repository.test.id
  %s
  depends_on    = [betterado_git_repository_branch.test]
}
`, name)
}

func checkBuildSourceBranchesLive() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		repoID, err := build06AccStateAttr(s, "betterado_git_repository.test", "id")
		if err != nil {
			return err
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the ADO client: %w", err)
		}
		got, err := clients.BuildClient.ListBranches(clients.Ctx, build.ListBranchesArgs{
			Project:      converter.String(SharedFixtureProjectName),
			ProviderName: converter.String("TfsGit"),
			Repository:   &repoID,
		})
		if err != nil {
			return fmt.Errorf("listing the branches: %w", err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-build-source-branches",
			fmt.Sprintf("sourceProviders/TfsGit/branches?repository=%s", repoID), got)
		if got == nil || len(*got) != 2 {
			return fmt.Errorf("the API lists %v branches, want 2 (the default branch and the test's)", got)
		}
		return nil
	}
}

// TestAccBuildSourceBranchesDataSource_azureReposGit reads the branches of a repository the test
// created: its default branch and one cut from it. GitHub and Bitbucket repositories need a
// service connection to an external account, which a plain organisation has not got; the data
// source is the same code path for them.
func TestAccBuildSourceBranchesDataSource_azureReposGit(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	branchName := testutils.GenerateResourceName()
	node := "data.betterado_build_source_branches.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             build06AccCheckRepoGone,
		Steps: []resource.TestStep{
			{
				Config: hclBuildSourceBranchesDataSource(repoName, branchName, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "branches.#", "2"),
					resource.TestCheckTypeSetElemAttrPair(node, "branches.*", "betterado_git_repository.test", "default_branch"),
					resource.TestCheckResourceAttrSet(node, "id"),
					checkBuildSourceBranchesContains(node, "refs/heads/"+branchName),
					checkBuildSourceBranchesLive(),
				),
			},
			{
				Config:             hclBuildSourceBranchesDataSource(repoName, branchName, false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclBuildSourceBranchesDataSource(repoName, branchName, true),
				Check:  checkBuildSourceBranchesContains(node, "refs/heads/"+branchName),
			},
		},
	})
}

// checkBuildSourceBranchesContains asserts the data source lists the branch ref.
func checkBuildSourceBranchesContains(node, ref string) resource.TestCheckFunc {
	return resource.TestCheckTypeSetElemAttr(node, "branches.*", ref)
}
