//go:build (all || data_branchpolicy_status_check) && !exclude_data_branchpolicy_status_check

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccBranchPolicyStatusCheckDataSource_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	repoName := testutils.GenerateResourceName()
	resNode := "betterado_branch_policy_status_check.p"
	dsNode := "data.betterado_branch_policy_status_check.d"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             statusCheckCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: hclBranchPolicyStatusCheckDataSource(projectID, repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dsNode, "id", resNode, "id"),
					resource.TestCheckResourceAttrPair(dsNode, "enabled", resNode, "enabled"),
					resource.TestCheckResourceAttrPair(dsNode, "blocking", resNode, "blocking"),
					resource.TestCheckResourceAttrPair(dsNode, "is_enterprise_managed", resNode, "is_enterprise_managed"),
					resource.TestCheckResourceAttrPair(dsNode, "revision", resNode, "revision"),
					resource.TestCheckResourceAttrPair(dsNode, "created_by", resNode, "created_by"),
					resource.TestCheckResourceAttrPair(dsNode, "created_date", resNode, "created_date"),
					resource.TestCheckResourceAttr(dsNode, "settings.0.name", "datasource-check"),
					resource.TestCheckResourceAttr(dsNode, "settings.0.display_name", "DS"),
					resource.TestCheckResourceAttr(dsNode, "settings.0.invalidate_on_update", "true"),
					resource.TestCheckResourceAttr(dsNode, "settings.0.applicability", "conditional"),
					resource.TestCheckResourceAttr(dsNode, "settings.0.filename_patterns.#", "2"),
					resource.TestCheckResourceAttr(dsNode, "settings.0.scope.0.match_type", "Exact"),
					resource.TestCheckResourceAttrPair(dsNode, "settings.0.scope.0.repository_id", "betterado_git_repository.r", "id"),
				),
			},
		},
	})
}

func TestAccBranchPolicyStatusCheckDataSource_notFound(t *testing.T) {
	projectID := SharedFixtureProjectID(t)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_branch_policy_status_check" "d" {
  project_id = %[1]q
  policy_id  = 2147483000
}
`, projectID),
				ExpectError: regexp.MustCompile(`(?si)(not found|no policy configuration|does not exist)`),
			},
		},
	})
}

func hclBranchPolicyStatusCheckDataSource(projectID string, repoName string) string {
	return fmt.Sprintf(`%[3]s
resource "betterado_branch_policy_status_check" "p" {
  project_id = %[1]q

  settings {
    name                 = "datasource-check"
    display_name         = "DS"
    invalidate_on_update = true
    applicability        = "conditional"
    filename_patterns    = ["*.go", "**.ts"]

    scope {
      repository_id  = betterado_git_repository.r.id
      repository_ref = betterado_git_repository.r.default_branch
      match_type     = "Exact"
    }
  }
}

data "betterado_branch_policy_status_check" "d" {
  project_id = %[1]q
  policy_id  = tonumber(betterado_branch_policy_status_check.p.id)
}
`, projectID, repoName, hclBranchPolicyStatusCheckResourceTemplate(projectID, repoName))
}
