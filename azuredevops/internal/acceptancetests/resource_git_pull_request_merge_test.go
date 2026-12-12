//go:build (all || resource_git_pull_request) && !exclude_resource_git_pull_request

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccGitPullRequest_mergeOptionsAndProperties sets the merge options and the properties of a
// pull request to non-default values, changes both, and reads back the merge fields the service computes.
func TestAccGitPullRequest_mergeOptionsAndProperties(t *testing.T) {
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitPullRequestAbandoned,
		Steps: []resource.TestStep{
			{
				Config: hclGitPullRequest(repoName, `
  title = "Merge options"
  merge_options = {
    conflict_authorship_commits   = true
    detect_rename_false_positives = true
    disable_renames               = true
  }
  properties = {
    "betterado.alpha" = "one"
    "betterado.beta"  = "two"
  }
`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPullRequestNode, "merge_options.conflict_authorship_commits", "true"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "merge_options.detect_rename_false_positives", "true"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "merge_options.disable_renames", "true"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "properties.%", "2"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "properties.betterado.alpha", "one"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "properties.betterado.beta", "two"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "merge_status", "succeeded"),
					resource.TestCheckResourceAttrSet(gitPullRequestNode, "last_merge_source_commit_id"),
					resource.TestCheckResourceAttrSet(gitPullRequestNode, "last_merge_target_commit_id"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "supports_iterations", "true"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "reviewers.#", "0"),
					resource.TestCheckNoResourceAttr(gitPullRequestNode, "merge_failure_message"),
					checkGitPullRequestLive(func(pr *git.GitPullRequest) error {
						o := pr.MergeOptions
						if o == nil || o.ConflictAuthorshipCommits == nil || !*o.ConflictAuthorshipCommits ||
							o.DetectRenameFalsePositives == nil || !*o.DetectRenameFalsePositives || o.DisableRenames == nil || !*o.DisableRenames {
							return fmt.Errorf("live merge options: %+v", o)
						}
						return nil
					}),
					checkGitPullRequestLiveProperties(map[string]string{"betterado.alpha": "one", "betterado.beta": "two"}),
				),
			},
			{
				Config: hclGitPullRequest(repoName, `
  title = "Merge options"
  merge_options = {
    conflict_authorship_commits   = true
    detect_rename_false_positives = true
    disable_renames               = true
  }
  properties = {
    "betterado.alpha" = "one"
    "betterado.beta"  = "two"
  }
`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclGitPullRequest(repoName, `
  title = "Merge options"
  merge_options = {
    conflict_authorship_commits   = false
    detect_rename_false_positives = false
    disable_renames               = false
  }
  properties = {
    "betterado.beta"  = "changed"
    "betterado.gamma" = "three"
  }
`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPullRequestNode, "merge_options.conflict_authorship_commits", "false"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "merge_options.disable_renames", "false"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "properties.%", "2"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "properties.betterado.beta", "changed"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "properties.betterado.gamma", "three"),
					checkGitPullRequestLiveProperties(map[string]string{"betterado.beta": "changed", "betterado.gamma": "three"}),
					checkGitPullRequestLive(func(pr *git.GitPullRequest) error {
						o := pr.MergeOptions
						if o != nil && ((o.DisableRenames != nil && *o.DisableRenames) || (o.ConflictAuthorshipCommits != nil && *o.ConflictAuthorshipCommits)) {
							return fmt.Errorf("live merge options after update: %+v", o)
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

// checkGitPullRequestLiveProperties asserts the live properties of the pull request are exactly these.
func checkGitPullRequestLiveProperties(want map[string]string) resource.TestCheckFunc {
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
		raw, err := clients.GitReposClient.GetPullRequestProperties(context.Background(), git.GetPullRequestPropertiesArgs{
			Project:       converter.String(res.Primary.Attributes["project_id"]),
			RepositoryId:  converter.String(res.Primary.Attributes["repository_id"]),
			PullRequestId: converter.Int(id),
		})
		if err != nil {
			return fmt.Errorf("reading the live properties: %w", err)
		}
		body, _ := raw.(map[string]interface{})
		values, _ := body["value"].(map[string]interface{})
		got := map[string]string{}
		for key, entry := range values {
			if strings.HasPrefix(key, "Microsoft.") {
				continue // the service's own properties
			}
			typed, _ := entry.(map[string]interface{})
			got[key] = fmt.Sprint(typed["$value"])
		}
		if len(got) != len(want) {
			return fmt.Errorf("live properties %v, want %v", got, want)
		}
		for key, value := range want {
			if got[key] != value {
				return fmt.Errorf("live properties %v, want %v", got, want)
			}
		}
		return nil
	}
}

// TestAccGitPullRequest_reviewers reads the reviewers a branch policy adds to a new pull request.
func TestAccGitPullRequest_reviewers(t *testing.T) {
	repoName, groupName := testutils.GenerateResourceName(), testutils.GenerateResourceName()
	const groupNode = "betterado_group.reviewers"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitPullRequestAbandoned,
		Steps: []resource.TestStep{
			{
				Config: hclGitPullRequestReviewers(repoName, groupName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPullRequestNode, "reviewers.#", "1"),
					resource.TestCheckResourceAttrPair(gitPullRequestNode, "reviewers.0.id", groupNode, "origin_id"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "reviewers.0.is_required", "true"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "reviewers.0.vote", "0"),
					resource.TestCheckResourceAttr(gitPullRequestNode, "reviewers.0.has_declined", "false"),
					resource.TestCheckResourceAttrSet(gitPullRequestNode, "reviewers.0.display_name"),
					checkGitPullRequestLive(func(pr *git.GitPullRequest) error {
						if pr.Reviewers == nil || len(*pr.Reviewers) != 1 {
							return fmt.Errorf("live reviewers: %+v", pr.Reviewers)
						}
						return nil
					}),
				),
			},
			{
				Config:             hclGitPullRequestReviewers(repoName, groupName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      gitPullRequestNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// hclGitPullRequestReviewers is a pull request into master, which a blocking policy gives one required
// reviewer: a group created for the test.
func hclGitPullRequestReviewers(repoName, groupName string) string {
	return hclGitPullRequestBase(repoName) + fmt.Sprintf(`
resource "betterado_group" "reviewers" {
  scope        = data.betterado_project.test.id
  display_name = %q
}

resource "betterado_branch_policy_auto_reviewers" "test" {
  project_id = data.betterado_project.test.id
  enabled    = true
  blocking   = true
  settings {
    auto_reviewer_ids  = [betterado_group.reviewers.origin_id]
    submitter_can_vote = true
    message            = "reviewers"
    scope {
      repository_id  = betterado_git_repository.test.id
      repository_ref = "refs/heads/master"
      match_type     = "Exact"
    }
  }
}
`, groupName) + hclGitPullRequestResource(
		// the reference makes the pull request wait for the policy: the policy adds reviewers when the pull request is opened
		"  title = \"Reviewers ${betterado_branch_policy_auto_reviewers.test.id}\"\n",
	)
}
