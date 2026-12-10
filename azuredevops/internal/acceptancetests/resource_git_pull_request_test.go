//go:build (all || resource_git_pull_request) && !exclude_resource_git_pull_request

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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const gitPullRequestNode = "betterado_git_pull_request.test"

// TestAccGitPullRequest_basic creates a draft pull request with labels, updates it, imports it and
// abandons it through the status attribute.
func TestAccGitPullRequest_basic(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	labelA, labelB, labelC := testutils.GenerateResourceName(), testutils.GenerateResourceName(), testutils.GenerateResourceName()
	// A pull request label is a tag definition of the project and outlives the pull request.
	gitPullRequestRemoveLabelDefinitionsAfter(t, labelA, labelB, labelC)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitPullRequestAbandoned,
		Steps: []resource.TestStep{
			{
				Config: hclGitPullRequest(repoName, `
  title       = "First title"
  description = "First description"
  is_draft    = true
  labels      = [`+strconv.Quote(labelA)+`, `+strconv.Quote(labelB)+`]
`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPullRequestNode, "title", "First title"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "description", "First description"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "is_draft", "true"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "status", "active"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "source_branch", "refs/heads/feature"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "target_branch", "refs/heads/master"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "labels.#", "2"),
					resource.TestCheckTypeSetElemAttr(gitPullRequestNode, "labels.*", labelA),
					resource.TestCheckTypeSetElemAttr(gitPullRequestNode, "labels.*", labelB),
					resource.TestCheckResourceAttrSet(gitPullRequestNode, "pull_request_id"),
					resource.TestCheckResourceAttrSet(gitPullRequestNode, "artifact_id"),
					resource.TestCheckResourceAttrSet(gitPullRequestNode, "created_by.id"),
					resource.TestCheckResourceAttrSet(gitPullRequestNode, "created_by.display_name"),
					resource.TestCheckResourceAttrSet(gitPullRequestNode, "creation_date"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "commit_ids.#", "1"),
					resource.TestCheckResourceAttrSet(gitPullRequestNode, "last_merge_commit_id"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "has_multiple_merge_bases", "false"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "auto_complete", "false"),
					resource.TestCheckNoResourceAttr(gitPullRequestNode, "closed_date"),
					captureGitPullRequestEvidence(),
					checkGitPullRequestLive(func(pr *git.GitPullRequest) error {
						if *pr.Title != "First title" || !*pr.IsDraft || *pr.Description != "First description" {
							return fmt.Errorf("live pull request: title=%q draft=%v description=%q", *pr.Title, *pr.IsDraft, *pr.Description)
						}
						return nil
					}),
					checkGitPullRequestLiveLabels(labelA, labelB),
				),
			},
			{
				Config: hclGitPullRequest(repoName, `
  title       = "First title"
  description = "First description"
  is_draft    = true
  labels      = [`+strconv.Quote(labelA)+`, `+strconv.Quote(labelB)+`]
`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclGitPullRequest(repoName, `
  title       = "Second title"
  description = "Second description"
  is_draft    = false
  labels      = [`+strconv.Quote(labelB)+`, `+strconv.Quote(labelC)+`]
`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPullRequestNode, "title", "Second title"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "description", "Second description"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "is_draft", "false"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "labels.#", "2"),
					resource.TestCheckTypeSetElemAttr(gitPullRequestNode, "labels.*", labelB),
					resource.TestCheckTypeSetElemAttr(gitPullRequestNode, "labels.*", labelC),
					checkGitPullRequestLive(func(pr *git.GitPullRequest) error {
						if *pr.Title != "Second title" || *pr.IsDraft || *pr.Description != "Second description" {
							return fmt.Errorf("live pull request: title=%q draft=%v description=%q", *pr.Title, *pr.IsDraft, *pr.Description)
						}
						return nil
					}),
					checkGitPullRequestLiveLabels(labelB, labelC),
				),
			},
			{
				ResourceName:      gitPullRequestNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: hclGitPullRequest(repoName, `
  title  = "Second title"
  status = "abandoned"
`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPullRequestNode, "status", "abandoned"),
					resource.TestCheckResourceAttrSet(gitPullRequestNode, "closed_date"),
					checkGitPullRequestLive(func(pr *git.GitPullRequest) error {
						if *pr.Status != git.PullRequestStatusValues.Abandoned || pr.ClosedDate == nil {
							return fmt.Errorf("live pull request is not abandoned: status=%v closedDate=%v", *pr.Status, pr.ClosedDate)
						}
						return nil
					}),
				),
			},
			{
				Config: hclGitPullRequest(repoName, `
  title  = "Second title"
  status = "abandoned"
`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccGitPullRequest_completionOptions sets every completion option, changes them, and ignores an
// optional policy in auto-complete.
func TestAccGitPullRequest_completionOptions(t *testing.T) {
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitPullRequestAbandoned,
		Steps: []resource.TestStep{
			{
				Config: hclGitPullRequestWithPolicy(repoName, false, `
  title = "Options"
  completion_options = {
    delete_source_branch            = true
    merge_commit_message            = "merged by terraform"
    merge_strategy                  = "squash"
    transition_work_items           = true
    bypass_policy                   = true
    bypass_reason                   = "tested bypass"
    auto_complete_ignore_config_ids = [tonumber(betterado_branch_policy_min_reviewers.test.id)]
  }
`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPullRequestNode, "completion_options.delete_source_branch", "true"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "completion_options.merge_commit_message", "merged by terraform"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "completion_options.merge_strategy", "squash"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "completion_options.transition_work_items", "true"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "completion_options.bypass_policy", "true"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "completion_options.bypass_reason", "tested bypass"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "completion_options.auto_complete_ignore_config_ids.#", "1"),
					checkGitPullRequestLive(func(pr *git.GitPullRequest) error {
						o := pr.CompletionOptions
						if o == nil || o.DeleteSourceBranch == nil || !*o.DeleteSourceBranch || o.MergeStrategy == nil ||
							*o.MergeStrategy != git.GitPullRequestMergeStrategyValues.Squash || o.BypassPolicy == nil || !*o.BypassPolicy ||
							o.BypassReason == nil || *o.BypassReason != "tested bypass" || o.AutoCompleteIgnoreConfigIds == nil ||
							len(*o.AutoCompleteIgnoreConfigIds) != 1 || o.TransitionWorkItems == nil || !*o.TransitionWorkItems {
							return fmt.Errorf("live completion options: %+v", o)
						}
						return nil
					}),
				),
			},
			{
				Config: hclGitPullRequestWithPolicy(repoName, false, `
  title = "Options"
  completion_options = {
    delete_source_branch            = true
    merge_commit_message            = "merged by terraform"
    merge_strategy                  = "squash"
    transition_work_items           = true
    bypass_policy                   = true
    bypass_reason                   = "tested bypass"
    auto_complete_ignore_config_ids = [tonumber(betterado_branch_policy_min_reviewers.test.id)]
  }
`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclGitPullRequestWithPolicy(repoName, false, `
  title = "Options"
  completion_options = {
    delete_source_branch  = false
    merge_commit_message  = "changed message"
    merge_strategy        = "rebase"
    transition_work_items = false
    bypass_policy         = false
  }
`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPullRequestNode, "completion_options.delete_source_branch", "false"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "completion_options.merge_commit_message", "changed message"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "completion_options.merge_strategy", "rebase"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "completion_options.transition_work_items", "false"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "completion_options.bypass_policy", "false"),
					checkGitPullRequestLive(func(pr *git.GitPullRequest) error {
						o := pr.CompletionOptions
						if o == nil || o.MergeStrategy == nil || *o.MergeStrategy != git.GitPullRequestMergeStrategyValues.Rebase ||
							(o.DeleteSourceBranch != nil && *o.DeleteSourceBranch) || o.MergeCommitMessage == nil || *o.MergeCommitMessage != "changed message" {
							return fmt.Errorf("live completion options after update: %+v", o)
						}
						return nil
					}),
				),
			},
			{
				ResourceName:      gitPullRequestNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccGitPullRequest_autoComplete turns auto-complete on, behind a blocking policy that keeps the
// pull request open, and off again.
func TestAccGitPullRequest_autoComplete(t *testing.T) {
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitPullRequestAbandoned,
		Steps: []resource.TestStep{
			{
				Config: hclGitPullRequestWithPolicy(repoName, true, `
  title         = "Auto"
  auto_complete = true
`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPullRequestNode, "status", "active"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "auto_complete", "true"),
					resource.TestCheckResourceAttrPair(gitPullRequestNode, "auto_complete_set_by.id", gitPullRequestNode, "created_by.id"),
					resource.TestCheckResourceAttrSet(gitPullRequestNode, "auto_complete_set_by.display_name"),
					checkGitPullRequestLive(func(pr *git.GitPullRequest) error {
						if pr.AutoCompleteSetBy == nil || pr.AutoCompleteSetBy.Id == nil {
							return fmt.Errorf("auto-complete is not set on the live pull request")
						}
						return nil
					}),
				),
			},
			{
				Config: hclGitPullRequestWithPolicy(repoName, true, `
  title         = "Auto"
  auto_complete = true
`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclGitPullRequestWithPolicy(repoName, true, `
  title         = "Auto"
  auto_complete = false
`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPullRequestNode, "auto_complete", "false"),
					resource.TestCheckNoResourceAttr(gitPullRequestNode, "auto_complete_set_by.id"),
					checkGitPullRequestLive(func(pr *git.GitPullRequest) error {
						if pr.AutoCompleteSetBy != nil && pr.AutoCompleteSetBy.Id != nil && *pr.AutoCompleteSetBy.Id != "00000000-0000-0000-0000-000000000000" {
							return fmt.Errorf("auto-complete is still set on the live pull request: %v", *pr.AutoCompleteSetBy.Id)
						}
						return nil
					}),
				),
			},
		},
	})
}

// TestAccGitPullRequest_complete completes a pull request through the status attribute.
func TestAccGitPullRequest_complete(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	config := hclGitPullRequest(repoName, `
  title  = "Complete me"
  status = "completed"
  completion_options = {
    merge_strategy       = "squash"
    merge_commit_message = "completed by terraform"
  }
`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitPullRequestAbandoned,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPullRequestNode, "status", "completed"),
					resource.TestCheckResourceAttrSet(gitPullRequestNode, "closed_by.id"),
					resource.TestCheckResourceAttrSet(gitPullRequestNode, "closed_date"),
					resource.TestCheckResourceAttrSet(gitPullRequestNode, "last_merge_commit_id"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "completion_options.merge_strategy", "squash"),
					checkGitPullRequestLive(func(pr *git.GitPullRequest) error {
						if *pr.Status != git.PullRequestStatusValues.Completed {
							return fmt.Errorf("live pull request status is %v", *pr.Status)
						}
						return nil
					}),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccGitPullRequest_importRejectsMalformedID checks that a malformed import ID is refused.
func TestAccGitPullRequest_importRejectsMalformedID(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitPullRequestAbandoned,
		Steps: []resource.TestStep{
			{Config: hclGitPullRequest(repoName, `title = "Import"`)},
			{
				ResourceName:  gitPullRequestNode,
				ImportState:   true,
				ImportStateId: "not-an-id",
				ExpectError:   regexp.MustCompile(`Invalid import ID`),
			},
		},
	})
}

// hclGitPullRequestBase is a repository in the shared fixture project with a branch that holds one
// commit more than master.
func hclGitPullRequestBase(repoName string) string {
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
`, SharedFixtureProjectName, repoName)
}

// hclGitPullRequest is the pull request from feature to master with the given attributes.
func hclGitPullRequest(repoName, attributes string) string {
	return hclGitPullRequestBase(repoName) + hclGitPullRequestResource(attributes)
}

// hclGitPullRequestWithPolicy adds a minimum-reviewers policy on master, blocking or not.
func hclGitPullRequestWithPolicy(repoName string, blocking bool, attributes string) string {
	return hclGitPullRequestBase(repoName) + fmt.Sprintf(`
resource "betterado_branch_policy_min_reviewers" "test" {
  project_id = data.betterado_project.test.id
  enabled    = true
  blocking   = %t
  settings {
    reviewer_count                         = 1
    submitter_can_vote                     = false
    allow_completion_with_rejects_or_waits = false
    on_push_reset_approved_votes           = false
    on_each_iteration_require_vote         = false
    scope {
      repository_id  = betterado_git_repository.test.id
      repository_ref = "refs/heads/master"
      match_type     = "Exact"
    }
  }
}
`, blocking) + hclGitPullRequestResource(attributes)
}

func hclGitPullRequestResource(attributes string) string {
	return fmt.Sprintf(`
resource "betterado_git_pull_request" "test" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
  source_branch = "refs/heads/${betterado_git_repository_branch.feature.name}"
  target_branch = "refs/heads/master"
  depends_on    = [betterado_git_repository_file.change]
%s
}
`, attributes)
}

// gitPullRequestLive reads the pull request behind the resource straight from the API.
func gitPullRequestLive(s *terraform.State) (*git.GitPullRequest, error) {
	res, ok := s.RootModule().Resources[gitPullRequestNode]
	if !ok {
		return nil, fmt.Errorf("%s not found in the state", gitPullRequestNode)
	}
	return gitPullRequestFetch(res.Primary.Attributes["project_id"], res.Primary.Attributes["repository_id"], res.Primary.Attributes["pull_request_id"])
}

func gitPullRequestFetch(projectID, repositoryID, pullRequestID string) (*git.GitPullRequest, error) {
	id, err := strconv.Atoi(pullRequestID)
	if err != nil {
		return nil, fmt.Errorf("pull_request_id %q: %w", pullRequestID, err)
	}
	clients, err := getDirectClient()
	if err != nil {
		return nil, fmt.Errorf("building direct client: %w", err)
	}
	return clients.GitReposClient.GetPullRequest(context.Background(), git.GetPullRequestArgs{
		Project:       converter.String(projectID),
		RepositoryId:  converter.String(repositoryID),
		PullRequestId: converter.Int(id),
	})
}

func checkGitPullRequestLive(check func(pr *git.GitPullRequest) error) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		pr, err := gitPullRequestLive(s)
		if err != nil {
			return err
		}
		return check(pr)
	}
}

// gitPullRequestRemoveLabelDefinitionsAfter deletes, once the test and its destroy are done, the tag
// definitions the test's labels created in the shared fixture project. A definition that was never
// created (the run failed before it was used) is already gone; any other error fails the test, and so does
// a definition that a read still finds.
func gitPullRequestRemoveLabelDefinitionsAfter(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		clients, err := getDirectClient()
		if err != nil {
			t.Errorf("removing the label definitions %v: %v", names, err)
			return
		}
		for _, name := range names {
			err := clients.WorkItemTrackingClient.DeleteTag(context.Background(), workitemtracking.DeleteTagArgs{
				Project:     converter.String(SharedFixtureProjectName),
				TagIdOrName: converter.String(name),
			})
			if err != nil && !utils.ResponseWasNotFound(err) {
				t.Errorf("removing the label definition %q from %s: %v", name, SharedFixtureProjectName, err)
				continue
			}
			goneErr := testutils.EventuallyGone(func() error {
				_, getErr := clients.WorkItemTrackingClient.GetTag(context.Background(), workitemtracking.GetTagArgs{
					Project:     converter.String(SharedFixtureProjectName),
					TagIdOrName: converter.String(name),
				})
				if getErr == nil {
					return fmt.Errorf("the label definition %q is still in %s", name, SharedFixtureProjectName)
				}
				if !utils.ResponseWasNotFound(getErr) {
					return getErr
				}
				return nil
			})
			if goneErr != nil {
				t.Errorf("checking the label definition %q is removed: %v", name, goneErr)
			}
		}
	})
}

// checkGitPullRequestLiveLabels asserts the live labels of the pull request are exactly these.
func checkGitPullRequestLiveLabels(want ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[gitPullRequestNode]
		if !ok {
			return fmt.Errorf("%s not found in the state", gitPullRequestNode)
		}
		id, err := strconv.Atoi(res.Primary.Attributes["pull_request_id"])
		if err != nil {
			return err
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		labels, err := clients.GitReposClient.GetPullRequestLabels(context.Background(), git.GetPullRequestLabelsArgs{
			Project:       converter.String(res.Primary.Attributes["project_id"]),
			RepositoryId:  converter.String(res.Primary.Attributes["repository_id"]),
			PullRequestId: converter.Int(id),
		})
		if err != nil {
			return fmt.Errorf("reading the live labels: %w", err)
		}
		got := map[string]bool{}
		for _, l := range *labels {
			got[*l.Name] = true
		}
		if len(got) != len(want) {
			return fmt.Errorf("live labels %v, want %v", got, want)
		}
		for _, name := range want {
			if !got[name] {
				return fmt.Errorf("live labels %v, want %v", got, want)
			}
		}
		return nil
	}
}

func captureGitPullRequestEvidence() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		pr, err := gitPullRequestLive(s)
		if err != nil {
			return err
		}
		res := s.RootModule().Resources[gitPullRequestNode]
		url := fmt.Sprintf("%s/%s/_apis/git/repositories/%s/pullRequests/%s?api-version=7.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"),
			res.Primary.Attributes["project_id"], res.Primary.Attributes["repository_id"], res.Primary.Attributes["pull_request_id"])
		_ = testutils.CaptureLiveEvidence("acceptance-resource-git_pull_request", url, pr)
		return nil
	}
}

// checkGitPullRequestAbandoned asserts no pull request of the test is left open: a pull request cannot
// be deleted, so destroying one abandons it (or the repository went with it).
func checkGitPullRequestAbandoned(s *terraform.State) error {
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_git_pull_request" {
			continue
		}
		err := testutils.EventuallyGone(func() error {
			pr, err := gitPullRequestFetch(res.Primary.Attributes["project_id"], res.Primary.Attributes["repository_id"], res.Primary.Attributes["pull_request_id"])
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return err
			}
			if pr.Status != nil && *pr.Status == git.PullRequestStatusValues.Active {
				return fmt.Errorf("pull request %s is still active after destroy", res.Primary.ID)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}
