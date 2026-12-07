//go:build (all || resource_git_pull_request_iteration_status) && !exclude_resource_git_pull_request_iteration_status

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	gitPullRequestIterationStatusNode = "betterado_git_pull_request_iteration_status.test"
	gitPullRequestIterationStatusPR   = "betterado_git_pull_request.test"
)

// TestAccGitPullRequestIterationStatus_basic reports a pending status on iteration 1 of a pull request,
// moves it to succeeded with another description and URL, imports it and deletes it.
func TestAccGitPullRequestIterationStatus_basic(t *testing.T) {
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitPullRequestIterationStatusGone,
		Steps: []resource.TestStep{
			{
				Config: hclGitPullRequestIterationStatus(repoName, "pending", "waiting for the build", "https://example.test/builds/1"),
				Check: resource.ComposeTestCheckFunc(
					captureGitPullRequestIterationStatusEvidence(),
					resource.TestCheckResourceAttrPair(gitPullRequestIterationStatusNode, "pull_request_id", gitPullRequestIterationStatusPR, "pull_request_id"),
					resource.TestCheckResourceAttr(gitPullRequestIterationStatusNode, "iteration_id", "1"),
					resource.TestCheckResourceAttr(gitPullRequestIterationStatusNode, "context_name", "ci-build"),
					resource.TestCheckResourceAttr(gitPullRequestIterationStatusNode, "context_genre", "continuous-integration"),
					resource.TestCheckResourceAttr(gitPullRequestIterationStatusNode, "state", "pending"),
					resource.TestCheckResourceAttr(gitPullRequestIterationStatusNode, "description", "waiting for the build"),
					resource.TestCheckResourceAttr(gitPullRequestIterationStatusNode, "target_url", "https://example.test/builds/1"),
					resource.TestCheckResourceAttrSet(gitPullRequestIterationStatusNode, "status_id"),
					resource.TestCheckResourceAttrPair(gitPullRequestIterationStatusNode, "created_by.id", gitPullRequestIterationStatusPR, "created_by.id"),
					resource.TestCheckResourceAttrSet(gitPullRequestIterationStatusNode, "creation_date"),
					resource.TestCheckResourceAttrSet(gitPullRequestIterationStatusNode, "updated_date"),
					checkGitPullRequestIterationStatusLive(func(st *git.GitPullRequestStatus) error {
						if st.State == nil || *st.State != git.GitStatusStateValues.Pending ||
							st.Description == nil || *st.Description != "waiting for the build" ||
							st.TargetUrl == nil || *st.TargetUrl != "https://example.test/builds/1" ||
							st.Context == nil || st.Context.Name == nil || *st.Context.Name != "ci-build" ||
							st.Context.Genre == nil || *st.Context.Genre != "continuous-integration" {
							return fmt.Errorf("live status: %+v", st)
						}
						return nil
					}),
				),
			},
			{
				Config:             hclGitPullRequestIterationStatus(repoName, "pending", "waiting for the build", "https://example.test/builds/1"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclGitPullRequestIterationStatus(repoName, "succeeded", "the build passed", "https://example.test/builds/2"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPullRequestIterationStatusNode, "state", "succeeded"),
					resource.TestCheckResourceAttr(gitPullRequestIterationStatusNode, "description", "the build passed"),
					resource.TestCheckResourceAttr(gitPullRequestIterationStatusNode, "target_url", "https://example.test/builds/2"),
					checkGitPullRequestIterationStatusLive(func(st *git.GitPullRequestStatus) error {
						if st.State == nil || *st.State != git.GitStatusStateValues.Succeeded ||
							st.Description == nil || *st.Description != "the build passed" ||
							st.TargetUrl == nil || *st.TargetUrl != "https://example.test/builds/2" {
							return fmt.Errorf("live status after the update: %+v", st)
						}
						return nil
					}),
					checkGitPullRequestIterationStatusIsTheOnlyOne(),
				),
			},
			{
				Config:             hclGitPullRequestIterationStatus(repoName, "succeeded", "the build passed", "https://example.test/builds/2"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      gitPullRequestIterationStatusNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccGitPullRequestIterationStatus_rejectsAnUnknownState(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
resource "betterado_git_pull_request_iteration_status" "bad" {
  project_id      = "p"
  repository_id   = "r"
  pull_request_id = 1
  iteration_id    = 1
  context_name    = "ci"
  state           = "green"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`state value must be one of`),
			},
		},
	})
}

func TestAccGitPullRequestIterationStatus_importRejectsMalformedID(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitPullRequestIterationStatusGone,
		Steps: []resource.TestStep{
			{Config: hclGitPullRequestIterationStatus(repoName, "pending", "d", "https://example.test/b")},
			{
				ResourceName:  gitPullRequestIterationStatusNode,
				ImportState:   true,
				ImportStateId: "not-an-id",
				ExpectError:   regexp.MustCompile(`Invalid import ID`),
			},
		},
	})
}

func hclGitPullRequestIterationStatus(repoName, state, description, targetURL string) string {
	return gitPullRequestIterationsBaseHCL(repoName) + fmt.Sprintf(`
resource "betterado_git_pull_request_iteration_status" "test" {
  project_id      = data.betterado_project.test.id
  repository_id   = betterado_git_repository.test.id
  pull_request_id = betterado_git_pull_request.test.pull_request_id
  iteration_id    = 1
  context_name    = "ci-build"
  context_genre   = "continuous-integration"
  state           = %q
  description     = %q
  target_url      = %q
}
`, state, description, targetURL)
}

// gitPullRequestIterationStatusFetch reads the status straight from the API.
func gitPullRequestIterationStatusFetch(attrs map[string]string) (*git.GitPullRequestStatus, error) {
	numbers := make(map[string]int, 3)
	for _, key := range []string{"pull_request_id", "iteration_id", "status_id"} {
		n, err := strconv.Atoi(attrs[key])
		if err != nil {
			return nil, fmt.Errorf("%s %q: %w", key, attrs[key], err)
		}
		numbers[key] = n
	}
	clients, err := getDirectClient()
	if err != nil {
		return nil, fmt.Errorf("building direct client: %w", err)
	}
	return clients.GitReposClient.GetPullRequestIterationStatus(clients.Ctx, git.GetPullRequestIterationStatusArgs{
		Project:       converter.String(attrs["project_id"]),
		RepositoryId:  converter.String(attrs["repository_id"]),
		PullRequestId: converter.Int(numbers["pull_request_id"]),
		IterationId:   converter.Int(numbers["iteration_id"]),
		StatusId:      converter.Int(numbers["status_id"]),
	})
}

func checkGitPullRequestIterationStatusLive(check func(st *git.GitPullRequestStatus) error) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[gitPullRequestIterationStatusNode]
		if !ok {
			return fmt.Errorf("%s not found in the state", gitPullRequestIterationStatusNode)
		}
		st, err := gitPullRequestIterationStatusFetch(res.Primary.Attributes)
		if err != nil {
			return err
		}
		return check(st)
	}
}

func captureGitPullRequestIterationStatusEvidence() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[gitPullRequestIterationStatusNode]
		if !ok {
			return fmt.Errorf("%s not found in the state", gitPullRequestIterationStatusNode)
		}
		attrs := res.Primary.Attributes
		st, err := gitPullRequestIterationStatusFetch(attrs)
		if err != nil {
			return err
		}
		url := fmt.Sprintf("%s/%s/_apis/git/repositories/%s/pullRequests/%s/iterations/%s/statuses/%s?api-version=7.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"),
			attrs["project_id"], attrs["repository_id"], attrs["pull_request_id"], attrs["iteration_id"], attrs["status_id"])
		_ = testutils.CaptureLiveEvidence("acceptance-resource-git_pull_request_iteration_status", url, st)
		return nil
	}
}

// checkGitPullRequestIterationStatusGone asserts that no status of the test is left on its pull request:
// destroying the resource deletes it (and the repository went with it).
func checkGitPullRequestIterationStatusGone(s *terraform.State) error {
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_git_pull_request_iteration_status" {
			continue
		}
		err := testutils.EventuallyGone(func() error {
			st, err := gitPullRequestIterationStatusFetch(res.Primary.Attributes)
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return err
			}
			if st == nil || st.Id == nil {
				return nil
			}
			return fmt.Errorf("status %s is still on the pull request after destroy", res.Primary.ID)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// checkGitPullRequestIterationStatusIsTheOnlyOne asserts that the iteration holds one status, the one of the
// resource: an update leaves no replaced status behind.
func checkGitPullRequestIterationStatusIsTheOnlyOne() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[gitPullRequestIterationStatusNode]
		if !ok {
			return fmt.Errorf("%s not found in the state", gitPullRequestIterationStatusNode)
		}
		attrs := res.Primary.Attributes
		prID, err := strconv.Atoi(attrs["pull_request_id"])
		if err != nil {
			return fmt.Errorf("pull_request_id %q: %w", attrs["pull_request_id"], err)
		}
		iterationID, err := strconv.Atoi(attrs["iteration_id"])
		if err != nil {
			return fmt.Errorf("iteration_id %q: %w", attrs["iteration_id"], err)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %w", err)
		}
		statuses, err := clients.GitReposClient.GetPullRequestIterationStatuses(clients.Ctx, git.GetPullRequestIterationStatusesArgs{
			Project:       converter.String(attrs["project_id"]),
			RepositoryId:  converter.String(attrs["repository_id"]),
			PullRequestId: converter.Int(prID),
			IterationId:   converter.Int(iterationID),
		})
		if err != nil {
			return fmt.Errorf("listing the statuses of the iteration: %w", err)
		}
		if statuses == nil || len(*statuses) != 1 || (*statuses)[0].Id == nil || strconv.Itoa(*(*statuses)[0].Id) != attrs["status_id"] {
			return fmt.Errorf("the iteration holds %+v, want only status %s", statuses, attrs["status_id"])
		}
		return nil
	}
}
