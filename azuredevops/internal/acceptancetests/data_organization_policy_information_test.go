//go:build (all || data_organization_policy_information) && !exclude_data_organization_policy_information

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

const (
	organizationPolicyInformationEvidenceLabel = "acceptance-data-organization-policy-information"
	// organizationPolicyInformationKnownName is a policy the service describes.
	organizationPolicyInformationKnownName = "Policy.AllowAnonymousAccess"
)

// TestAccDataOrganizationPolicyInformation_read reads the description of a
// policy name and compares it with what the API returns. Only metadata is read:
// no policy value is touched.
func TestAccDataOrganizationPolicyInformation_read(t *testing.T) {
	node := "data.betterado_organization_policy_information.known"
	config := fmt.Sprintf(`data "betterado_organization_policy_information" "known" {
  policy_name = %q
}`, organizationPolicyInformationKnownName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "id", organizationPolicyInformationKnownName),
					resource.TestCheckResourceAttr(node, "name", organizationPolicyInformationKnownName),
					resource.TestCheckResourceAttr(node, "is_known", "true"),
					resource.TestCheckResourceAttrSet(node, "description"),
					resource.TestCheckResourceAttrSet(node, "more_info_link"),
					checkOrganizationPolicyInformationMatchesTheAPI(node, organizationPolicyInformationKnownName),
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

// TestAccDataOrganizationPolicyInformation_unknownName shows that a name the
// service does not describe is reported as not known, with no description.
func TestAccDataOrganizationPolicyInformation_unknownName(t *testing.T) {
	node := "data.betterado_organization_policy_information.unknown"
	config := `data "betterado_organization_policy_information" "unknown" {
  policy_name = "Policy.NoSuchPolicyForTheAcceptanceTest"
}`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "is_known", "false"),
					resource.TestCheckResourceAttr(node, "description", ""),
					resource.TestCheckResourceAttr(node, "more_info_link", ""),
				),
			},
		},
	})
}

func checkOrganizationPolicyInformationMatchesTheAPI(node, policyName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("build client: %w", err)
		}
		got, err := clients.OrgSettingsReadsClient.GetOrganizationPolicyInformation(context.Background(), policyName)
		if err != nil {
			return fmt.Errorf("reading the policy information of %q: %w", policyName, err)
		}
		_ = testutils.CaptureLiveEvidence(organizationPolicyInformationEvidenceLabel,
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")+"/_apis/OrganizationPolicy/PolicyInformation/"+policyName+"?api-version=7.1-preview.1", got)

		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		attrs := res.Primary.Attributes
		if attrs["description"] != got.Description || attrs["more_info_link"] != got.MoreInfoLink {
			return fmt.Errorf("%s carries a description and link that differ from what the API returns", node)
		}
		return nil
	}
}
