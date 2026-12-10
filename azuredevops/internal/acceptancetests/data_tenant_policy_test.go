//go:build (all || data_tenant_policy) && !exclude_data_tenant_policy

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
	tenantPolicyDataEvidenceLabel = "acceptance-data-tenant-policy"
	// tenantPolicyDataPolicy is a tenant policy name the service documents. The test only
	// reads it: an organization that is not backed by an Entra tenant answers null.
	tenantPolicyDataPolicy = "Policy.AllowOrgAccessOutsideTenant"
)

// TestAccDataTenantPolicy_read reads one tenant policy through the data source and
// compares it with what the service returns when the test runs. It only reads.
func TestAccDataTenantPolicy_read(t *testing.T) {
	node := "data.betterado_tenant_policy.test"
	config := fmt.Sprintf(`data "betterado_tenant_policy" "test" {
  policy_name = %q
}
`, tenantPolicyDataPolicy)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "id", tenantPolicyDataPolicy),
					resource.TestCheckResourceAttr(node, "policy_name", tenantPolicyDataPolicy),
					resource.TestCheckResourceAttrSet(node, "is_set"),
					tenantPolicyDataMatchesTheAPI(node),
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

func tenantPolicyDataMatchesTheAPI(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("build client: %w", err)
		}
		policy, err := clients.TenantPolicyValuesClient.GetPolicy(context.Background(), tenantPolicyDataPolicy)
		if err != nil {
			return fmt.Errorf("reading tenant policy %s: %w", tenantPolicyDataPolicy, err)
		}
		_ = testutils.CaptureLiveEvidence(tenantPolicyDataEvidenceLabel,
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")+"/_apis/TenantPolicy/Policies/"+tenantPolicyDataPolicy, policy)

		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		attrs := res.Primary.Attributes
		if got, want := attrs["is_set"], fmt.Sprintf("%t", policy != nil); got != want {
			return fmt.Errorf("%s is_set is %s, the service says %s", node, got, want)
		}
		if policy == nil {
			if v, present := attrs["value"]; present && v != "" {
				return fmt.Errorf("%s value is %q for a policy with no value", node, v)
			}
			return nil
		}
		if got, want := attrs["value"], fmt.Sprintf("%t", policy.Value); got != want {
			return fmt.Errorf("%s value is %s, the service returns %s", node, got, want)
		}
		return nil
	}
}
