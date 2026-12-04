//go:build (all || data_branch_policy_min_reviewers) && !exclude_data_branch_policy_min_reviewers

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccBranchPolicyMinReviewersDataSource_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	node := "data.betterado_branch_policy_min_reviewers.test"
	res := "betterado_branch_policy_min_reviewers.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkMinReviewersPolicyDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclPolicyMinReviewersDataSource(projectID, name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(node, "id", res, "id"),
					resource.TestCheckResourceAttrPair(node, "revision", res, "revision"),
					resource.TestCheckResourceAttrPair(node, "created_by", res, "created_by"),
					resource.TestCheckResourceAttrPair(node, "created_date", res, "created_date"),
					resource.TestCheckResourceAttr(node, "enabled", "true"),
					resource.TestCheckResourceAttr(node, "blocking", "false"),
					resource.TestCheckResourceAttr(node, "is_enterprise_managed", "false"),
					resource.TestCheckResourceAttr(node, "settings.0.reviewer_count", "3"),
					resource.TestCheckResourceAttr(node, "settings.0.submitter_can_vote", "true"),
					resource.TestCheckResourceAttr(node, "settings.0.on_push_reset_all_votes", "true"),
					resource.TestCheckResourceAttr(node, "settings.0.on_push_reset_approved_votes", "false"),
					resource.TestCheckResourceAttr(node, "settings.0.scope.0.match_type", "Exact"),
					resource.TestCheckResourceAttrPair(node, "settings.0.scope.0.repository_id", "betterado_git_repository.test", "id"),
					resource.TestCheckResourceAttr(node, "settings.0.scope.0.repository_ref", "refs/heads/release"),
				),
			},
			{
				Config:             hclPolicyMinReviewersDataSource(projectID, name),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccBranchPolicyMinReviewersDataSource_notFound(t *testing.T) {
	projectID := SharedFixtureProjectID(t)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_branch_policy_min_reviewers" "test" {
  project_id = %q
  id         = "2147483000"
}
`, projectID),
				ExpectError: regexp.MustCompile(`(?s)Policy configuration not found`),
			},
		},
	})
}

func hclPolicyMinReviewersDataSource(projectID, name string) string {
	template := hclPolicyMinReviewersTemplate(projectID, name)
	return fmt.Sprintf(`
%s

resource "betterado_branch_policy_min_reviewers" "test" {
  project_id = %[2]q
  enabled    = true
  blocking   = false
  settings {
    reviewer_count          = 3
    submitter_can_vote      = true
    on_push_reset_all_votes = true
    scope {
      repository_id  = betterado_git_repository.test.id
      repository_ref = "refs/heads/release"
      match_type     = "Exact"
    }
  }
}

data "betterado_branch_policy_min_reviewers" "test" {
  project_id = %[2]q
  id         = betterado_branch_policy_min_reviewers.test.id
}
`, template, projectID)
}
