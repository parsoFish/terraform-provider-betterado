//go:build (all || resource_repository_policy_case_enforcement) && !exclude_resource_repository_policy_case_enforcement

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccRepositoryPolicyCaseEnforcement(t *testing.T) {
	testutils.RunTestsInSequence(t, map[string]map[string]func(t *testing.T){
		"RepositoryPolicies": {
			"basic":  testAccRepoPolicyEnforceConsistentCaseBasic,
			"update": testAccRepoPolicyEnforceConsistentCaseUpdate,
		},
		"ProjectPolicies": {
			"basic":  testAccProjectPolicyEnforceConsistentCaseBasic,
			"update": testAccProjectPolicyEnforceConsistentCaseUpdate,
		},
	})
}

func testAccRepoPolicyEnforceConsistentCaseBasic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	caseEnforceTfNode := "betterado_repository_policy_case_enforcement.test"
	repoName := testutils.GenerateResourceName()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkRepoPolicyCaseEnforcementDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclRepoPolicyEnforceConsistentCaseBasic(projectID, repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(caseEnforceTfNode, "enabled", "true"),
					resource.TestCheckResourceAttr(caseEnforceTfNode, "enforce_consistent_case", "true"),
					captureRepoPolicyCaseEnforcementEvidence(caseEnforceTfNode),
				),
			}, {
				ResourceName:      caseEnforceTfNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(caseEnforceTfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func testAccRepoPolicyEnforceConsistentCaseUpdate(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	caseEnforceTfNode := "betterado_repository_policy_case_enforcement.test"
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkRepoPolicyCaseEnforcementDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclRepoPolicyEnforceConsistentCaseBasic(projectID, repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(caseEnforceTfNode, "enabled", "true"),
				),
			}, {
				Config: hclRepoPolicyEnforceConsistentCaseUpdate(projectID, repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(caseEnforceTfNode, "enabled", "true"),
					resource.TestCheckResourceAttr(caseEnforceTfNode, "enforce_consistent_case", "false"),
				),
			}, {
				ResourceName:      "betterado_repository_policy_case_enforcement.test",
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID("betterado_repository_policy_case_enforcement.test"),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func testAccProjectPolicyEnforceConsistentCaseBasic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	caseEnforceTfNode := "betterado_repository_policy_case_enforcement.test"
	repoName := testutils.GenerateResourceName()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkRepoPolicyCaseEnforcementDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclProjectPolicyEnforceConsistentCaseBasic(projectID, repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(caseEnforceTfNode, "enabled", "true"),
					resource.TestCheckResourceAttr(caseEnforceTfNode, "enforce_consistent_case", "true"),
				),
			}, {
				ResourceName:      caseEnforceTfNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(caseEnforceTfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func testAccProjectPolicyEnforceConsistentCaseUpdate(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	caseEnforceTfNode := "betterado_repository_policy_case_enforcement.test"
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkRepoPolicyCaseEnforcementDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclProjectPolicyEnforceConsistentCaseBasic(projectID, repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(caseEnforceTfNode, "enabled", "true"),
				),
			}, {
				Config: hclProjectPolicyEnforceConsistentCaseUpdate(projectID, repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(caseEnforceTfNode, "enabled", "true"),
					resource.TestCheckResourceAttr(caseEnforceTfNode, "enforce_consistent_case", "false"),
				),
			}, {
				ResourceName:      caseEnforceTfNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(caseEnforceTfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func hclPolicyEnforceConsistentCaseResourceTemplate(projectID string, repoName string) string {
	return fmt.Sprintf(`
resource "betterado_git_repository" "test" {
  project_id = %[1]q
  name       = "%[2]s"
  initialization {
    init_type = "Clean"
  }
}
`, projectID, repoName)
}

func hclRepoPolicyEnforceConsistentCaseBasic(projectID string, repoName string) string {
	repoBlock := hclPolicyEnforceConsistentCaseResourceTemplate(projectID, repoName)
	return fmt.Sprintf(`
%s

resource "betterado_repository_policy_case_enforcement" "test" {
  project_id = %[2]q

  enabled                 = true
  blocking                = true
  enforce_consistent_case = true
  repository_ids          = [betterado_git_repository.test.id]
}`, repoBlock, projectID)
}

func hclRepoPolicyEnforceConsistentCaseUpdate(projectID string, repoName string) string {
	repoBlock := hclPolicyEnforceConsistentCaseResourceTemplate(projectID, repoName)
	return fmt.Sprintf(`
%s

resource "betterado_repository_policy_case_enforcement" "test" {
  project_id = %[2]q

  enabled                 = true
  blocking                = true
  enforce_consistent_case = false
  repository_ids          = [betterado_git_repository.test.id]
}`, repoBlock, projectID)
}

func hclProjectPolicyEnforceConsistentCaseBasic(projectID string, repoName string) string {
	repoBlock := hclPolicyEnforceConsistentCaseResourceTemplate(projectID, repoName)
	return fmt.Sprintf(`
%s

resource "betterado_repository_policy_case_enforcement" "test" {
  project_id              = %[2]q
  enabled                 = true
  blocking                = true
  enforce_consistent_case = true
  depends_on              = [betterado_git_repository.test]
}`, repoBlock, projectID)
}

func hclProjectPolicyEnforceConsistentCaseUpdate(projectID string, repoName string) string {
	repoBlock := hclPolicyEnforceConsistentCaseResourceTemplate(projectID, repoName)
	return fmt.Sprintf(`
%s

resource "betterado_repository_policy_case_enforcement" "test" {
  project_id = %[2]q

  enabled                 = true
  blocking                = true
  enforce_consistent_case = false
  depends_on              = [betterado_git_repository.test]
}`, repoBlock, projectID)
}

// TestAccRepositoryPolicyCaseEnforcement_attributes sets every added attribute to a
// non-default value on a policy scoped to one new repository, reads it back from the
// API, changes and unsets some, and imports the result. The service holds
// is_enterprise_managed and the version bounds in forms the test compares directly.
func TestAccRepositoryPolicyCaseEnforcement_attributes(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	repoName := testutils.GenerateResourceName()
	node := "betterado_repository_policy_case_enforcement.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkRepoPolicyCaseEnforcementDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclRepoPolicyCaseEnforcementAttrs(projectID, repoName, caseEnforcementAttrsFirst),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "enforce_consistent_case", "true"),
					resource.TestCheckResourceAttr(node, "is_enterprise_managed", "false"),
					resource.TestCheckResourceAttr(node, "revision", "1"),
					resource.TestCheckResourceAttrSet(node, "created_by"),
					resource.TestCheckResourceAttrSet(node, "created_date"),
					resource.TestCheckResourceAttr(node, "reject_dot_git", "true"),
					resource.TestCheckResourceAttr(node, "revert_enabled", "false"),
					resource.TestCheckResourceAttr(node, "strict_vote_mode", "true"),
					resource.TestCheckResourceAttr(node, "repo_pull_request_as_draft_by_default", "true"),
					resource.TestCheckResourceAttr(node, "breadcrumb_days", "14"),
					resource.TestCheckResourceAttr(node, "allowed_fork_targets", "2"),
					resource.TestCheckResourceAttr(node, "copilot_review_effort_level", "1"),
					resource.TestCheckResourceAttr(node, "gvfs_exempt_users.#", "1"),
					resource.TestCheckResourceAttr(node, "gvfs_exempt_users.0", caseEnforcementTestExemptUser),
					resource.TestCheckResourceAttr(node, "gvfs_allowed_version_ranges.#", "1"),
					resource.TestCheckResourceAttr(node, "gvfs_allowed_version_ranges.0.min", "1.2.3.4"),
					resource.TestCheckResourceAttr(node, "gvfs_allowed_version_ranges.0.max", "5.6.7.8"),
					resource.TestCheckNoResourceAttr(node, "gvfs_only"),
					checkRepoPolicyCaseEnforcementAgainstAPI(node, map[string]interface{}{
						"enforceConsistentCase":           true,
						"rejectDotGit":                    true,
						"revertEnabled":                   false,
						"strictVoteMode":                  true,
						"repoPullRequestAsDraftByDefault": true,
						"breadcrumbDays":                  float64(14),
						"allowedForkTargets":              float64(2),
						"copilotReviewEffortLevel":        float64(1),
						"gvfsOnly":                        nil,
					}, false),
					captureRepoPolicyCaseEnforcementEvidence(node),
				),
			},
			{
				Config:             hclRepoPolicyCaseEnforcementAttrs(projectID, repoName, caseEnforcementAttrsFirst),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// Change some, unset others (gvfs_exempt_users, revert_enabled, copilot_review_effort_level),
				// and turn the enterprise flag on.
				Config: hclRepoPolicyCaseEnforcementAttrs(projectID, repoName, caseEnforcementAttrsSecond),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "enforce_consistent_case", "false"),
					resource.TestCheckResourceAttr(node, "is_enterprise_managed", "true"),
					resource.TestCheckResourceAttr(node, "revision", "2"),
					resource.TestCheckResourceAttr(node, "reject_dot_git", "false"),
					resource.TestCheckResourceAttr(node, "breadcrumb_days", "0"),
					resource.TestCheckResourceAttr(node, "gvfs_only", "true"),
					resource.TestCheckNoResourceAttr(node, "revert_enabled"),
					resource.TestCheckNoResourceAttr(node, "copilot_review_effort_level"),
					resource.TestCheckNoResourceAttr(node, "gvfs_exempt_users.#"),
					resource.TestCheckResourceAttr(node, "gvfs_allowed_version_ranges.#", "2"),
					resource.TestCheckResourceAttr(node, "gvfs_allowed_version_ranges.0.min", "1.0.0.0"),
					resource.TestCheckNoResourceAttr(node, "gvfs_allowed_version_ranges.0.max"),
					resource.TestCheckNoResourceAttr(node, "gvfs_allowed_version_ranges.1.min"),
					resource.TestCheckResourceAttr(node, "gvfs_allowed_version_ranges.1.max", "9.9.9.9"),
					checkRepoPolicyCaseEnforcementAgainstAPI(node, map[string]interface{}{
						"enforceConsistentCase":    false,
						"rejectDotGit":             false,
						"revertEnabled":            nil,
						"breadcrumbDays":           float64(0),
						"gvfsOnly":                 true,
						"copilotReviewEffortLevel": nil,
						"gvfsExemptUsers":          nil,
					}, true),
				),
			},
			{
				Config:             hclRepoPolicyCaseEnforcementAttrs(projectID, repoName, caseEnforcementAttrsSecond),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// The enterprise flag is put back so the policy is an ordinary one when it is destroyed.
				Config: hclRepoPolicyCaseEnforcementAttrs(projectID, repoName, caseEnforcementAttrsThird),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "is_enterprise_managed", "false"),
					checkRepoPolicyCaseEnforcementAgainstAPI(node, map[string]interface{}{"enforceConsistentCase": true}, false),
				),
			},
			{
				ResourceName:      node,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(node),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccRepositoryPolicyCaseEnforcement_rejectsBadSettings shows the validators speak for the
// service: a malformed id or version is refused before any request is sent.
func TestAccRepositoryPolicyCaseEnforcement_rejectsBadSettings(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	repoName := testutils.GenerateResourceName()
	for name, tc := range map[string]struct {
		attrs string
		want  string
	}{
		"uppercase id":  {`gvfs_exempt_users = ["5F7D94C9-9BBD-4DD1-9AD7-B203EB2E21D9"]`, `lowercase GUID`},
		"short version": {`gvfs_allowed_version_ranges = [{ min = "1.0.0" }]`, `four-part version`},
	} {
		t.Run(name, func(t *testing.T) {
			resource.ParallelTest(t, resource.TestCase{
				PreCheck:                 func() { testutils.PreCheck(t, nil) },
				ProtoV6ProviderFactories: testutils.GetProviderFactories(),
				Steps: []resource.TestStep{{
					Config:      hclRepoPolicyCaseEnforcementAttrs(projectID, repoName, "enforce_consistent_case = true\n  "+tc.attrs),
					ExpectError: regexp.MustCompile(`(?s)` + tc.want),
					PlanOnly:    true,
				}},
			})
		})
	}
}
