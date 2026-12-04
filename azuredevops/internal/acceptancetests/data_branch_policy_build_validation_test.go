//go:build (all || data_branch_policy_build_validation) && !exclude_data_branch_policy_build_validation

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccBranchPolicyBuildValidationDataSource_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	node := "data.betterado_branch_policy_build_validation.test"
	res := "betterado_branch_policy_build_validation.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildValidationPolicyDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclBuildValidationDataSource(projectID, name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(node, "id", res, "id"),
					resource.TestCheckResourceAttrPair(node, "revision", res, "revision"),
					resource.TestCheckResourceAttrPair(node, "created_by", res, "created_by"),
					resource.TestCheckResourceAttrPair(node, "created_date", res, "created_date"),
					resource.TestCheckResourceAttr(node, "enabled", "true"),
					resource.TestCheckResourceAttr(node, "blocking", "false"),
					resource.TestCheckResourceAttr(node, "is_enterprise_managed", "false"),
					resource.TestCheckResourceAttr(node, "settings.0.display_name", "ci gate"),
					resource.TestCheckResourceAttrPair(node, "settings.0.build_definition_id", res, "settings.0.build_definition_id"),
					resource.TestCheckResourceAttr(node, "settings.0.manual_queue_only", "true"),
					resource.TestCheckResourceAttr(node, "settings.0.queue_on_source_update_only", "false"),
					resource.TestCheckResourceAttr(node, "settings.0.valid_duration", "360"),
					resource.TestCheckResourceAttr(node, "settings.0.filename_patterns.#", "2"),
					resource.TestCheckResourceAttr(node, "settings.0.scope.0.match_type", "Exact"),
					resource.TestCheckResourceAttrPair(node, "settings.0.scope.0.repository_id", "betterado_git_repository.test", "id"),
					resource.TestCheckResourceAttr(node, "settings.0.scope.0.repository_ref", "refs/heads/release"),
				),
			},
			{
				Config:             hclBuildValidationDataSource(projectID, name),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccBranchPolicyBuildValidationDataSource_notFound(t *testing.T) {
	projectID := SharedFixtureProjectID(t)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_branch_policy_build_validation" "test" {
  project_id = %q
  id         = "2147483000"
}
`, projectID),
				ExpectError: regexp.MustCompile(`(?s)Policy configuration not found`),
			},
		},
	})
}

func hclBuildValidationDataSource(projectID, name string) string {
	return fmt.Sprintf(`
%[1]s

resource "betterado_branch_policy_build_validation" "test" {
  project_id = %[2]q
  enabled    = true
  blocking   = false
  settings {
    display_name                = "ci gate"
    build_definition_id         = betterado_build_definition.test.id
    manual_queue_only           = true
    queue_on_source_update_only = false
    valid_duration              = 360
    filename_patterns           = ["/src/*", "*.go"]
    scope {
      repository_id  = betterado_git_repository.test.id
      repository_ref = "refs/heads/release"
      match_type     = "Exact"
    }
  }
}

data "betterado_branch_policy_build_validation" "test" {
  project_id = %[2]q
  id         = betterado_branch_policy_build_validation.test.id
}
`, hclBuildValidationTemplate(projectID, name), projectID)
}
