//go:build (all || resource_advanced_security_repository_enablement) && !exclude_resource_advanced_security_repository_enablement

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

const (
	advancedSecurityRepositoryEvidenceLabel = "acceptance-resource-advanced-security-repository-enablement"
)

func hclAdvancedSecurityRepositoryEnablement(repoName, settings string) string {
	return hclAdvancedSecurityRepositoryFixture(repoName) + fmt.Sprintf(`
resource "betterado_advanced_security_repository_enablement" "test" {
  project_id    = data.betterado_project.project.id
  repository_id = betterado_git_repository.repo.id
%s
}
`, settings)
}

// TestAccAdvancedSecurityRepositoryEnablement_disabled writes the settings of a
// repository the test creates with Secret Protection and Code Security off,
// which is what a new repository already has and so bills nothing, and reads
// them back, imports them and destroys them.
func TestAccAdvancedSecurityRepositoryEnablement_disabled(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	node := "betterado_advanced_security_repository_enablement.test"
	config := hclAdvancedSecurityRepositoryEnablement(repoName, `
  secret_protection_enabled = false
  code_security_enabled     = false
`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAdvancedSecurityRepositoryEnablementDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(node, "project_id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrPair(node, "repository_id", "betterado_git_repository.repo", "id"),
					resource.TestCheckResourceAttr(node, "secret_protection_enabled", "false"),
					resource.TestCheckResourceAttr(node, "code_security_enabled", "false"),
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrSet(node, "is_bundled_sku"),
					checkAdvancedSecurityRepositoryMatchesTheAPI(node, advancedSecurityRepositoryEvidenceLabel),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
			{ResourceName: node, ImportState: true, ImportStateVerify: true},
		},
	})
}

// TestAccAdvancedSecurityRepositoryEnablement_enabled turns Secret Protection and
// Code Security on, changes the Code Security features, and imports the result.
// It bills the organisation, so it runs only when AZDO_TEST_ADVSEC_BILLING_OK is
// set on an organisation with a linked Azure subscription.
func TestAccAdvancedSecurityRepositoryEnablement_enabled(t *testing.T) {
	if os.Getenv(advancedSecurityBillingEnvVar) == "" {
		t.Skip("enabling Advanced Security bills the organisation: " + advancedSecurityBillingEnvVar + " not set")
	}
	repoName := testutils.GenerateResourceName()
	node := "betterado_advanced_security_repository_enablement.test"
	enabled := hclAdvancedSecurityRepositoryEnablement(repoName, `
  secret_protection_enabled = true
  code_security_enabled     = true
  dependabot_enabled        = true
  codeql_enabled            = false
`)
	updated := hclAdvancedSecurityRepositoryEnablement(repoName, `
  secret_protection_enabled = true
  code_security_enabled     = true
  dependabot_enabled        = false
  codeql_enabled            = true
`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAdvancedSecurityRepositoryEnablementDestroyed,
		Steps: []resource.TestStep{
			{
				Config: enabled,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "secret_protection_enabled", "true"),
					resource.TestCheckResourceAttr(node, "code_security_enabled", "true"),
					resource.TestCheckResourceAttr(node, "dependabot_enabled", "true"),
					resource.TestCheckResourceAttr(node, "codeql_enabled", "false"),
					resource.TestCheckResourceAttrSet(node, "secret_protection_last_changed_date"),
					resource.TestCheckResourceAttrSet(node, "code_security_changed_by"),
					checkAdvancedSecurityRepositoryMatchesTheAPI(node, advancedSecurityRepositoryEvidenceLabel),
				),
			},
			{Config: enabled, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "dependabot_enabled", "false"),
					resource.TestCheckResourceAttr(node, "codeql_enabled", "true"),
					checkAdvancedSecurityRepositoryMatchesTheAPI(node, advancedSecurityRepositoryEvidenceLabel),
				),
			},
			{ResourceName: node, ImportState: true, ImportStateVerify: true},
		},
	})
}

// TestAccAdvancedSecurityRepositoryEnablement_badImportID rejects an import ID
// that is not project/repository.
func TestAccAdvancedSecurityRepositoryEnablement_badImportID(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	node := "betterado_advanced_security_repository_enablement.test"
	config := hclAdvancedSecurityRepositoryEnablement(repoName, `
  secret_protection_enabled = false
`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAdvancedSecurityRepositoryEnablementDestroyed,
		Steps: []resource.TestStep{
			{Config: config},
			{ResourceName: node, ImportState: true, ImportStateId: "no-slash", ExpectError: regexp.MustCompile(`project_id/repository_id`)},
		},
	})
}

// checkAdvancedSecurityRepositoryEnablementDestroyed checks that the settings are
// off, or the repository gone, after the destroy.
func checkAdvancedSecurityRepositoryEnablementDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("build client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_advanced_security_repository_enablement" {
			continue
		}
		project, repository := res.Primary.Attributes["project_id"], res.Primary.Attributes["repository_id"]
		err := testutils.EventuallyGone(func() error {
			got, err := clients.AdvancedSecurityClient.GetRepositoryEnablement(clients.Ctx, project, repository)
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return fmt.Errorf("reading the settings of repository %s: %w", repository, err)
			}
			if s := got.SecretProtectionFeatures; s != nil && s.SecretProtectionEnabled != nil && *s.SecretProtectionEnabled {
				return fmt.Errorf("Secret Protection of repository %s is still on after destroy", repository)
			}
			if c := got.CodeSecurityFeatures; c != nil && c.CodeSecurityEnabled != nil && *c.CodeSecurityEnabled {
				return fmt.Errorf("Code Security of repository %s is still on after destroy", repository)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}
