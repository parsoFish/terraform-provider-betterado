//go:build (all || data_organization_policies) && !exclude_data_organization_policies

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	adoorganizationpolicy "github.com/microsoft/azure-devops-go-api/azuredevops/v7/organizationpolicy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const organizationPoliciesEvidenceLabel = "acceptance-data-organization-policies"

// organizationPoliciesAcceptanceNames are policies an MSA-backed organisation serves.
var organizationPoliciesAcceptanceNames = []string{
	"Policy.AllowAnonymousAccess",
	"Policy.DisallowOAuthAuthentication",
	"Policy.DisallowSecureShell",
	"Policy.LogAuditEvents",
}

// TestAccDataOrganizationPolicies_read reads four policies in one go and
// compares every one with a direct read of the API. The read is free; no policy
// is written (a policy governs how people or tokens get in).
func TestAccDataOrganizationPolicies_read(t *testing.T) {
	node := "data.betterado_organization_policies.test"
	config := `
data "betterado_organization_policies" "test" {
  policy_names = [
    "Policy.LogAuditEvents",
    "Policy.DisallowSecureShell",
    "Policy.DisallowOAuthAuthentication",
    "Policy.AllowAnonymousAccess",
  ]
}
`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttr(node, "policy_names.#", strconv.Itoa(len(organizationPoliciesAcceptanceNames))),
					resource.TestCheckResourceAttr(node, "policies.#", strconv.Itoa(len(organizationPoliciesAcceptanceNames))),
					resource.TestCheckResourceAttr(node, "policies.0.name", "Policy.AllowAnonymousAccess"),
					resource.TestCheckResourceAttr(node, "policies.3.name", "Policy.LogAuditEvents"),
					resource.TestCheckResourceAttrSet(node, "policies.0.value"),
					resource.TestCheckResourceAttrSet(node, "policies.0.effective_value"),
					resource.TestCheckResourceAttrSet(node, "policies.0.is_value_undefined"),
					checkOrganizationPoliciesMatchTheAPI(node),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

func checkOrganizationPoliciesMatchTheAPI(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("build client: %w", err)
		}
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		attrs := res.Primary.Attributes
		for i, name := range organizationPoliciesAcceptanceNames {
			policy, err := clients.OrganizationPolicyClient.GetPolicy(context.Background(), adoorganizationpolicy.GetPolicyArgs{PolicyName: &name})
			if err != nil {
				return fmt.Errorf("reading policy %s: %w", name, err)
			}
			if i == 0 {
				_ = testutils.CaptureLiveEvidence(organizationPoliciesEvidenceLabel,
					os.Getenv("AZDO_ORG_SERVICE_URL")+"/_apis/OrganizationPolicy/Policies/"+name+"?defaultValue=false&api-version=7.1-preview.1", policy)
			}
			prefix := fmt.Sprintf("policies.%d.", i)
			if got := attrs[prefix+"name"]; got != name {
				return fmt.Errorf("%s%s is %q, want %q (ordered by name)", prefix, "name", got, name)
			}
			if err := organizationPoliciesCheckField(attrs, prefix+"value", policy.Value); err != nil {
				return err
			}
			if err := organizationPoliciesCheckField(attrs, prefix+"effective_value", policy.EffectiveValue); err != nil {
				return err
			}
			undefined := policy.IsValueUndefined != nil && *policy.IsValueUndefined
			if got := attrs[prefix+"is_value_undefined"]; got != strconv.FormatBool(undefined) {
				return fmt.Errorf("%sis_value_undefined is %q, the API returns %t", prefix, got, undefined)
			}
		}
		return nil
	}
}

func organizationPoliciesCheckField(attrs map[string]string, key string, want *adoorganizationpolicy.PolicyValue) error {
	text := ""
	if want != nil {
		text = string(*want)
	}
	if got := attrs[key]; got != text {
		return fmt.Errorf("%s is %q, the API returns %q", key, got, text)
	}
	return nil
}
