//go:build (all || data_tenant_policy_information) && !exclude_data_tenant_policy_information

package acceptancetests

import (
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/orgsettingsreads"
)

const (
	tenantPolicyInformationEvidenceLabel = "acceptance-data-tenant-policy-information"
	// tenantPolicyInformationNameVariable names a tenant policy of an
	// Entra-connected organisation; the default is the policy the sibling
	// tenant policy resource documents.
	tenantPolicyInformationNameVariable = "AZDO_TEST_TENANT_POLICY_NAME"
	tenantPolicyInformationDefaultName  = "Policy.AllowOrgAccessOutsideTenant"
)

func tenantPolicyInformationName() string {
	if name := os.Getenv(tenantPolicyInformationNameVariable); name != "" {
		return name
	}
	return tenantPolicyInformationDefaultName
}

// TestAccDataTenantPolicyInformation_read reads the description of a tenant
// policy and compares it with what the API returns. The service holds tenant
// policies only for an organisation connected to a Microsoft Entra tenant; on
// any other organisation it answers 400 "does not exist" for every name and the
// test skips.
func TestAccDataTenantPolicyInformation_read(t *testing.T) {
	testutils.SkipHeldBack(t, "betterado_tenant_policy_information")
	name := tenantPolicyInformationName()
	node := "data.betterado_tenant_policy_information.known"
	config := fmt.Sprintf(`data "betterado_tenant_policy_information" "known" {
  policy_name = %q
}`, name)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() {
			testutils.PreCheck(t, nil)
			clients, err := getDirectClient()
			if err != nil {
				t.Fatalf("build client: %v", err)
			}
			if _, err := clients.OrgSettingsReadsClient.GetTenantPolicyInformation(clients.Ctx, name); err != nil {
				if orgsettingsreads.HasStatus(err, http.StatusBadRequest) {
					t.Skipf("the organization has no tenant policy %q (it is not connected to an Entra tenant, or %s names another policy): %v", name, tenantPolicyInformationNameVariable, err)
				}
				t.Fatalf("reading the tenant policy information of %q: %v", name, err)
			}
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "id", name),
					resource.TestCheckResourceAttrSet(node, "name"),
					resource.TestCheckResourceAttr(node, "is_known", "true"),
					resource.TestCheckResourceAttrSet(node, "description"),
					checkTenantPolicyInformationMatchesTheAPI(node, name),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccDataTenantPolicyInformation_unknownName shows that a name the service
// does not know fails the read with the service's answer. It holds on an
// organisation with a tenant and on one without.
func TestAccDataTenantPolicyInformation_unknownName(t *testing.T) {
	testutils.SkipHeldBack(t, "betterado_tenant_policy_information")
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `data "betterado_tenant_policy_information" "unknown" {
  policy_name = "Policy.NoSuchTenantPolicyForTheAcceptanceTest"
}`,
				ExpectError: regexp.MustCompile(`(?s)Error reading the tenant policy information.*does not ex`),
			},
		},
	})
}

func checkTenantPolicyInformationMatchesTheAPI(node, policyName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("build client: %w", err)
		}
		got, err := clients.OrgSettingsReadsClient.GetTenantPolicyInformation(clients.Ctx, policyName)
		if err != nil {
			return fmt.Errorf("reading the tenant policy information of %q: %w", policyName, err)
		}
		_ = testutils.CaptureLiveEvidence(tenantPolicyInformationEvidenceLabel,
			strings.Replace(os.Getenv("AZDO_ORG_SERVICE_URL"), "https://dev.azure.com/", "https://vssps.dev.azure.com/", 1)+"/_apis/TenantPolicy/PolicyInformation/"+policyName+"?api-version=7.1-preview.1", got)

		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		attrs := res.Primary.Attributes
		if attrs["description"] != got.Description || attrs["more_info_link"] != got.MoreInfoLink || attrs["name"] != got.Name {
			return fmt.Errorf("%s carries a name, description and link that differ from what the API returns", node)
		}
		return nil
	}
}
