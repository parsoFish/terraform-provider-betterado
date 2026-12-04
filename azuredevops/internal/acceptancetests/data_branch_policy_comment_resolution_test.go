//go:build (all || data_branch_policy_comment_resolution) && !exclude_data_branch_policy_comment_resolution

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccBranchPolicyCommentResolutionDataSource_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	node := "data.betterado_branch_policy_comment_resolution.test"
	res := "betterado_branch_policy_comment_resolution.test"
	config := hclCommentResolutionDataSource(projectID, name)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkCommentResolutionPolicyDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(node, "id", res, "id"),
					resource.TestCheckResourceAttrPair(node, "revision", res, "revision"),
					resource.TestCheckResourceAttrPair(node, "created_by", res, "created_by"),
					resource.TestCheckResourceAttrPair(node, "created_date", res, "created_date"),
					resource.TestCheckResourceAttr(node, "enabled", "true"),
					resource.TestCheckResourceAttr(node, "blocking", "false"),
					resource.TestCheckResourceAttr(node, "is_enterprise_managed", "false"),
					resource.TestCheckResourceAttr(node, "settings.0.scope.0.match_type", "Prefix"),
					resource.TestCheckResourceAttrPair(node, "settings.0.scope.0.repository_id", "betterado_git_repository.test", "id"),
					resource.TestCheckResourceAttr(node, "settings.0.scope.0.repository_ref", "refs/heads/release"),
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

func TestAccBranchPolicyCommentResolutionDataSource_notFound(t *testing.T) {
	projectID := SharedFixtureProjectID(t)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_branch_policy_comment_resolution" "test" {
  project_id = %q
  id         = "2147483000"
}
`, projectID),
				ExpectError: regexp.MustCompile(`(?s)Policy configuration not found`),
			},
		},
	})
}

func hclCommentResolutionDataSource(projectID, name string) string {
	return hclCommentResolutionTemplate(projectID, name) + fmt.Sprintf(`
resource "betterado_branch_policy_comment_resolution" "test" {
  project_id = %[1]q
  enabled    = true
  blocking   = false
  settings {
    scope {
      repository_id  = betterado_git_repository.test.id
      repository_ref = "refs/heads/release"
      match_type     = "Prefix"
    }
  }
}

data "betterado_branch_policy_comment_resolution" "test" {
  project_id = %[1]q
  id         = betterado_branch_policy_comment_resolution.test.id
}
`, projectID)
}
