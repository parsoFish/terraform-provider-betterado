//go:build (all || data_git_pull_request_reviewers) && !exclude_data_git_pull_request_reviewers

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	gitPullRequestReviewersNode   = "data.betterado_git_pull_request_reviewers.test"
	gitPullRequestReviewersPRNode = "betterado_git_pull_request.test"
)

// TestAccDataSourceGitPullRequestReviewers_basic reads the reviewers of a pull request: none at first,
// then the identity running Terraform, added as a required and flagged reviewer.
func TestAccDataSourceGitPullRequestReviewers_basic(t *testing.T) {
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitPullRequestReviewersDataSource(repoName, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(gitPullRequestReviewersNode, "pull_request_id", gitPullRequestReviewersPRNode, "pull_request_id"),
					resource.TestCheckResourceAttr(gitPullRequestReviewersNode, "reviewers.#", "0"),
				),
			},
			{
				Config: hclGitPullRequestReviewersDataSource(repoName, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(gitPullRequestReviewersNode, "id"),
					resource.TestCheckResourceAttr(gitPullRequestReviewersNode, "reviewers.#", "1"),
					resource.TestCheckResourceAttrPair(gitPullRequestReviewersNode, "reviewers.0.id", gitPullRequestReviewersPRNode, "created_by.id"),
					resource.TestCheckResourceAttrSet(gitPullRequestReviewersNode, "reviewers.0.display_name"),
					resource.TestCheckResourceAttr(gitPullRequestReviewersNode, "reviewers.0.is_required", "true"),
					resource.TestCheckResourceAttr(gitPullRequestReviewersNode, "reviewers.0.is_flagged", "true"),
					resource.TestCheckResourceAttr(gitPullRequestReviewersNode, "reviewers.0.has_declined", "false"),
					resource.TestCheckResourceAttr(gitPullRequestReviewersNode, "reviewers.0.vote", "0"),
					resource.TestCheckResourceAttr(gitPullRequestReviewersNode, "reviewers.0.voted_for.#", "0"),
					resource.TestCheckResourceAttr(gitPullRequestReviewersNode, "reviewers.0.is_deleted_in_origin", "false"),
					checkGitPullRequestReviewersAgainstTheService(),
				),
			},
			{
				Config:             hclGitPullRequestReviewersDataSource(repoName, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkGitPullRequestReviewersAgainstTheService reads the reviewers straight from the API and compares them.
func checkGitPullRequestReviewersAgainstTheService() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[gitPullRequestReviewersNode]
		if !ok {
			return fmt.Errorf("%s not found in the state", gitPullRequestReviewersNode)
		}
		attrs := res.Primary.Attributes
		id, err := strconv.Atoi(attrs["pull_request_id"])
		if err != nil {
			return fmt.Errorf("pull_request_id %q: %w", attrs["pull_request_id"], err)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %w", err)
		}
		reviewers, err := clients.GitReposClient.GetPullRequestReviewers(context.Background(), git.GetPullRequestReviewersArgs{
			Project:       converter.String(attrs["project_id"]),
			RepositoryId:  converter.String(attrs["repository_id"]),
			PullRequestId: converter.Int(id),
		})
		if err != nil {
			return fmt.Errorf("reading the reviewers: %w", err)
		}
		if reviewers == nil || len(*reviewers) != 1 || (*reviewers)[0].Id == nil || *(*reviewers)[0].Id != attrs["reviewers.0.id"] {
			return fmt.Errorf("the service lists reviewers %v, the data source %s", reviewers, attrs["reviewers.0.id"])
		}
		url := fmt.Sprintf("%s/%s/_apis/git/repositories/%s/pullRequests/%s/reviewers?api-version=7.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), attrs["project_id"], attrs["repository_id"], attrs["pull_request_id"])
		_ = testutils.CaptureLiveEvidence("acceptance-data-git_pull_request_reviewers", url, reviewers)
		return nil
	}
}

// hclGitPullRequestReviewersDataSource reads the reviewers of the pull request, after adding its creator as a
// reviewer when withReviewer is set.
func hclGitPullRequestReviewersDataSource(repoName string, withReviewer bool) string {
	hcl := gitPullRequestIterationsBaseHCL(repoName)
	dependsOn := ""
	if withReviewer {
		hcl += `
resource "betterado_git_pull_request_reviewer" "test" {
  project_id      = data.betterado_project.test.id
  repository_id   = betterado_git_repository.test.id
  pull_request_id = betterado_git_pull_request.test.pull_request_id
  reviewer_id     = betterado_git_pull_request.test.created_by.id
  is_required     = true
  is_flagged      = true
}
`
		dependsOn = "\n  depends_on      = [betterado_git_pull_request_reviewer.test]"
	}
	return hcl + fmt.Sprintf(`
data "betterado_git_pull_request_reviewers" "test" {
  project_id      = data.betterado_project.test.id
  repository_id   = betterado_git_repository.test.id
  pull_request_id = betterado_git_pull_request.test.pull_request_id%s
}
`, dependsOn)
}
