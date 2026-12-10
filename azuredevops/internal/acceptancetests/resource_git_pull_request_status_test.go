//go:build (all || resource_git_pull_request_status) && !exclude_resource_git_pull_request_status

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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const gitPRStatusNode = "betterado_git_pull_request_status.test"

// TestAccGitPullRequestStatus_basic posts a status on a pull request, updates its state, description and
// target URL, imports it, and removes it while the pull request stays.
func TestAccGitPullRequestStatus_basic(t *testing.T) {
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitPRStatusDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitPRStatus(repoName, "pending", "building", "https://example.test/builds/1"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPRStatusNode, "context_name", "ci-build"),
					resource.TestCheckResourceAttr(gitPRStatusNode, "context_genre", "test-suite"),
					resource.TestCheckResourceAttr(gitPRStatusNode, "state", "pending"),
					resource.TestCheckResourceAttr(gitPRStatusNode, "description", "building"),
					resource.TestCheckResourceAttr(gitPRStatusNode, "target_url", "https://example.test/builds/1"),
					resource.TestCheckNoResourceAttr(gitPRStatusNode, "iteration_id"),
					resource.TestCheckResourceAttrPair(gitPRStatusNode, "pull_request_id", "betterado_git_pull_request.test", "pull_request_id"),
					resource.TestCheckResourceAttrSet(gitPRStatusNode, "status_id"),
					resource.TestCheckResourceAttrSet(gitPRStatusNode, "created_by.id"),
					resource.TestCheckResourceAttrSet(gitPRStatusNode, "created_by.display_name"),
					resource.TestCheckResourceAttrSet(gitPRStatusNode, "creation_date"),
					resource.TestCheckResourceAttrSet(gitPRStatusNode, "updated_date"),
					captureGitPRStatusEvidence(),
					checkGitPRStatusLive(func(status *git.GitPullRequestStatus) error {
						if *status.State != git.GitStatusStateValues.Pending || *status.Description != "building" ||
							*status.TargetUrl != "https://example.test/builds/1" || *status.Context.Name != "ci-build" || *status.Context.Genre != "test-suite" {
							return fmt.Errorf("live status: state=%v description=%q target=%q context=%v", *status.State, *status.Description, *status.TargetUrl, *status.Context)
						}
						return nil
					}),
				),
			},
			{
				Config:             hclGitPRStatus(repoName, "pending", "building", "https://example.test/builds/1"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclGitPRStatus(repoName, "succeeded", "built", "https://example.test/builds/2"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPRStatusNode, "state", "succeeded"),
					resource.TestCheckResourceAttr(gitPRStatusNode, "description", "built"),
					resource.TestCheckResourceAttr(gitPRStatusNode, "target_url", "https://example.test/builds/2"),
					checkGitPRStatusLive(func(status *git.GitPullRequestStatus) error {
						if *status.State != git.GitStatusStateValues.Succeeded || *status.Description != "built" || *status.TargetUrl != "https://example.test/builds/2" {
							return fmt.Errorf("live status: state=%v description=%q target=%q", *status.State, *status.Description, *status.TargetUrl)
						}
						return nil
					}),
					checkGitPRStatusOnlyOne(),
				),
			},
			{
				Config:             hclGitPRStatus(repoName, "succeeded", "built", "https://example.test/builds/2"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      gitPRStatusNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// The status is removed, the pull request stays.
				Config: gitPRStatusFixturePullRequestHCL(repoName),
				Check:  checkGitPRStatusRemovedFromThePullRequest(),
			},
		},
	})
}

// TestAccGitPullRequestStatus_iteration posts a status on the first iteration of a pull request, checks
// that the service shows it through the iteration's own route (the status of an iteration is the one
// object of the pull request's statuses, which is why there is no second type for it), updates it,
// imports it and removes it.
func TestAccGitPullRequestStatus_iteration(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	config := hclGitPRStatusOfIteration(repoName, "failed", "first look")
	updated := hclGitPRStatusOfIteration(repoName, "succeeded", "second look")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitPRStatusDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPRStatusNode, "iteration_id", "1"),
					resource.TestCheckResourceAttr(gitPRStatusNode, "context_name", "iteration-check"),
					resource.TestCheckNoResourceAttr(gitPRStatusNode, "context_genre"),
					resource.TestCheckResourceAttr(gitPRStatusNode, "state", "failed"),
					resource.TestCheckResourceAttr(gitPRStatusNode, "description", "first look"),
					resource.TestCheckResourceAttrSet(gitPRStatusNode, "status_id"),
					checkGitPRStatusLive(func(status *git.GitPullRequestStatus) error {
						if status.IterationId == nil || *status.IterationId != 1 {
							return fmt.Errorf("live status iteration: %v", status.IterationId)
						}
						return nil
					}),
					checkGitPRStatusOnIterationRoute("failed", "first look"),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPRStatusNode, "iteration_id", "1"),
					resource.TestCheckResourceAttr(gitPRStatusNode, "state", "succeeded"),
					resource.TestCheckResourceAttr(gitPRStatusNode, "description", "second look"),
					checkGitPRStatusOnIterationRoute("succeeded", "second look"),
					checkGitPRStatusOnlyOne(),
				),
			},
			{
				Config:             updated,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      gitPRStatusNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// checkGitPRStatusOnIterationRoute asserts the iteration's own route returns the status the resource holds.
func checkGitPRStatusOnIterationRoute(state, description string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[gitPRStatusNode]
		if !ok {
			return fmt.Errorf("%s not found in the state", gitPRStatusNode)
		}
		attrs := res.Primary.Attributes
		numbers := make(map[string]int, 3)
		for _, key := range []string{"pull_request_id", "iteration_id", "status_id"} {
			n, err := strconv.Atoi(attrs[key])
			if err != nil {
				return fmt.Errorf("%s %q: %w", key, attrs[key], err)
			}
			numbers[key] = n
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %w", err)
		}
		status, err := clients.GitReposClient.GetPullRequestIterationStatus(context.Background(), git.GetPullRequestIterationStatusArgs{
			Project:       converter.String(attrs["project_id"]),
			RepositoryId:  converter.String(attrs["repository_id"]),
			PullRequestId: converter.Int(numbers["pull_request_id"]),
			IterationId:   converter.Int(numbers["iteration_id"]),
			StatusId:      converter.Int(numbers["status_id"]),
		})
		if err != nil {
			return fmt.Errorf("reading the status through the iteration route: %w", err)
		}
		if status == nil || status.Id == nil || *status.Id != numbers["status_id"] || status.State == nil || string(*status.State) != state ||
			status.Description == nil || *status.Description != description {
			return fmt.Errorf("the iteration route answers %+v, want status %d in state %s with description %q", status, numbers["status_id"], state, description)
		}
		return nil
	}
}

// hclGitPRStatus is the pull request of the fixture with a status of the given state on it.
func hclGitPRStatus(repoName, state, description, targetURL string) string {
	return gitPRStatusFixturePullRequestHCL(repoName) + fmt.Sprintf(`
resource "betterado_git_pull_request_status" "test" {
  project_id      = data.betterado_project.test.id
  repository_id   = betterado_git_repository.test.id
  pull_request_id = betterado_git_pull_request.test.pull_request_id
  context_name    = "ci-build"
  context_genre   = "test-suite"
  state           = %[1]q
  description     = %[2]q
  target_url      = %[3]q
}
`, state, description, targetURL)
}

// hclGitPRStatusOfIteration is the pull request of the fixture with a status on its first iteration.
func hclGitPRStatusOfIteration(repoName, state, description string) string {
	return gitPRStatusFixturePullRequestHCL(repoName) + fmt.Sprintf(`
resource "betterado_git_pull_request_status" "test" {
  project_id      = data.betterado_project.test.id
  repository_id   = betterado_git_repository.test.id
  pull_request_id = betterado_git_pull_request.test.pull_request_id
  iteration_id    = 1
  context_name    = "iteration-check"
  state           = %[1]q
  description     = %[2]q
}
`, state, description)
}

// gitPRStatusLiveStatuses reads every status of the pull request behind the resource straight from the API.
func gitPRStatusLiveStatuses(s *terraform.State) (*[]git.GitPullRequestStatus, map[string]string, error) {
	res, ok := s.RootModule().Resources[gitPRStatusNode]
	if !ok {
		return nil, nil, fmt.Errorf("%s not found in the state", gitPRStatusNode)
	}
	attrs := res.Primary.Attributes
	pullRequestID, err := strconv.Atoi(attrs["pull_request_id"])
	if err != nil {
		return nil, nil, fmt.Errorf("pull_request_id %q: %w", attrs["pull_request_id"], err)
	}
	clients, err := getDirectClient()
	if err != nil {
		return nil, nil, fmt.Errorf("building direct client: %w", err)
	}
	statuses, err := clients.GitReposClient.GetPullRequestStatuses(context.Background(), git.GetPullRequestStatusesArgs{
		Project:       converter.String(attrs["project_id"]),
		RepositoryId:  converter.String(attrs["repository_id"]),
		PullRequestId: converter.Int(pullRequestID),
	})
	return statuses, attrs, err
}

// checkGitPRStatusLive reads the status behind the resource from the API and hands it to check.
func checkGitPRStatusLive(check func(*git.GitPullRequestStatus) error) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		statuses, attrs, err := gitPRStatusLiveStatuses(s)
		if err != nil {
			return fmt.Errorf("reading the statuses: %w", err)
		}
		id, err := strconv.Atoi(attrs["status_id"])
		if err != nil {
			return fmt.Errorf("status_id %q: %w", attrs["status_id"], err)
		}
		if statuses != nil {
			for i := range *statuses {
				if (*statuses)[i].Id != nil && *(*statuses)[i].Id == id {
					return check(&(*statuses)[i])
				}
			}
		}
		return fmt.Errorf("the service lists no status %d on the pull request", id)
	}
}

// checkGitPRStatusOnlyOne asserts an update left one status of the context on the pull request.
func checkGitPRStatusOnlyOne() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		statuses, _, err := gitPRStatusLiveStatuses(s)
		if err != nil {
			return fmt.Errorf("reading the statuses: %w", err)
		}
		if statuses == nil || len(*statuses) != 1 {
			return fmt.Errorf("the service lists %v statuses after the update, want exactly 1", statuses)
		}
		return nil
	}
}

// captureGitPRStatusEvidence records the statuses of the pull request.
func captureGitPRStatusEvidence() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		statuses, attrs, err := gitPRStatusLiveStatuses(s)
		if err != nil {
			return fmt.Errorf("reading the statuses: %w", err)
		}
		url := gitPRStatusFixtureEvidenceURL(attrs["project_id"], attrs["repository_id"],
			"pullRequests/"+attrs["pull_request_id"]+"/statuses?api-version=7.1")
		_ = testutils.CaptureLiveEvidence("acceptance-resource-git_pull_request_status", url, statuses)
		return nil
	}
}

// checkGitPRStatusRemovedFromThePullRequest asserts no status is left on the pull request once the
// resource is gone from the configuration. It reads the pull request of the state that is left.
func checkGitPRStatusRemovedFromThePullRequest() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		pr, ok := s.RootModule().Resources["betterado_git_pull_request.test"]
		if !ok {
			return fmt.Errorf("the pull request is not in the state")
		}
		id, err := strconv.Atoi(pr.Primary.Attributes["pull_request_id"])
		if err != nil {
			return fmt.Errorf("pull_request_id %q: %w", pr.Primary.Attributes["pull_request_id"], err)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %w", err)
		}
		return testutils.EventuallyGone(func() error {
			statuses, err := clients.GitReposClient.GetPullRequestStatuses(context.Background(), git.GetPullRequestStatusesArgs{
				Project:       converter.String(pr.Primary.Attributes["project_id"]),
				RepositoryId:  converter.String(pr.Primary.Attributes["repository_id"]),
				PullRequestId: converter.Int(id),
			})
			if err != nil {
				return fmt.Errorf("reading the statuses: %w", err)
			}
			if statuses != nil && len(*statuses) > 0 {
				return fmt.Errorf("%d status(es) remain on the pull request after the resource was removed", len(*statuses))
			}
			return nil
		})
	}
}

// checkGitPRStatusDestroyed asserts the statuses of the test are gone once destroyed: the pull request
// (or its repository) went with them, or the service no longer knows the status.
func checkGitPRStatusDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("building direct client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_git_pull_request_status" {
			continue
		}
		attrs := res.Primary.Attributes
		pullRequestID, err := strconv.Atoi(attrs["pull_request_id"])
		if err != nil {
			return fmt.Errorf("pull_request_id %q: %w", attrs["pull_request_id"], err)
		}
		statusID, err := strconv.Atoi(attrs["status_id"])
		if err != nil {
			return fmt.Errorf("status_id %q: %w", attrs["status_id"], err)
		}
		err = testutils.EventuallyGone(func() error {
			_, err := clients.GitReposClient.GetPullRequestStatus(context.Background(), git.GetPullRequestStatusArgs{
				Project:       converter.String(attrs["project_id"]),
				RepositoryId:  converter.String(attrs["repository_id"]),
				PullRequestId: converter.Int(pullRequestID),
				StatusId:      converter.Int(statusID),
			})
			if err == nil {
				return fmt.Errorf("status %s should not exist", res.Primary.ID)
			}
			if utils.ResponseWasNotFound(err) {
				return nil
			}
			return fmt.Errorf("looking up status %s: %w", res.Primary.ID, err)
		})
		if err != nil {
			return err
		}
	}
	return checkGitRepoDestroyed(s)
}
