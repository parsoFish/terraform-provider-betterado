//go:build (all || data_git_repository_branch) && !exclude_data_git_repository_branch

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/tfhelper"
)

func gitBranchAccDataHCL(repoName, branchName string) string {
	return gitBranchAccLockHCL(repoName, branchName, false) + `
data "betterado_git_repository_branch" "test" {
  repository_id = betterado_git_repository_branch.test.repository_id
  name          = betterado_git_repository_branch.test.name
}
`
}

func TestAccGitRepositoryBranchDataSource_basic(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	branchName := testutils.GenerateResourceName()
	dsNode := "data.betterado_git_repository_branch.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: gitBranchAccDataHCL(repoName, branchName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dsNode, "id", gitBranchAccNode, "id"),
					resource.TestCheckResourceAttr(dsNode, "name", branchName),
					resource.TestCheckResourceAttrPair(dsNode, "last_commit_id", gitBranchAccNode, "last_commit_id"),
					resource.TestCheckResourceAttrPair(dsNode, "last_commit_comment", gitBranchAccNode, "last_commit_comment"),
					resource.TestCheckResourceAttrPair(dsNode, "last_commit_author.name", gitBranchAccNode, "last_commit_author.name"),
					resource.TestCheckResourceAttrPair(dsNode, "last_commit_author.email", gitBranchAccNode, "last_commit_author.email"),
					resource.TestCheckResourceAttrPair(dsNode, "last_commit_committer.name", gitBranchAccNode, "last_commit_committer.name"),
					resource.TestCheckResourceAttrPair(dsNode, "creator", gitBranchAccNode, "creator"),
					resource.TestCheckResourceAttr(dsNode, "is_locked", "false"),
					resource.TestCheckResourceAttr(dsNode, "locked_by", ""),
					resource.TestCheckResourceAttr(dsNode, "statuses.#", "0"),
					resource.TestCheckResourceAttrSet(dsNode, "creator"),
					func(s *terraform.State) error {
						res, ok := s.RootModule().Resources[dsNode]
						if !ok {
							return fmt.Errorf("%s is not in the state", dsNode)
						}
						repoID, name, err := tfhelper.ParseGitRepoBranchID(res.Primary.ID)
						if err != nil {
							return err
						}
						clients, err := getDirectClient()
						if err != nil {
							return err
						}
						branch, err := clients.GitReposClient.GetBranch(context.Background(), git.GetBranchArgs{RepositoryId: &repoID, Name: &name})
						if err != nil {
							return fmt.Errorf("reading branch %s: %w", name, err)
						}
						if got, want := res.Primary.Attributes["last_commit_id"], *branch.Commit.CommitId; got != want {
							return fmt.Errorf("last_commit_id = %q, the service serves %q", got, want)
						}
						url := fmt.Sprintf("%s/_apis/git/repositories/%s/stats/branches?name=%s&api-version=7.1",
							strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), repoID, name)
						_ = testutils.CaptureLiveEvidence("acceptance-data-git-repository-branch", url, branch)
						return nil
					},
				),
			},
			{
				Config:             gitBranchAccDataHCL(repoName, branchName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccGitRepositoryBranchDataSource_notFound(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	branchName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: gitBranchAccRepoHCL(repoName) + fmt.Sprintf(`
data "betterado_git_repository_branch" "test" {
  repository_id = betterado_git_repository.test.id
  name          = "%s"
}
`, branchName),
				ExpectError: regexp.MustCompile(`(?s)Branch\s+not\s+found`),
			},
		},
	})
}
