//go:build (all || resource_git_pull_request_reviewer) && !exclude_resource_git_pull_request_reviewer

package acceptancetests

import (
	"context"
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

const gitPullRequestReviewerNode = "betterado_git_pull_request_reviewer.test"

// TestAccGitPullRequestReviewer_basic adds the identity running Terraform as a required, flagged
// reviewer of a pull request, then flips every flag, imports the reviewer and removes it.
func TestAccGitPullRequestReviewer_basic(t *testing.T) {
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitPullRequestReviewerGone,
		Steps: []resource.TestStep{
			{
				Config: hclGitPullRequestReviewer(repoName, `
  is_required = true
  is_flagged  = true
`),
				Check: resource.ComposeTestCheckFunc(
					captureGitPullRequestReviewerEvidence(),
					resource.TestCheckResourceAttrPair(gitPullRequestReviewerNode, "reviewer_id", "betterado_git_pull_request.test", "created_by.id"),
					resource.TestCheckResourceAttrPair(gitPullRequestReviewerNode, "pull_request_id", "betterado_git_pull_request.test", "pull_request_id"),
					resource.TestCheckResourceAttr(gitPullRequestReviewerNode, "is_required", "true"),
					resource.TestCheckResourceAttr(gitPullRequestReviewerNode, "is_flagged", "true"),
					resource.TestCheckResourceAttr(gitPullRequestReviewerNode, "has_declined", "false"),
					resource.TestCheckResourceAttr(gitPullRequestReviewerNode, "vote", "0"),
					resource.TestCheckResourceAttr(gitPullRequestReviewerNode, "voted_for.#", "0"),
					resource.TestCheckResourceAttrSet(gitPullRequestReviewerNode, "display_name"),
					resource.TestCheckResourceAttrSet(gitPullRequestReviewerNode, "descriptor"),
					resource.TestCheckResourceAttr(gitPullRequestReviewerNode, "is_deleted_in_origin", "false"),
					checkGitPullRequestReviewerLive(func(rv *git.IdentityRefWithVote) error {
						if !gitPullRequestReviewerFlag(rv.IsRequired) || !gitPullRequestReviewerFlag(rv.IsFlagged) || gitPullRequestReviewerFlag(rv.HasDeclined) || gitPullRequestReviewerVote(rv) != 0 {
							return fmt.Errorf("live reviewer: required=%v flagged=%v declined=%v vote=%v", gitPullRequestReviewerFlag(rv.IsRequired), gitPullRequestReviewerFlag(rv.IsFlagged), gitPullRequestReviewerFlag(rv.HasDeclined), gitPullRequestReviewerVote(rv))
						}
						return nil
					}),
				),
			},
			{
				Config: hclGitPullRequestReviewer(repoName, `
  is_required = true
  is_flagged  = true
`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclGitPullRequestReviewer(repoName, `
  is_required = false
  is_flagged  = false
`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPullRequestReviewerNode, "is_required", "false"),
					resource.TestCheckResourceAttr(gitPullRequestReviewerNode, "is_flagged", "false"),
					resource.TestCheckResourceAttr(gitPullRequestReviewerNode, "has_declined", "false"),
					checkGitPullRequestReviewerLive(func(rv *git.IdentityRefWithVote) error {
						if gitPullRequestReviewerFlag(rv.IsRequired) || gitPullRequestReviewerFlag(rv.IsFlagged) || gitPullRequestReviewerFlag(rv.HasDeclined) {
							return fmt.Errorf("live reviewer: required=%v flagged=%v declined=%v", gitPullRequestReviewerFlag(rv.IsRequired), gitPullRequestReviewerFlag(rv.IsFlagged), gitPullRequestReviewerFlag(rv.HasDeclined))
						}
						return nil
					}),
				),
			},
			{
				Config: hclGitPullRequestReviewer(repoName, `
  is_required = false
  is_flagged  = false
`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      gitPullRequestReviewerNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// gitPullRequestReviewerDeclineEnv names an open pull request that someone other than the identity
// running the test created: "<project_id>/<repository_id>/<pull_request_id>/<reviewer_id>", the
// reviewer being the identity running the test. The service lets only the reviewer decline, and
// refuses it to the creator of the pull request, so this cannot run on a pull request the test creates.
const gitPullRequestReviewerDeclineEnv = "AZDO_TEST_DECLINE_PULL_REQUEST"

// TestAccGitPullRequestReviewer_declined adds the identity running the test as a reviewer of a pull
// request somebody else created, declines it, undoes that and removes the reviewer again. The pull
// request must not have the identity as a reviewer already: destroying removes it.
func TestAccGitPullRequestReviewer_declined(t *testing.T) {
	target := os.Getenv(gitPullRequestReviewerDeclineEnv)
	if target == "" {
		t.Skip(gitPullRequestReviewerDeclineEnv + " not set")
	}
	parts := strings.Split(target, "/")
	if len(parts) != 4 {
		t.Fatalf("%s must be <project_id>/<repository_id>/<pull_request_id>/<reviewer_id>", gitPullRequestReviewerDeclineEnv)
	}
	config := func(declined bool) string {
		return fmt.Sprintf(`
resource "betterado_git_pull_request_reviewer" "test" {
  project_id      = %q
  repository_id   = %q
  pull_request_id = %s
  reviewer_id     = %q
  has_declined    = %t
}
`, parts[0], parts[1], parts[2], parts[3], declined)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitPullRequestReviewerGone,
		Steps: []resource.TestStep{
			{
				Config: config(true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPullRequestReviewerNode, "has_declined", "true"),
					checkGitPullRequestReviewerLive(func(rv *git.IdentityRefWithVote) error {
						if !gitPullRequestReviewerFlag(rv.HasDeclined) {
							return fmt.Errorf("live reviewer has not declined")
						}
						return nil
					}),
				),
			},
			{Config: config(true), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: config(false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPullRequestReviewerNode, "has_declined", "false"),
					checkGitPullRequestReviewerLive(func(rv *git.IdentityRefWithVote) error {
						if gitPullRequestReviewerFlag(rv.HasDeclined) {
							return fmt.Errorf("live reviewer still has declined")
						}
						return nil
					}),
				),
			},
		},
	})
}

// TestAccGitPullRequestReviewer_defaults adds a reviewer with no flag set: the service's defaults are
// read back and a later plan keeps them.
func TestAccGitPullRequestReviewer_defaults(t *testing.T) {
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitPullRequestReviewerGone,
		Steps: []resource.TestStep{
			{
				Config: hclGitPullRequestReviewer(repoName, ``),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPullRequestReviewerNode, "is_required", "false"),
					resource.TestCheckResourceAttr(gitPullRequestReviewerNode, "is_flagged", "false"),
					resource.TestCheckResourceAttr(gitPullRequestReviewerNode, "has_declined", "false"),
					resource.TestCheckResourceAttr(gitPullRequestReviewerNode, "vote", "0"),
				),
			},
			{
				Config:             hclGitPullRequestReviewer(repoName, ``),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccGitPullRequestReviewer_importRejectsMalformedID(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitPullRequestReviewerGone,
		Steps: []resource.TestStep{
			{Config: hclGitPullRequestReviewer(repoName, ``)},
			{
				ResourceName:  gitPullRequestReviewerNode,
				ImportState:   true,
				ImportStateId: "not-an-id",
				ExpectError:   regexp.MustCompile(`Invalid import ID`),
			},
		},
	})
}

func TestAccGitPullRequestReviewer_rejectsAMalformedReviewerID(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclGitPullRequestReviewerFor(repoName, strconv.Quote("someone@example.test"), ``),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)Invalid\s+UUID.*"someone@example\.test"\s+given\s+for\s+"reviewer_id"\s+is\s+not\s+a\s+UUID`),
			},
		},
	})
}

// hclGitPullRequestReviewerBase is a repository in the shared fixture project and an open pull request
// from a branch that holds one commit more than master.
func hclGitPullRequestReviewerBase(repoName string) string {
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

resource "betterado_git_repository_branch" "feature" {
  repository_id = betterado_git_repository.test.id
  name          = "feature"
  ref_branch    = "master"
}

resource "betterado_git_repository_file" "change" {
  repository_id = betterado_git_repository.test.id
  branch        = "refs/heads/${betterado_git_repository_branch.feature.name}"
  file          = "change.md"
  content       = "a change"
}

resource "betterado_git_pull_request" "test" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
  source_branch = "refs/heads/${betterado_git_repository_branch.feature.name}"
  target_branch = "refs/heads/master"
  title         = "Reviewer test"
  depends_on    = [betterado_git_repository_file.change]
}
`, SharedFixtureProjectName, repoName)
}

// hclGitPullRequestReviewer adds the creator of the pull request (the identity running Terraform) as
// its reviewer.
func hclGitPullRequestReviewer(repoName, attributes string) string {
	return hclGitPullRequestReviewerFor(repoName, "betterado_git_pull_request.test.created_by.id", attributes)
}

func hclGitPullRequestReviewerFor(repoName, reviewerExpr, attributes string) string {
	return hclGitPullRequestReviewerBase(repoName) + fmt.Sprintf(`
resource "betterado_git_pull_request_reviewer" "test" {
  project_id      = data.betterado_project.test.id
  repository_id   = betterado_git_repository.test.id
  pull_request_id = betterado_git_pull_request.test.pull_request_id
  reviewer_id     = %s
%s
}
`, reviewerExpr, attributes)
}

// gitPullRequestReviewerFlag reads a flag the service omits when it is false.
func gitPullRequestReviewerFlag(flag *bool) bool { return flag != nil && *flag }

func gitPullRequestReviewerVote(rv *git.IdentityRefWithVote) int {
	if rv.Vote == nil {
		return 0
	}
	return *rv.Vote
}

// gitPullRequestReviewerFetch reads the reviewer straight from the API.
func gitPullRequestReviewerFetch(attrs map[string]string) (*git.IdentityRefWithVote, error) {
	id, err := strconv.Atoi(attrs["pull_request_id"])
	if err != nil {
		return nil, fmt.Errorf("pull_request_id %q: %w", attrs["pull_request_id"], err)
	}
	clients, err := getDirectClient()
	if err != nil {
		return nil, fmt.Errorf("building direct client: %w", err)
	}
	return clients.GitReposClient.GetPullRequestReviewer(context.Background(), git.GetPullRequestReviewerArgs{
		Project:       converter.String(attrs["project_id"]),
		RepositoryId:  converter.String(attrs["repository_id"]),
		PullRequestId: converter.Int(id),
		ReviewerId:    converter.String(attrs["reviewer_id"]),
	})
}

func checkGitPullRequestReviewerLive(check func(rv *git.IdentityRefWithVote) error) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[gitPullRequestReviewerNode]
		if !ok {
			return fmt.Errorf("%s not found in the state", gitPullRequestReviewerNode)
		}
		rv, err := gitPullRequestReviewerFetch(res.Primary.Attributes)
		if err != nil {
			return err
		}
		return check(rv)
	}
}

func captureGitPullRequestReviewerEvidence() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[gitPullRequestReviewerNode]
		if !ok {
			return fmt.Errorf("%s not found in the state", gitPullRequestReviewerNode)
		}
		attrs := res.Primary.Attributes
		rv, err := gitPullRequestReviewerFetch(attrs)
		if err != nil {
			return err
		}
		url := fmt.Sprintf("%s/%s/_apis/git/repositories/%s/pullRequests/%s/reviewers/%s?api-version=7.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"),
			attrs["project_id"], attrs["repository_id"], attrs["pull_request_id"], attrs["reviewer_id"])
		_ = testutils.CaptureLiveEvidence("acceptance-resource-git_pull_request_reviewer", url, rv)
		return nil
	}
}

// checkGitPullRequestReviewerGone asserts that no reviewer of the test is left on its pull request:
// destroying the resource removes the reviewer (and the repository went with it).
func checkGitPullRequestReviewerGone(s *terraform.State) error {
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_git_pull_request_reviewer" {
			continue
		}
		err := testutils.EventuallyGone(func() error {
			rv, err := gitPullRequestReviewerFetch(res.Primary.Attributes)
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return err
			}
			if rv == nil || rv.Id == nil || *rv.Id == "" {
				return nil
			}
			return fmt.Errorf("reviewer %s is still on the pull request after destroy", res.Primary.ID)
		})
		if err != nil {
			return err
		}
	}
	return nil
}
