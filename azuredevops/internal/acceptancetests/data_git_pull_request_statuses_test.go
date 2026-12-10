//go:build (all || data_git_pull_request_statuses) && !exclude_data_git_pull_request_statuses

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	gitPRStatusesNode          = "data.betterado_git_pull_request_statuses.test"
	gitPRStatusesIterationNode = "data.betterado_git_pull_request_statuses.iteration"
)

// TestAccDataSourceGitPullRequestStatuses_basic reads the statuses of a pull request: none at first, then
// the one posted for the pull request and the one posted for its first iteration.
func TestAccDataSourceGitPullRequestStatuses_basic(t *testing.T) {
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitPRStatuses(repoName, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(gitPRStatusesNode, "pull_request_id", "betterado_git_pull_request.test", "pull_request_id"),
					resource.TestCheckResourceAttr(gitPRStatusesNode, "statuses.#", "0"),
					resource.TestCheckResourceAttr(gitPRStatusesIterationNode, "statuses.#", "0"),
				),
			},
			{
				Config: hclGitPRStatuses(repoName, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(gitPRStatusesNode, "id"),
					resource.TestCheckResourceAttr(gitPRStatusesNode, "statuses.#", "2"),
					checkGitPRStatusesEntry(gitPRStatusesNode, "ci-build", "betterado_git_pull_request_status.test", "pending", "building"),
					checkGitPRStatusesEntry(gitPRStatusesNode, "iteration-check", "betterado_git_pull_request_status.iteration", "failed", ""),
					resource.TestCheckResourceAttr(gitPRStatusesIterationNode, "statuses.#", "1"),
					resource.TestCheckResourceAttr(gitPRStatusesIterationNode, "statuses.0.context_name", "iteration-check"),
					resource.TestCheckResourceAttr(gitPRStatusesIterationNode, "statuses.0.iteration_id", "1"),
					checkGitPRStatusesAgainstTheService(),
				),
			},
			{
				Config:             hclGitPRStatuses(repoName, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkGitPRStatusesEntry asserts the entry of the data source with the given context name is the status
// the resource manages.
func checkGitPRStatusesEntry(node, contextName, resourceNode, state, description string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in the state", node)
		}
		res, ok := s.RootModule().Resources[resourceNode]
		if !ok {
			return fmt.Errorf("%s not found in the state", resourceNode)
		}
		count, err := strconv.Atoi(ds.Primary.Attributes["statuses.#"])
		if err != nil {
			return fmt.Errorf("statuses.# %q: %w", ds.Primary.Attributes["statuses.#"], err)
		}
		for i := 0; i < count; i++ {
			prefix := fmt.Sprintf("statuses.%d.", i)
			if ds.Primary.Attributes[prefix+"context_name"] != contextName {
				continue
			}
			for attr, want := range map[string]string{
				"status_id":     res.Primary.Attributes["status_id"],
				"state":         state,
				"created_by.id": res.Primary.Attributes["created_by.id"],
				"creation_date": res.Primary.Attributes["creation_date"],
				"description":   description,
				"context_genre": res.Primary.Attributes["context_genre"],
				"target_url":    res.Primary.Attributes["target_url"],
				"iteration_id":  res.Primary.Attributes["iteration_id"],
			} {
				// An attribute the status was not given is absent on both sides.
				if want == "" {
					continue
				}
				if got := ds.Primary.Attributes[prefix+attr]; got != want {
					return fmt.Errorf("status %q: %s is %q, the resource has %q", contextName, attr, got, want)
				}
			}
			return nil
		}
		return fmt.Errorf("%s lists no status %q", node, contextName)
	}
}

// checkGitPRStatusesAgainstTheService reads the statuses straight from the API and compares them.
func checkGitPRStatusesAgainstTheService() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[gitPRStatusesNode]
		if !ok {
			return fmt.Errorf("%s not found in the state", gitPRStatusesNode)
		}
		attrs := ds.Primary.Attributes
		id, err := strconv.Atoi(attrs["pull_request_id"])
		if err != nil {
			return fmt.Errorf("pull_request_id %q: %w", attrs["pull_request_id"], err)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %w", err)
		}
		statuses, err := clients.GitReposClient.GetPullRequestStatuses(context.Background(), git.GetPullRequestStatusesArgs{
			Project:       converter.String(attrs["project_id"]),
			RepositoryId:  converter.String(attrs["repository_id"]),
			PullRequestId: converter.Int(id),
		})
		if err != nil {
			return fmt.Errorf("reading the statuses: %w", err)
		}
		if statuses == nil || strconv.Itoa(len(*statuses)) != attrs["statuses.#"] {
			return fmt.Errorf("the service lists %v statuses, the data source %s", statuses, attrs["statuses.#"])
		}
		url := gitPRStatusFixtureEvidenceURL(attrs["project_id"], attrs["repository_id"],
			"pullRequests/"+attrs["pull_request_id"]+"/statuses?api-version=7.1")
		_ = testutils.CaptureLiveEvidence("acceptance-data-git_pull_request_statuses", url, statuses)
		return nil
	}
}

// hclGitPRStatuses reads the statuses of the pull request of the fixture, after posting one for the pull
// request and one for its first iteration when withStatuses is set.
func hclGitPRStatuses(repoName string, withStatuses bool) string {
	if !withStatuses {
		return gitPRStatusFixturePullRequestHCL(repoName) + `
data "betterado_git_pull_request_statuses" "test" {
  project_id      = data.betterado_project.test.id
  repository_id   = betterado_git_repository.test.id
  pull_request_id = betterado_git_pull_request.test.pull_request_id
}

data "betterado_git_pull_request_statuses" "iteration" {
  project_id      = data.betterado_project.test.id
  repository_id   = betterado_git_repository.test.id
  pull_request_id = betterado_git_pull_request.test.pull_request_id
  iteration_id    = 1
}
`
	}
	return gitPRStatusFixturePullRequestHCL(repoName) + `
resource "betterado_git_pull_request_status" "test" {
  project_id      = data.betterado_project.test.id
  repository_id   = betterado_git_repository.test.id
  pull_request_id = betterado_git_pull_request.test.pull_request_id
  context_name    = "ci-build"
  context_genre   = "test-suite"
  state           = "pending"
  description     = "building"
  target_url      = "https://example.test/builds/1"
}

resource "betterado_git_pull_request_status" "iteration" {
  project_id      = data.betterado_project.test.id
  repository_id   = betterado_git_repository.test.id
  pull_request_id = betterado_git_pull_request.test.pull_request_id
  iteration_id    = 1
  context_name    = "iteration-check"
  state           = "failed"
}

data "betterado_git_pull_request_statuses" "test" {
  project_id      = data.betterado_project.test.id
  repository_id   = betterado_git_repository.test.id
  pull_request_id = betterado_git_pull_request.test.pull_request_id
  depends_on      = [betterado_git_pull_request_status.test, betterado_git_pull_request_status.iteration]
}

data "betterado_git_pull_request_statuses" "iteration" {
  project_id      = data.betterado_project.test.id
  repository_id   = betterado_git_repository.test.id
  pull_request_id = betterado_git_pull_request.test.pull_request_id
  iteration_id    = 1
  depends_on      = [betterado_git_pull_request_status.test, betterado_git_pull_request_status.iteration]
}
`
}
