//go:build (all || resource_branch_policy_auto_reviewers) && !exclude_resource_branch_policy_auto_reviewers

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccBranchPolicyAutoReviewers_basic(t *testing.T) {
	if os.Getenv("AZDO_TEST_AAD_USER_EMAIL") == "" {
		t.Skip("Skip test due to AZDO_TEST_AAD_USER_EMAIL not set")
	}

	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	autoReviewerTfNode := "betterado_branch_policy_auto_reviewers.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, &[]string{"AZDO_TEST_AAD_USER_EMAIL"}) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAutoReviewersPolicyDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclAutoReviewersBasic(projectID, name, true, true, false, "auto reviewer"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(autoReviewerTfNode, "enabled", "true"),
					resource.TestCheckResourceAttr(autoReviewerTfNode, "blocking", "true"),
					resource.TestCheckResourceAttr(autoReviewerTfNode, "revision", "1"),
				),
			}, {
				Config:             hclAutoReviewersBasic(projectID, name, true, true, false, "auto reviewer"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			}, {
				Config: hclAutoReviewersBasic(projectID, name, false, false, true, "new auto reviewer"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(autoReviewerTfNode, "enabled", "false"),
					resource.TestCheckResourceAttr(autoReviewerTfNode, "blocking", "false"),
					resource.TestCheckResourceAttr(autoReviewerTfNode, "revision", "2"),
				),
			}, {
				ResourceName:      autoReviewerTfNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(autoReviewerTfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccBranchPolicyAutoReviewers_minimumApproverCount(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	autoReviewerTfNode := "betterado_branch_policy_auto_reviewers.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAutoReviewersPolicyDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclAutoReviewersMinimumApprover(projectID, name, true, true, true, "auto reviewer", 1),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(autoReviewerTfNode, "enabled", "true"),
					resource.TestCheckResourceAttr(autoReviewerTfNode, "blocking", "true"),
					resource.TestCheckResourceAttr(autoReviewerTfNode, "settings.0.submitter_can_vote", "true"),
					resource.TestCheckResourceAttr(autoReviewerTfNode, "settings.0.minimum_number_of_reviewers", "1"),
					resource.TestCheckResourceAttr(autoReviewerTfNode, "settings.0.scope.0.match_type", "Exact"),
					resource.TestCheckResourceAttr(autoReviewerTfNode, "revision", "1"),
					resource.TestCheckResourceAttrSet(autoReviewerTfNode, "created_by"),
					resource.TestMatchResourceAttr(autoReviewerTfNode, "created_date", regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T`)),
					resource.TestCheckResourceAttr(autoReviewerTfNode, "is_enterprise_managed", "false"),
					// Capture a real API GET of the live policy config as forge demo evidence.
					captureAutoReviewersPolicyEvidence(autoReviewerTfNode),
				),
			}, {
				// Idempotency: the same config plans no change.
				Config:             hclAutoReviewersMinimumApprover(projectID, name, true, true, true, "auto reviewer", 1),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			}, {
				Config: hclAutoReviewersMinimumApprover(projectID, name, true, true, true, "new auto reviewer", 2),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(autoReviewerTfNode, "enabled", "true"),
					resource.TestCheckResourceAttr(autoReviewerTfNode, "blocking", "true"),
					resource.TestCheckResourceAttr(autoReviewerTfNode, "settings.0.submitter_can_vote", "true"),
					resource.TestCheckResourceAttr(autoReviewerTfNode, "settings.0.minimum_number_of_reviewers", "2"),
					resource.TestCheckResourceAttr(autoReviewerTfNode, "settings.0.message", "new auto reviewer"),
					resource.TestCheckResourceAttr(autoReviewerTfNode, "revision", "2"),
				),
			}, {
				ResourceName:      autoReviewerTfNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(autoReviewerTfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccBranchPolicyAutoReviewers_isEnterpriseManaged(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	node := "betterado_branch_policy_auto_reviewers.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAutoReviewersPolicyDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclAutoReviewersGroup(projectID, name, "is_enterprise_managed = true", ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "is_enterprise_managed", "true"),
					resource.TestCheckResourceAttr(node, "revision", "1"),
				),
			}, {
				Config:             hclAutoReviewersGroup(projectID, name, "is_enterprise_managed = true", ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			}, {
				Config: hclAutoReviewersGroup(projectID, name, "is_enterprise_managed = false", ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "is_enterprise_managed", "false"),
					resource.TestCheckResourceAttr(node, "revision", "2"),
				),
			}, {
				ResourceName:      node,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(node),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccBranchPolicyAutoReviewers_matchTypeDefaultsToExact(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	node := "betterado_branch_policy_auto_reviewers.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAutoReviewersPolicyDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclAutoReviewersGroup(projectID, name, "", ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "settings.0.scope.0.match_type", "Exact"),
				),
			}, {
				Config:             hclAutoReviewersGroup(projectID, name, "", ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			}, {
				Config: hclAutoReviewersGroup(projectID, name, "", `match_type = "Prefix"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "settings.0.scope.0.match_type", "Prefix"),
				),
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

func TestAccBranchPolicyAutoReviewers_invalidMatchType(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAutoReviewersPolicyDestroyed,
		Steps: []resource.TestStep{
			{
				Config:      hclAutoReviewersGroup(projectID, name, "", `match_type = "Fuzzy"`),
				ExpectError: regexp.MustCompile(`(?s)Invalid Attribute Value Match.*Fuzzy`),
			},
		},
	})
}

func TestAccBranchPolicyAutoReviewers_missingSettingsIsADiagnostic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAutoReviewersPolicyDestroyed,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "betterado_branch_policy_auto_reviewers" "test" {
  project_id = %q
}
`, projectID),
				ExpectError: regexp.MustCompile(`(?s)Invalid Block.*settings`),
			},
		},
	})
}

func hclAutoReviewersBasic(projectID, name string, enabled, blocking, submitterCanVote bool, message string) string {
	return fmt.Sprintf(`
resource "betterado_git_repository" "test" {
  project_id = %[1]q
  name       = "%[2]s"
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_user_entitlement" "test" {
  principal_name       = "%[3]s"
  account_license_type = "express"
}

resource "betterado_branch_policy_auto_reviewers" "test" {
  project_id = %[1]q
  enabled    = %[4]t
  blocking   = %[5]t
  settings {
    auto_reviewer_ids  = [betterado_user_entitlement.test.id]
    submitter_can_vote = %[6]t
    message            = "%[7]s"
    path_filters       = ["*/API*.cs", "README.md"]
    scope {
      repository_id  = betterado_git_repository.test.id
      repository_ref = "refs/heads/release"
      match_type     = "Exact"
    }
  }
}
`, projectID, name, os.Getenv("AZDO_TEST_AAD_USER_EMAIL"), enabled, blocking, submitterCanVote, message)
}

func hclAutoReviewersMinimumApprover(projectID, name string, enabled, blocking, submitterCanVote bool, message string, numberOfApprovers int) string {
	return fmt.Sprintf(`
resource "betterado_git_repository" "test" {
  project_id = %[1]q
  name       = "%[2]s"
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_group" "test" {
  scope        = %[1]q
  display_name = "%[2]s-group"
}

resource "betterado_branch_policy_auto_reviewers" "test" {
  project_id = %[1]q
  enabled    = %[3]t
  blocking   = %[4]t
  settings {
    auto_reviewer_ids           = [betterado_group.test.origin_id]
    submitter_can_vote          = %[5]t
    message                     = "%[6]s"
    minimum_number_of_reviewers = %[7]d
    path_filters                = ["*/API*.cs", "README.md"]
    scope {
      repository_id  = betterado_git_repository.test.id
      repository_ref = "refs/heads/release"
      match_type     = "Exact"
    }
  }
}
`, projectID, name, enabled, blocking, submitterCanVote, message, numberOfApprovers)
}

// hclAutoReviewersGroup configures a policy whose required reviewer is a group
// the test creates. resourceAttrs are extra top-level attributes of the policy,
// scopeAttrs extra attributes of its scope block.
func hclAutoReviewersGroup(projectID, name, resourceAttrs, scopeAttrs string) string {
	return fmt.Sprintf(`
%[3]s

resource "betterado_branch_policy_auto_reviewers" "test" {
  project_id = %[1]q
  %[4]s
  settings {
    auto_reviewer_ids = [betterado_group.test.origin_id]
    scope {
      repository_id  = betterado_git_repository.test.id
      repository_ref = "refs/heads/release"
      %[5]s
    }
  }
}
`, projectID, name, hclAutoReviewersGroupTemplate(projectID, name), resourceAttrs, scopeAttrs)
}
