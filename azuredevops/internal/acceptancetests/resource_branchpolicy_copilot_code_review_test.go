//go:build (all || resource_branch_policy_copilot_code_review) && !exclude_resource_branch_policy_copilot_code_review

package acceptancetests

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccBranchPolicyCopilotCodeReview_attributes creates the policy with a
// non-blocking scope on a branch, changes every writable attribute, and imports it.
func TestAccBranchPolicyCopilotCodeReview_attributes(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             copilotCodeReviewAcc.destroyed,
		Steps:                    copilotCodeReviewAcc.attributesSteps(projectID, repoName),
	})
}
