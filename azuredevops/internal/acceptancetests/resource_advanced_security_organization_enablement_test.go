//go:build (all || resource_advanced_security_organization_enablement) && !exclude_resource_advanced_security_organization_enablement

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

const advancedSecurityOrganizationEvidenceLabel = "acceptance-resource-advanced-security-organization-enablement"

// advancedSecurityOrganizationPreCheck skips a test that would overwrite an
// on-create default that is on: the test records no prior value to restore, and
// destroying the resource resets both defaults to off.
func advancedSecurityOrganizationPreCheck(t *testing.T) {
	t.Helper()
	testutils.PreCheck(t, nil)
	if os.Getenv("TF_ACC") == "" {
		return
	}
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("build client: %v", err)
	}
	got, err := clients.AdvancedSecurityClient.GetOrganizationEnablement(clients.Ctx)
	if err != nil {
		t.Fatalf("reading the organization enablement: %v", err)
	}
	if s := got.EnablementOnCreateSettings; s == nil || (s.EnableCodeSecurityOnCreate != nil && *s.EnableCodeSecurityOnCreate) || (s.EnableSecretProtectionOnCreate != nil && *s.EnableSecretProtectionOnCreate) {
		t.Skip("an on-create default of the organization is on: the test cannot restore it")
	}
}

// TestAccAdvancedSecurityOrganizationEnablement_disabled writes the on-create
// defaults of the organisation as off, which is what a plain organisation already
// has and so bills nothing, and reads them back, imports them and destroys them.
// The settings are organisation-wide, so the test is serial.
func TestAccAdvancedSecurityOrganizationEnablement_disabled(t *testing.T) {
	node := "betterado_advanced_security_organization_enablement.test"
	config := `
resource "betterado_advanced_security_organization_enablement" "test" {
  enable_secret_protection_on_create = false
  enable_code_security_on_create     = false
}
`

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { advancedSecurityOrganizationPreCheck(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAdvancedSecurityOrganizationDefaultsOff,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttr(node, "enable_secret_protection_on_create", "false"),
					resource.TestCheckResourceAttr(node, "enable_code_security_on_create", "false"),
					resource.TestCheckResourceAttrSet(node, "is_bundled_sku"),
					resource.TestCheckResourceAttrSet(node, "repositories.#"),
					checkAdvancedSecurityOrganizationSettingsMatchTheAPI(node),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
			{ResourceName: node, ImportState: true, ImportStateId: "organization", ImportStateVerify: true, ImportStateVerifyIgnore: []string{"repositories"}},
		},
	})
}

// TestAccAdvancedSecurityOrganizationEnablement_enabled turns the on-create
// defaults on and changes them. It bills the organisation for every repository
// created while it runs, so it runs only when AZDO_TEST_ADVSEC_BILLING_OK is set
// on an organisation with a linked Azure subscription.
func TestAccAdvancedSecurityOrganizationEnablement_enabled(t *testing.T) {
	if os.Getenv(advancedSecurityBillingEnvVar) == "" {
		t.Skip("enabling Advanced Security bills the organisation: " + advancedSecurityBillingEnvVar + " not set")
	}
	node := "betterado_advanced_security_organization_enablement.test"
	enabled := `
resource "betterado_advanced_security_organization_enablement" "test" {
  enable_secret_protection_on_create = true
  enable_code_security_on_create     = false
}
`
	updated := `
resource "betterado_advanced_security_organization_enablement" "test" {
  enable_secret_protection_on_create = false
  enable_code_security_on_create     = true
}
`

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { advancedSecurityOrganizationPreCheck(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAdvancedSecurityOrganizationDefaultsOff,
		Steps: []resource.TestStep{
			{
				Config: enabled,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "enable_secret_protection_on_create", "true"),
					resource.TestCheckResourceAttr(node, "enable_code_security_on_create", "false"),
					checkAdvancedSecurityOrganizationSettingsMatchTheAPI(node),
				),
			},
			{Config: enabled, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "enable_secret_protection_on_create", "false"),
					resource.TestCheckResourceAttr(node, "enable_code_security_on_create", "true"),
					checkAdvancedSecurityOrganizationSettingsMatchTheAPI(node),
				),
			},
			{ResourceName: node, ImportState: true, ImportStateId: "organization", ImportStateVerify: true, ImportStateVerifyIgnore: []string{"repositories"}},
		},
	})
}

func checkAdvancedSecurityOrganizationSettingsMatchTheAPI(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("build client: %w", err)
		}
		got, err := clients.AdvancedSecurityClient.GetOrganizationEnablement(clients.Ctx)
		if err != nil {
			return fmt.Errorf("reading the organization enablement: %w", err)
		}
		_ = testutils.CaptureLiveEvidence(advancedSecurityOrganizationEvidenceLabel,
			strings.Replace(os.Getenv("AZDO_ORG_SERVICE_URL"), "https://dev.azure.com/", "https://advsec.dev.azure.com/", 1)+"/_apis/management/enablement?api-version=7.2-preview.3", got)
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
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

// checkAdvancedSecurityOrganizationDefaultsOff checks that both on-create defaults
// are off after the destroy.
func checkAdvancedSecurityOrganizationDefaultsOff(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("build client: %w", err)
	}
	return testutils.EventuallyGone(func() error {
		got, err := clients.AdvancedSecurityClient.GetOrganizationEnablement(clients.Ctx)
		if err != nil {
			return fmt.Errorf("reading the organization enablement: %w", err)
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
