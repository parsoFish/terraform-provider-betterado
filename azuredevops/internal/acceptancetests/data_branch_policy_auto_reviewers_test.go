//go:build (all || data_branch_policy_auto_reviewers) && !exclude_data_branch_policy_auto_reviewers

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccBranchPolicyAutoReviewersDataSource_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	node := "data.betterado_branch_policy_auto_reviewers.test"
	res := "betterado_branch_policy_auto_reviewers.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAutoReviewersPolicyDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclAutoReviewersDataSource(projectID, name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(node, "id", res, "id"),
					resource.TestCheckResourceAttrPair(node, "revision", res, "revision"),
					resource.TestCheckResourceAttrPair(node, "created_by", res, "created_by"),
					resource.TestCheckResourceAttrPair(node, "created_date", res, "created_date"),
					resource.TestCheckResourceAttr(node, "enabled", "true"),
					resource.TestCheckResourceAttr(node, "blocking", "false"),
					resource.TestCheckResourceAttr(node, "is_enterprise_managed", "false"),
					resource.TestCheckResourceAttr(node, "settings.0.minimum_number_of_reviewers", "2"),
					resource.TestCheckResourceAttr(node, "settings.0.submitter_can_vote", "true"),
					resource.TestCheckResourceAttr(node, "settings.0.message", "data source check"),
					resource.TestCheckResourceAttr(node, "settings.0.path_filters.0", "/docs/*"),
					resource.TestCheckResourceAttrPair(node, "settings.0.auto_reviewer_ids.0", "betterado_group.test", "origin_id"),
					resource.TestCheckResourceAttr(node, "settings.0.scope.0.match_type", "Exact"),
					resource.TestCheckResourceAttrPair(node, "settings.0.scope.0.repository_id", "betterado_git_repository.test", "id"),
					resource.TestCheckResourceAttr(node, "settings.0.scope.0.repository_ref", "refs/heads/release"),
				),
			},
			{
				Config:             hclAutoReviewersDataSource(projectID, name),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccBranchPolicyAutoReviewersDataSource_notFound(t *testing.T) {
	projectID := SharedFixtureProjectID(t)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_branch_policy_auto_reviewers" "test" {
  project_id = %q
  id         = "2147483000"
}
`, projectID),
				ExpectError: regexp.MustCompile(`(?s)Policy configuration not found`),
			},
		},
	})
}

func hclAutoReviewersDataSource(projectID, name string) string {
	return fmt.Sprintf(`
%[3]s

resource "betterado_branch_policy_auto_reviewers" "test" {
  project_id = %[1]q
  enabled    = true
  blocking   = false
  settings {
    auto_reviewer_ids           = [betterado_group.test.origin_id]
    path_filters                = ["/docs/*"]
    message                     = "data source check"
    submitter_can_vote          = true
    minimum_number_of_reviewers = 2
    scope {
      repository_id  = betterado_git_repository.test.id
      repository_ref = "refs/heads/release"
      match_type     = "Exact"
    }
  }
}

data "betterado_branch_policy_auto_reviewers" "test" {
  project_id = %[1]q
  id         = betterado_branch_policy_auto_reviewers.test.id
}
`, projectID, name, hclAutoReviewersGroupTemplate(projectID, name))
}
