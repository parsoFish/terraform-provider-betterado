//go:build (all || data_build_source_pull_request) && !exclude_data_build_source_pull_request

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

func hclBuildSourcePullRequestDataSource(repoName, branchName string, pr *build06AccPullRequest) string {
	return build06AccRepoHCL(repoName, branchName) + fmt.Sprintf(`
data "betterado_build_source_pull_request" "test" {
  project_id      = data.betterado_project.test.id
  provider_name   = "TfsGit"
  repository_id   = %q
  pull_request_id = %q
}
`, pr.RepositoryID, pr.ID)
}

func checkBuildSourcePullRequestLive(pr *build06AccPullRequest) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the ADO client: %w", err)
		}
		got, err := clients.BuildClient.GetPullRequest(clients.Ctx, build.GetPullRequestArgs{
			Project:       converter.String(SharedFixtureProjectName),
			ProviderName:  converter.String("TfsGit"),
			PullRequestId: &pr.ID,
			RepositoryId:  &pr.RepositoryID,
		})
		if err != nil {
			return fmt.Errorf("reading pull request %s: %w", pr.ID, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-build-source-pull-request",
			fmt.Sprintf("sourceProviders/TfsGit/pullRequests/%s?repositoryId=%s", pr.ID, pr.RepositoryID), got)
		node := "data.betterado_build_source_pull_request.test"
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr(node, "title", converter.ToString(got.Title, "")),
			resource.TestCheckResourceAttr(node, "current_state", converter.ToString(got.CurrentState, "")),
			resource.TestCheckResourceAttr(node, "source_branch_ref", converter.ToString(got.SourceBranchRef, "")),
			resource.TestCheckResourceAttr(node, "target_branch_ref", converter.ToString(got.TargetBranchRef, "")),
		)(s)
	}
}

// TestAccBuildSourcePullRequestDataSource_azureReposGit opens a pull request on a repository the
// test created (a commit on a branch, a pull request to the default branch) and reads it back
// through the build service. GitHub pull requests need a service connection to an external
// account, which a plain organisation has not got; the data source is the same code path for them.
func TestAccBuildSourcePullRequestDataSource_azureReposGit(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	branchName := testutils.GenerateResourceName()
	node := "data.betterado_build_source_pull_request.test"
	pr := &build06AccPullRequest{}
	stepConfig := build06AccLazyConfig(t, func() string {
		if pr.ID == "" {
			return ""
		}
		return hclBuildSourcePullRequestDataSource(repoName, branchName, pr)
	})

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             build06AccCheckRepoGone,
		Steps: []resource.TestStep{
			{
				Config: build06AccRepoHCL(repoName, branchName),
				Check:  build06AccOpenPullRequest(pr),
			},
			{
				ConfigFile: stepConfig,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrPtr(node, "pull_request_id", &pr.ID),
					resource.TestCheckResourceAttrPtr(node, "title", &pr.Title),
					resource.TestCheckResourceAttr(node, "current_state", "Active"),
					resource.TestCheckResourceAttr(node, "source_branch_ref", "refs/heads/"+branchName),
					resource.TestCheckResourceAttrPair(node, "target_branch_ref", "betterado_git_repository.test", "default_branch"),
					resource.TestCheckResourceAttrSet(node, "author.display_name"),
					checkBuildSourcePullRequestLive(pr),
				),
			},
			{
				ConfigFile:         stepConfig,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}
