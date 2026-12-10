//go:build (all || resource_advanced_security_repository_enablement) && !exclude_resource_advanced_security_repository_enablement

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/advancedsecurity"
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
// them back, imports them and destroys them: destroy puts back the settings the
// repository had before the resource adopted them, read through the API while the
// repository still exists.
func TestAccAdvancedSecurityRepositoryEnablement_disabled(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	node := "betterado_advanced_security_repository_enablement.test"
	config := hclAdvancedSecurityRepositoryEnablement(repoName, `
  secret_protection_enabled = false
  code_security_enabled     = false
`)
	var prior advancedSecurityRepositoryPrior

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAdvancedSecurityRepositoryEnablementDestroyed,
		Steps: []resource.TestStep{
			// The repository alone: what it holds before the resource adopts it is recorded.
			{
				Config: hclAdvancedSecurityRepositoryFixture(repoName),
				Check:  checkAdvancedSecurityRepositoryPriorRecorded("betterado_git_repository.repo", &prior),
			},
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
			// The resource leaves the configuration, the repository stays: destroy put the prior settings back.
			{
				Config: hclAdvancedSecurityRepositoryFixture(repoName),
				Check:  checkAdvancedSecurityRepositoryPriorRestored("betterado_git_repository.repo", &prior),
			},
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

// advancedSecurityRepositoryPrior is what a repository's settings were before the resource adopted
// them: each flag as the service reported it (unset is off).
type advancedSecurityRepositoryPrior struct{ secret, code bool }

func advancedSecurityRepositoryFlags(got *advancedsecurity.RepoEnablement) advancedSecurityRepositoryPrior {
	var flags advancedSecurityRepositoryPrior
	if s := got.SecretProtectionFeatures; s != nil {
		flags.secret = s.SecretProtectionEnabled != nil && *s.SecretProtectionEnabled
	}
	if c := got.CodeSecurityFeatures; c != nil {
		flags.code = c.CodeSecurityEnabled != nil && *c.CodeSecurityEnabled
	}
	return flags
}

// checkAdvancedSecurityRepositoryPriorRecorded stores what the repository at repoNode holds now.
func checkAdvancedSecurityRepositoryPriorRecorded(repoNode string, prior *advancedSecurityRepositoryPrior) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got, err := advancedSecurityRepositoryRead(s, repoNode)
		if err != nil {
			return err
		}
		*prior = advancedSecurityRepositoryFlags(got)
		return nil
	}
}

// checkAdvancedSecurityRepositoryPriorRestored reads the settings of the repository at repoNode back
// through the API and compares them with the ones recorded before the resource adopted them.
func checkAdvancedSecurityRepositoryPriorRestored(repoNode string, prior *advancedSecurityRepositoryPrior) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		return testutils.EventuallyGone(func() error {
			got, err := advancedSecurityRepositoryRead(s, repoNode)
			if err != nil {
				return err
			}
			if now := advancedSecurityRepositoryFlags(got); now != *prior {
				return fmt.Errorf("the settings of the repository are %+v after destroy, they were %+v", now, *prior)
			}
			return nil
		})
	}
}

func advancedSecurityRepositoryRead(s *terraform.State, repoNode string) (*advancedsecurity.RepoEnablement, error) {
	res, ok := s.RootModule().Resources[repoNode]
	if !ok {
		return nil, fmt.Errorf("%s not found in state", repoNode)
	}
	clients, err := getDirectClient()
	if err != nil {
		return nil, fmt.Errorf("build client: %w", err)
	}
	got, err := clients.AdvancedSecurityClient.GetRepositoryEnablement(context.Background(), res.Primary.Attributes["project_id"], res.Primary.ID)
	if err != nil {
		return nil, fmt.Errorf("reading the settings of repository %s: %w", res.Primary.ID, err)
	}
	return got, nil
}

// checkAdvancedSecurityRepositoryEnablementDestroyed checks that, once the whole configuration is
// destroyed, the repository is gone or its settings are off (what a new repository has, and what the
// resource recorded when it adopted them). What destroying the resource did to the settings is read
// back by the step that removes it while the repository still exists.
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
			got, err := clients.AdvancedSecurityClient.GetRepositoryEnablement(context.Background(), project, repository)
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return fmt.Errorf("reading the settings of repository %s: %w", repository, err)
			}
			if flags := advancedSecurityRepositoryFlags(got); flags.secret || flags.code {
				return fmt.Errorf("the settings of repository %s are still on after destroy: %+v", repository, flags)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}
