//go:build (all || data_organization_policy) && !exclude_data_organization_policy

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const (
	organizationPolicyDataEvidenceLabel = "acceptance-data-organization-policy"
	// organizationPolicyDataPolicy is listed on the organization settings page of every
	// Azure DevOps Services organization the campaign tests against.
	organizationPolicyDataPolicy = "Policy.AllowAnonymousAccess"
)

// TestAccDataOrganizationPolicy_read reads one organization policy through the data
// source and compares it with what the service returns. It only reads.
func TestAccDataOrganizationPolicy_read(t *testing.T) {
	node := "data.betterado_organization_policy.test"
	config := fmt.Sprintf(`data "betterado_organization_policy" "test" {
  policy_name = %q
}
`, organizationPolicyDataPolicy)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "id", organizationPolicyDataPolicy),
					resource.TestCheckResourceAttr(node, "policy_name", organizationPolicyDataPolicy),
					resource.TestCheckResourceAttrSet(node, "value"),
					resource.TestCheckResourceAttrSet(node, "effective_value"),
					resource.TestCheckResourceAttrSet(node, "is_value_undefined"),
					resource.TestCheckResourceAttrSet(node, "description"),
					resource.TestCheckResourceAttrSet(node, "more_info_link"),
					organizationPolicyDataMatchesTheAPI(node),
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

func organizationPolicyDataMatchesTheAPI(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("build client: %w", err)
		}
		policy, err := clients.OrgPolicyValuesClient.GetPolicy(context.Background(), organizationPolicyDataPolicy)
		if err != nil {
			return fmt.Errorf("reading policy %s: %w", organizationPolicyDataPolicy, err)
		}
		info, err := clients.OrgPolicyValuesClient.GetPolicyInformation(context.Background(), organizationPolicyDataPolicy)
		if err != nil {
			return fmt.Errorf("reading the information of policy %s: %w", organizationPolicyDataPolicy, err)
		}
		_ = testutils.CaptureLiveEvidence(organizationPolicyDataEvidenceLabel,
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")+"/_apis/Contribution/HierarchyQuery?api-version=7.1-preview.1", policy)

		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		attrs := res.Primary.Attributes
		if got, want := attrs["value"], fmt.Sprintf("%t", policy.Value); got != want {
			return fmt.Errorf("%s value is %s, the service returns %s", node, got, want)
		}
		if got, want := attrs["effective_value"], fmt.Sprintf("%t", policy.EffectiveValue); got != want {
			return fmt.Errorf("%s effective_value is %s, the service returns %s", node, got, want)
		}
		if attrs["description"] != info.Description || info.Description == "" {
			return fmt.Errorf("%s description is %q, the service returns %q", node, attrs["description"], info.Description)
		}
		if attrs["more_info_link"] != info.MoreInfoLink {
			return fmt.Errorf("%s more_info_link is %q, the service returns %q", node, attrs["more_info_link"], info.MoreInfoLink)
		}
		return nil
	}
}

// TestAccDataOrganizationPolicy_unknownPolicyFails asserts that a name the settings
// page does not list is an error and not an empty result.
func TestAccDataOrganizationPolicy_unknownPolicyFails(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `data "betterado_organization_policy" "test" {
  policy_name = "Policy.NoSuchPolicyEver"
}
`,
				ExpectError: regexp.MustCompile(`not in the organisation's policy list`),
			},
		},
	})
}
