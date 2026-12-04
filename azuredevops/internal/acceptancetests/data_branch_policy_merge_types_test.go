//go:build (all || data_branch_policy_merge_types) && !exclude_data_branch_policy_merge_types

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccBranchPolicyMergeTypesDataSource_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	node := "data.betterado_branch_policy_merge_types.test"
	res := "betterado_branch_policy_merge_types.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkMergeTypesPolicyDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclMergeTypesDataSource(projectID, name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(node, "id", res, "id"),
					resource.TestCheckResourceAttrPair(node, "revision", res, "revision"),
					resource.TestCheckResourceAttrPair(node, "created_by", res, "created_by"),
					resource.TestCheckResourceAttrPair(node, "created_date", res, "created_date"),
					resource.TestCheckResourceAttr(node, "enabled", "true"),
					resource.TestCheckResourceAttr(node, "blocking", "false"),
					resource.TestCheckResourceAttr(node, "is_enterprise_managed", "false"),
					resource.TestCheckResourceAttr(node, "settings.0.allow_squash", "true"),
					resource.TestCheckResourceAttr(node, "settings.0.allow_rebase_with_merge", "true"),
					resource.TestCheckResourceAttr(node, "settings.0.allow_basic_no_fast_forward", "false"),
					resource.TestCheckResourceAttr(node, "settings.0.scope.0.match_type", "Exact"),
					resource.TestCheckResourceAttrPair(node, "settings.0.scope.0.repository_id", "betterado_git_repository.test", "id"),
					resource.TestCheckResourceAttr(node, "settings.0.scope.0.repository_ref", "refs/heads/release"),
				),
			},
			{
				Config:             hclMergeTypesDataSource(projectID, name),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccBranchPolicyMergeTypesDataSource_notFound(t *testing.T) {
	projectID := SharedFixtureProjectID(t)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_branch_policy_merge_types" "test" {
  project_id = %q
  id         = "2147483000"
}
`, projectID),
				ExpectError: regexp.MustCompile(`(?s)Policy configuration not found`),
			},
		},
	})
}

func hclMergeTypesDataSource(projectID, name string) string {
	return fmt.Sprintf(`
%[3]s

resource "betterado_branch_policy_merge_types" "test" {
  project_id = %[1]q
  enabled    = true
  blocking   = false
  settings {
    allow_squash            = true
    allow_rebase_with_merge = true
    scope {
      repository_id  = betterado_git_repository.test.id
      repository_ref = "refs/heads/release"
      match_type     = "Exact"
    }
  }
}

data "betterado_branch_policy_merge_types" "test" {
  project_id = %[1]q
  id         = betterado_branch_policy_merge_types.test.id
}
`, projectID, name, hclMergeTypesTemplate(projectID, name))
}
