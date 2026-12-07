//go:build (all || resource_advanced_security_project_enablement) && !exclude_resource_advanced_security_project_enablement

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const advancedSecurityProjectEvidenceLabel = "acceptance-resource-advanced-security-project-enablement"

func hclAdvancedSecurityProjectEnablement(secret, code bool) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %q
}

resource "betterado_advanced_security_project_enablement" "test" {
  project_id                         = data.betterado_project.project.id
  enable_secret_protection_on_create = %t
  enable_code_security_on_create     = %t
}
`, SharedFixtureProjectName, secret, code)
}

// advancedSecurityProjectPreCheck skips a test that would overwrite an on-create
// default of the shared fixture project that is on: the test records no prior
// value to restore, and destroying the resource resets both defaults to off.
func advancedSecurityProjectPreCheck(t *testing.T) {
	t.Helper()
	preCheckGitRepository(t)
	if os.Getenv("TF_ACC") == "" {
		return
	}
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("build client: %v", err)
	}
	got, err := clients.AdvancedSecurityClient.GetProjectEnablement(clients.Ctx, SharedFixtureProjectName)
	if err != nil {
		t.Fatalf("reading the project enablement: %v", err)
	}
	if s := got.EnablementOnCreateSettings; s == nil || (s.EnableCodeSecurityOnCreate != nil && *s.EnableCodeSecurityOnCreate) || (s.EnableSecretProtectionOnCreate != nil && *s.EnableSecretProtectionOnCreate) {
		t.Skip("an on-create default of the shared fixture project is on: the test cannot restore it")
	}
}

// TestAccAdvancedSecurityProjectEnablement_disabled writes the on-create defaults
// of the shared fixture project as off, which is what it already has and so bills
// nothing, and reads them back, imports them and destroys them. The settings are
// per project, so the test is serial.
func TestAccAdvancedSecurityProjectEnablement_disabled(t *testing.T) {
	node := "betterado_advanced_security_project_enablement.test"
	config := hclAdvancedSecurityProjectEnablement(false, false)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { advancedSecurityProjectPreCheck(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAdvancedSecurityProjectDefaultsOff,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(node, "project_id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrPair(node, "id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttr(node, "enable_secret_protection_on_create", "false"),
					resource.TestCheckResourceAttr(node, "enable_code_security_on_create", "false"),
					resource.TestCheckResourceAttrSet(node, "is_bundled_sku"),
					resource.TestCheckResourceAttrSet(node, "repositories.#"),
					checkAdvancedSecurityProjectSettingsMatchTheAPI(node),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
			{ResourceName: node, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"repositories"}},
		},
	})
}

// TestAccAdvancedSecurityProjectEnablement_enabled turns the on-create defaults of
// the project on and changes them. It bills the organisation for every repository
// created while it runs, so it runs only when AZDO_TEST_ADVSEC_BILLING_OK is set
// on an organisation with a linked Azure subscription.
func TestAccAdvancedSecurityProjectEnablement_enabled(t *testing.T) {
	if os.Getenv(advancedSecurityBillingEnvVar) == "" {
		t.Skip("enabling Advanced Security bills the organisation: " + advancedSecurityBillingEnvVar + " not set")
	}
	node := "betterado_advanced_security_project_enablement.test"
	enabled := hclAdvancedSecurityProjectEnablement(true, false)
	updated := hclAdvancedSecurityProjectEnablement(false, true)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { advancedSecurityProjectPreCheck(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAdvancedSecurityProjectDefaultsOff,
		Steps: []resource.TestStep{
			{
				Config: enabled,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "enable_secret_protection_on_create", "true"),
					resource.TestCheckResourceAttr(node, "enable_code_security_on_create", "false"),
					checkAdvancedSecurityProjectSettingsMatchTheAPI(node),
				),
			},
			{Config: enabled, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "enable_secret_protection_on_create", "false"),
					resource.TestCheckResourceAttr(node, "enable_code_security_on_create", "true"),
					checkAdvancedSecurityProjectSettingsMatchTheAPI(node),
				),
			},
			{ResourceName: node, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"repositories"}},
		},
	})
}

func checkAdvancedSecurityProjectSettingsMatchTheAPI(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("build client: %w", err)
		}
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		project := res.Primary.Attributes["project_id"]
		got, err := clients.AdvancedSecurityClient.GetProjectEnablement(clients.Ctx, project)
		if err != nil {
			return fmt.Errorf("reading the project enablement: %w", err)
		}
		_ = testutils.CaptureLiveEvidence(advancedSecurityProjectEvidenceLabel,
			strings.Replace(os.Getenv("AZDO_ORG_SERVICE_URL"), "https://dev.azure.com/", "https://advsec.dev.azure.com/", 1)+"/"+project+"/_apis/management/enablement?api-version=7.2-preview.3", got)
		if got.EnablementOnCreateSettings == nil {
			return fmt.Errorf("the API returned no on-create settings")
		}
		for attr, want := range map[string]string{
			"enable_secret_protection_on_create": advancedSecurityBoolText(got.EnablementOnCreateSettings.EnableSecretProtectionOnCreate),
			"enable_code_security_on_create":     advancedSecurityBoolText(got.EnablementOnCreateSettings.EnableCodeSecurityOnCreate),
		} {
			if res.Primary.Attributes[attr] != want {
				return fmt.Errorf("%s is %q, the API returns %q", attr, res.Primary.Attributes[attr], want)
			}
		}
		return nil
	}
}

// checkAdvancedSecurityProjectDefaultsOff checks that both on-create defaults of
// the shared fixture project are off after the destroy.
func checkAdvancedSecurityProjectDefaultsOff(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("build client: %w", err)
	}
	return testutils.EventuallyGone(func() error {
		got, err := clients.AdvancedSecurityClient.GetProjectEnablement(clients.Ctx, SharedFixtureProjectName)
		if err != nil {
			return fmt.Errorf("reading the project enablement: %w", err)
		}
		if st := got.EnablementOnCreateSettings; st != nil {
			if st.EnableSecretProtectionOnCreate != nil && *st.EnableSecretProtectionOnCreate {
				return fmt.Errorf("Secret Protection on create is still on after destroy")
			}
			if st.EnableCodeSecurityOnCreate != nil && *st.EnableCodeSecurityOnCreate {
				return fmt.Errorf("Code Security on create is still on after destroy")
			}
		}
		return nil
	})
}
