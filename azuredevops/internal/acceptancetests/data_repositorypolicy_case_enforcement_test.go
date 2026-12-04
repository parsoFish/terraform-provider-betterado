//go:build (all || data_repository_policy_case_enforcement) && !exclude_data_repository_policy_case_enforcement

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccRepositoryPolicyCaseEnforcementDataSource_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	repoName := testutils.GenerateResourceName()
	node := "data.betterado_repository_policy_case_enforcement.test"
	res := "betterado_repository_policy_case_enforcement.test"
	config := hclRepoPolicyCaseEnforcementAttrs(projectID, repoName, caseEnforcementAttrsFirst) + fmt.Sprintf(`
data "betterado_repository_policy_case_enforcement" "test" {
  project_id = %q
  id         = betterado_repository_policy_case_enforcement.test.id
}
`, projectID)

	pairs := []resource.TestCheckFunc{}
	for _, attr := range []string{
		"id", "revision", "created_by", "created_date", "enabled", "blocking", "enforce_consistent_case",
		"is_enterprise_managed", "reject_dot_git", "revert_enabled", "strict_vote_mode",
		"repo_pull_request_as_draft_by_default", "breadcrumb_days", "allowed_fork_targets",
		"copilot_review_effort_level", "gvfs_exempt_users.#", "gvfs_exempt_users.0",
		"gvfs_allowed_version_ranges.#", "gvfs_allowed_version_ranges.0.min", "gvfs_allowed_version_ranges.0.max",
	} {
		pairs = append(pairs, resource.TestCheckResourceAttrPair(node, attr, res, attr))
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkRepoPolicyCaseEnforcementDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					append(
						pairs,
						resource.TestCheckResourceAttrPair(node, "repository_ids.0", "betterado_git_repository.test", "id"),
						resource.TestCheckResourceAttr(node, "repository_ids.#", "1"),
						resource.TestCheckResourceAttr(node, "enforce_consistent_case", "true"),
						resource.TestCheckResourceAttr(node, "breadcrumb_days", "14"),
						resource.TestCheckResourceAttr(node, "gvfs_allowed_version_ranges.0.min", "1.2.3.4"),
						resource.TestCheckNoResourceAttr(node, "gvfs_only"),
					)...,
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccRepositoryPolicyCaseEnforcementDataSource_notFound(t *testing.T) {
	projectID := SharedFixtureProjectID(t)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_repository_policy_case_enforcement" "test" {
  project_id = %q
  id         = "2147483000"
}
`, projectID),
				ExpectError: regexp.MustCompile(`(?s)Policy configuration not found`),
			},
		},
	})
}
