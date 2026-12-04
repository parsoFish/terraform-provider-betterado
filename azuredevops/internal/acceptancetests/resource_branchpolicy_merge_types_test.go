//go:build (all || resource_branch_policy_merge_types) && !exclude_resource_branch_policy_merge_types

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccBranchPolicyMergeTypes_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	node := "betterado_branch_policy_merge_types.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkMergeTypesPolicyDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclMergeTypesBasic(projectID, name, true, true, true, true, true, true, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "enabled", "true"),
					resource.TestCheckResourceAttr(node, "settings.0.allow_squash", "true"),
					resource.TestCheckResourceAttr(node, "settings.0.allow_rebase_and_fast_forward", "true"),
					resource.TestCheckResourceAttr(node, "settings.0.allow_basic_no_fast_forward", "true"),
					resource.TestCheckResourceAttr(node, "settings.0.allow_rebase_with_merge", "true"),
					resource.TestCheckResourceAttr(node, "settings.0.scope.0.match_type", "Exact"),
					resource.TestCheckResourceAttr(node, "revision", "1"),
					resource.TestCheckResourceAttrSet(node, "created_by"),
					resource.TestMatchResourceAttr(node, "created_date", regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T`)),
					resource.TestCheckResourceAttr(node, "is_enterprise_managed", "false"),
					captureMergeTypesPolicyEvidence(node),
				),
			}, {
				// Idempotency: the same config plans no change.
				Config:             hclMergeTypesBasic(projectID, name, true, true, true, true, true, true, false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			}, {
				Config: hclMergeTypesBasic(projectID, name, false, false, false, false, false, false, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "enabled", "false"),
					resource.TestCheckResourceAttr(node, "settings.0.allow_squash", "false"),
					resource.TestCheckResourceAttr(node, "settings.0.allow_rebase_and_fast_forward", "false"),
					resource.TestCheckResourceAttr(node, "settings.0.allow_basic_no_fast_forward", "false"),
					resource.TestCheckResourceAttr(node, "settings.0.allow_rebase_with_merge", "false"),
					resource.TestCheckResourceAttr(node, "is_enterprise_managed", "true"),
					resource.TestCheckResourceAttr(node, "revision", "2"),
				),
			}, {
				Config:             hclMergeTypesBasic(projectID, name, false, false, false, false, false, false, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			}, {
				ResourceName:      node,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(node),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccBranchPolicyMergeTypes_matchTypeDefaultsToExact(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	node := "betterado_branch_policy_merge_types.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkMergeTypesPolicyDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclMergeTypesMatchType(projectID, name, ""),
				Check:  resource.TestCheckResourceAttr(node, "settings.0.scope.0.match_type", "Exact"),
			}, {
				Config:             hclMergeTypesMatchType(projectID, name, ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			}, {
				Config: hclMergeTypesMatchType(projectID, name, "Prefix"),
				Check:  resource.TestCheckResourceAttr(node, "settings.0.scope.0.match_type", "Prefix"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(node, plancheck.ResourceActionUpdate)},
				},
			}, {
				ResourceName:      node,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(node),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccBranchPolicyMergeTypes_invalidMatchType(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkMergeTypesPolicyDestroyed,
		Steps: []resource.TestStep{
			{
				Config:      hclMergeTypesMatchType(projectID, name, "Fuzzy"),
				ExpectError: regexp.MustCompile(`(?s)Invalid Attribute Value Match.*Fuzzy`),
			},
		},
	})
}

func TestAccBranchPolicyMergeTypes_missingSettingsIsADiagnostic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkMergeTypesPolicyDestroyed,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "betterado_branch_policy_merge_types" "test" {
  project_id = %q
}
`, projectID),
				ExpectError: regexp.MustCompile(`(?s)Invalid Block.*settings`),
			},
		},
	})
}

func hclMergeTypesBasic(projectID, name string, enabled, blocking, allowSquash, allowRebase, allowNoFastForward, allowRebaseMerge, enterpriseManaged bool) string {
	return fmt.Sprintf(`
%[10]s

resource "betterado_branch_policy_merge_types" "test" {
  project_id            = %[1]q
  enabled               = %[3]t
  blocking              = %[4]t
  is_enterprise_managed = %[9]t
  settings {
    allow_squash                  = %[5]t
    allow_rebase_and_fast_forward = %[6]t
    allow_basic_no_fast_forward   = %[7]t
    allow_rebase_with_merge       = %[8]t
    scope {
      repository_id  = betterado_git_repository.test.id
      repository_ref = "refs/heads/release"
      match_type     = "Exact"
    }
  }
}`, projectID, name, enabled, blocking, allowSquash, allowRebase, allowNoFastForward, allowRebaseMerge, enterpriseManaged, hclMergeTypesTemplate(projectID, name))
}

// hclMergeTypesMatchType renders a policy whose scope omits match_type when
// matchType is empty, so the default applies.
func hclMergeTypesMatchType(projectID, name, matchType string) string {
	matchLine := ""
	if matchType != "" {
		matchLine = fmt.Sprintf("match_type     = %q", matchType)
	}
	return fmt.Sprintf(`
%[3]s

resource "betterado_branch_policy_merge_types" "test" {
  project_id = %[1]q
  settings {
    allow_squash = true
    scope {
      repository_id  = betterado_git_repository.test.id
      repository_ref = "refs/heads/release"
      %[2]s
    }
  }
}`, projectID, matchLine, hclMergeTypesTemplate(projectID, name))
}
