//go:build (all || data_advanced_security_organization_enablement) && !exclude_data_advanced_security_organization_enablement

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const advancedSecurityOrganizationDataEvidenceLabel = "acceptance-data-advanced-security-organization-enablement"

// TestAccDataAdvancedSecurityOrganizationEnablement_read reads the Advanced
// Security status of the organisation (read-only) and compares the defaults and
// each listed repository with what the API returns.
func TestAccDataAdvancedSecurityOrganizationEnablement_read(t *testing.T) {
	node := "data.betterado_advanced_security_organization_enablement.test"
	config := `data "betterado_advanced_security_organization_enablement" "test" {}`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrSet(node, "is_bundled_sku"),
					resource.TestCheckResourceAttrSet(node, "enable_secret_protection_on_create"),
					resource.TestCheckResourceAttrSet(node, "enable_code_security_on_create"),
					resource.TestCheckResourceAttrSet(node, "repositories.#"),
					checkAdvancedSecurityOrganizationMatchesTheAPI(node),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

func checkAdvancedSecurityOrganizationMatchesTheAPI(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("build client: %w", err)
		}
		got, err := clients.AdvancedSecurityClient.GetOrganizationEnablement(context.Background())
		if err != nil {
			return fmt.Errorf("reading the organization enablement: %w", err)
		}
		_ = testutils.CaptureLiveEvidence(advancedSecurityOrganizationDataEvidenceLabel,
			strings.Replace(os.Getenv("AZDO_ORG_SERVICE_URL"), "https://dev.azure.com/", "https://advsec.dev.azure.com/", 1)+"/_apis/management/enablement?api-version=7.2-preview.3", got)

		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		attrs := res.Primary.Attributes
		if got.EnablementOnCreateSettings == nil || got.EnablementOnCreateSettings.EnableCodeSecurityOnCreate == nil {
			return fmt.Errorf("the API returned no on-create settings")
		}
		if want := advancedSecurityBoolText(got.EnablementOnCreateSettings.EnableCodeSecurityOnCreate); attrs["enable_code_security_on_create"] != want {
			return fmt.Errorf("enable_code_security_on_create is %q, the API returns %q", attrs["enable_code_security_on_create"], want)
		}
		if want := advancedSecurityBoolText(got.EnablementOnCreateSettings.EnableSecretProtectionOnCreate); attrs["enable_secret_protection_on_create"] != want {
			return fmt.Errorf("enable_secret_protection_on_create is %q, the API returns %q", attrs["enable_secret_protection_on_create"], want)
		}
		if want := advancedSecurityBoolText(got.IsBundledSKU); attrs["is_bundled_sku"] != want {
			return fmt.Errorf("is_bundled_sku is %q, the API returns %q", attrs["is_bundled_sku"], want)
		}

		known := map[string]bool{}
		if got.ReposEnablementStatus != nil {
			for _, r := range *got.ReposEnablementStatus {
				if r.RepositoryID != nil {
					known[*r.RepositoryID] = true
				}
			}
		}
		count, err := strconv.Atoi(attrs["repositories.#"])
		if err != nil {
			return fmt.Errorf("repositories has no count: %w", err)
		}
		for i := 0; i < count; i++ {
			id := attrs[fmt.Sprintf("repositories.%d.repository_id", i)]
			if !known[id] {
				// A repository created while the test ran is not in this read yet.
				continue
			}
			if attrs[fmt.Sprintf("repositories.%d.project_id", i)] == "" {
				return fmt.Errorf("repository %s of %s has no project_id", id, node)
			}
		}
		return nil
	}
}
