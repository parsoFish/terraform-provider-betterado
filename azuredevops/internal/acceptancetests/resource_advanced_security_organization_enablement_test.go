//go:build (all || resource_advanced_security_organization_enablement) && !exclude_resource_advanced_security_organization_enablement

package acceptancetests

import (
	"context"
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
// on-create default that is on, which bills the organisation if the test is
// interrupted. It then records the defaults (off) that destroying the resource
// has to put back, and puts them back itself when the test ends.
func advancedSecurityOrganizationPreCheck(t *testing.T, prior *advancedSecurityPrior) {
	t.Helper()
	testutils.PreCheck(t, nil)
	if os.Getenv("TF_ACC") == "" {
		return
	}
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("build client: %v", err)
	}
	got, err := clients.AdvancedSecurityClient.GetOrganizationEnablement(context.Background())
	if err != nil {
		t.Fatalf("reading the organization enablement: %v", err)
	}
	if s := got.EnablementOnCreateSettings; s == nil || (s.EnableCodeSecurityOnCreate != nil && *s.EnableCodeSecurityOnCreate) || (s.EnableSecretProtectionOnCreate != nil && *s.EnableSecretProtectionOnCreate) {
		t.Skip("an on-create default of the organization is on: the test does not touch a default that bills")
	}
	advancedSecurityRecordScope(t, "the organization", prior, clients.AdvancedSecurityClient.GetOrganizationEnablement, clients.AdvancedSecurityClient.UpdateOrganizationEnablement)
}

// TestAccAdvancedSecurityOrganizationEnablement_disabled writes the on-create
// defaults of the organisation as off, which is what a plain organisation already
// has and so bills nothing, and reads them back, imports them and destroys them.
// The settings are organisation-wide, so the test is serial.
func TestAccAdvancedSecurityOrganizationEnablement_disabled(t *testing.T) {
	var prior advancedSecurityPrior
	node := "betterado_advanced_security_organization_enablement.test"
	config := `
resource "betterado_advanced_security_organization_enablement" "test" {
  enable_secret_protection_on_create = false
  enable_code_security_on_create     = false
}
`

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { advancedSecurityOrganizationPreCheck(t, &prior) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAdvancedSecurityOrganizationDefaultsRestored(&prior),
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
	var prior advancedSecurityPrior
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
		PreCheck:                 func() { advancedSecurityOrganizationPreCheck(t, &prior) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAdvancedSecurityOrganizationDefaultsRestored(&prior),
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
		got, err := clients.AdvancedSecurityClient.GetOrganizationEnablement(context.Background())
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

// checkAdvancedSecurityOrganizationDefaultsRestored reads both on-create defaults back after the
// destroy and compares them with the ones recorded before the test.
func checkAdvancedSecurityOrganizationDefaultsRestored(prior *advancedSecurityPrior) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("build client: %w", err)
		}
		return advancedSecurityCheckScopeRestored("the organization", prior, clients.AdvancedSecurityClient.GetOrganizationEnablement)
	}
}
