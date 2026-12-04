//go:build (all || resource_branch_policy_build_validation) && !exclude_resource_branch_policy_build_validation

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccBranchPolicyBuildValidation_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	buildValidationTfNode := "betterado_branch_policy_build_validation.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildValidationPolicyDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclBuildValidationBasic(projectID, name, true, true, "build validation", 0, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(buildValidationTfNode, "id"),
					resource.TestCheckResourceAttr(buildValidationTfNode, "enabled", "true"),
					resource.TestCheckResourceAttr(buildValidationTfNode, "settings.0.filename_patterns.#", "3"),
					resource.TestCheckResourceAttr(buildValidationTfNode, "settings.0.scope.0.match_type", "Exact"),
					resource.TestCheckResourceAttr(buildValidationTfNode, "revision", "1"),
					resource.TestCheckResourceAttrSet(buildValidationTfNode, "created_by"),
					resource.TestMatchResourceAttr(buildValidationTfNode, "created_date", regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T`)),
					resource.TestCheckResourceAttr(buildValidationTfNode, "is_enterprise_managed", "false"),
					// Capture a real API GET of the live policy config as forge demo evidence.
					captureBuildValidationPolicyEvidence(buildValidationTfNode),
				),
			}, {
				// Idempotency: the same config plans no change.
				Config:             hclBuildValidationBasic(projectID, name, true, true, "build validation", 0, ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			}, {
				Config: hclBuildValidationBasic(projectID, name, false, false, "build validation rename", 720, "is_enterprise_managed = true"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(buildValidationTfNode, "enabled", "false"),
					resource.TestCheckResourceAttr(buildValidationTfNode, "blocking", "false"),
					resource.TestCheckResourceAttr(buildValidationTfNode, "settings.0.display_name", "build validation rename"),
					resource.TestCheckResourceAttr(buildValidationTfNode, "settings.0.valid_duration", "720"),
					resource.TestCheckResourceAttr(buildValidationTfNode, "settings.0.filename_patterns.#", "3"),
					resource.TestCheckResourceAttr(buildValidationTfNode, "is_enterprise_managed", "true"),
					resource.TestCheckResourceAttr(buildValidationTfNode, "revision", "2"),
					resource.TestCheckResourceAttrSet(buildValidationTfNode, "created_by"),
				),
			}, {
				Config:             hclBuildValidationBasic(projectID, name, false, false, "build validation rename", 720, "is_enterprise_managed = true"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			}, {
				ResourceName:      buildValidationTfNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(buildValidationTfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccBranchPolicyBuildValidation_matchTypeDefaultsToExact(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	node := "betterado_branch_policy_build_validation.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildValidationPolicyDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclBuildValidationMatchType(projectID, name, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "settings.0.scope.0.match_type", "Exact"),
				),
			}, {
				Config:             hclBuildValidationMatchType(projectID, name, ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			}, {
				Config: hclBuildValidationMatchType(projectID, name, "Prefix"),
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

func TestAccBranchPolicyBuildValidation_invalidMatchType(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildValidationPolicyDestroyed,
		Steps: []resource.TestStep{
			{
				Config:      hclBuildValidationMatchType(projectID, name, "Fuzzy"),
				ExpectError: regexp.MustCompile(`(?s)Invalid Attribute Value Match.*Fuzzy`),
			},
		},
	})
}

func TestAccBranchPolicyBuildValidation_missingSettingsIsADiagnostic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildValidationPolicyDestroyed,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "betterado_branch_policy_build_validation" "test" {
  project_id = %q
}
`, projectID),
				ExpectError: regexp.MustCompile(`(?s)Invalid Block.*settings`),
			},
		},
	})
}

// hclBuildValidationBasic renders the policy; extra is raw HCL placed in the
// resource body (for example is_enterprise_managed = true).
func hclBuildValidationBasic(projectID, name string, enabled, blocking bool, displayName string, validDuration int, extra string) string {
	return fmt.Sprintf(`
%[1]s

resource "betterado_branch_policy_build_validation" "test" {
  project_id = %[2]q
  enabled    = %[3]t
  blocking   = %[4]t
  %[7]s
  settings {
    display_name        = "%[5]s"
    valid_duration      = %[6]d
    build_definition_id = betterado_build_definition.test.id
    filename_patterns = [
      "/WebApp/*",
      "!/WebApp/Tests/*",
      "*.cs"
    ]
    scope {
      repository_id  = betterado_git_repository.test.id
      repository_ref = "refs/heads/release"
      match_type     = "Exact"
    }
  }
}`, hclBuildValidationTemplate(projectID, name), projectID, enabled, blocking, displayName, validDuration, extra)
}

func hclBuildValidationMatchType(projectID, name, matchType string) string {
	matchTypeLine := ""
	if matchType != "" {
		matchTypeLine = fmt.Sprintf("match_type     = %q", matchType)
	}
	return fmt.Sprintf(`
%[1]s

resource "betterado_branch_policy_build_validation" "test" {
  project_id = %[2]q
  settings {
    display_name        = "build validation"
    build_definition_id = betterado_build_definition.test.id
    scope {
      repository_id  = betterado_git_repository.test.id
      repository_ref = "refs/heads/release"
      %[3]s
    }
  }
}`, hclBuildValidationTemplate(projectID, name), projectID, matchTypeLine)
}
