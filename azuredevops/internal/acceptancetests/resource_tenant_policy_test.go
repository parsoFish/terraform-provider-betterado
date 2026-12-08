//go:build (all || resource_tenant_policy) && !exclude_resource_tenant_policy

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

const (
	// tenantPolicyWriteEnv opts the test in and names the tenant policy it flips. Tenant
	// policies govern how people get into every organization of the Entra tenant and need a
	// tenant administrator, so the campaign never sets this variable and the test is
	// skipped without it.
	tenantPolicyWriteEnv         = "AZDO_TEST_ORG_WRITE_TENANT_POLICY"
	tenantPolicyResourceEvidence = "acceptance-resource-tenant-policy"
)

func tenantPolicyResourceConfig(policyName string, value bool) string {
	return fmt.Sprintf(`resource "betterado_tenant_policy" "test" {
  policy_name = %q
  value       = %t
}
`, policyName, value)
}

// TestAccTenantPolicy_basic sets the tenant policy named by AZDO_TEST_ORG_WRITE_TENANT_POLICY to
// the opposite of its current value, reads it back, sets it to the value it had, imports it
// and, on destroy, checks the value is the one it had before the test. A cleanup writes the
// original value back even when a step fails, and reads it back. A policy that has no value
// cannot be unset, so the test skips for it instead of leaving one behind.
func TestAccTenantPolicy_basic(t *testing.T) {
	testutils.SkipHeldBack(t, "betterado_tenant_policy")
	policyName := os.Getenv(tenantPolicyWriteEnv)
	if policyName == "" {
		t.Skipf("Skip test: %s not set (it names the tenant policy this test may flip and restore)", tenantPolicyWriteEnv)
	}
	testutils.PreCheck(t, nil)

	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("build client: %v", err)
	}
	before, err := clients.TenantPolicyValuesClient.GetPolicy(clients.Ctx, policyName)
	if err != nil {
		t.Fatalf("reading tenant policy %s before the test: %v", policyName, err)
	}
	if before == nil {
		t.Skipf("Skip test: tenant policy %s has no value, and a tenant policy cannot be unset to restore it", policyName)
	}
	prior := before.Value
	t.Cleanup(func() { tenantPolicyRestore(t, policyName, prior) })

	node := "betterado_tenant_policy.test"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy: func(*terraform.State) error {
			return testutils.EventuallyGone(func() error {
				return tenantPolicyHasValueNow(policyName, prior)
			})
		},
		Steps: []resource.TestStep{
			{
				Config: tenantPolicyResourceConfig(policyName, !prior),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "id", policyName),
					resource.TestCheckResourceAttr(node, "policy_name", policyName),
					resource.TestCheckResourceAttr(node, "value", fmt.Sprintf("%t", !prior)),
					tenantPolicyHasValue(policyName, !prior),
				),
			},
			{
				Config:             tenantPolicyResourceConfig(policyName, !prior),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: tenantPolicyResourceConfig(policyName, prior),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "value", fmt.Sprintf("%t", prior)),
					tenantPolicyHasValue(policyName, prior),
				),
			},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateId:     policyName,
				ImportStateVerify: true,
			},
		},
	})
}

// tenantPolicyHasValueNow reads the policy from the service and compares it.
func tenantPolicyHasValueNow(policyName string, want bool) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("build client: %w", err)
	}
	policy, err := clients.TenantPolicyValuesClient.GetPolicy(clients.Ctx, policyName)
	if err != nil {
		return fmt.Errorf("reading tenant policy %s: %w", policyName, err)
	}
	if policy == nil {
		return fmt.Errorf("tenant policy %s has no value, want %t", policyName, want)
	}
	if policy.Value != want {
		return fmt.Errorf("tenant policy %s is %t on the service, want %t", policyName, policy.Value, want)
	}
	return nil
}

// tenantPolicyHasValue checks the service holds the value and captures the response once as live evidence.
func tenantPolicyHasValue(policyName string, want bool) resource.TestCheckFunc {
	return func(*terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("build client: %w", err)
		}
		policy, err := clients.TenantPolicyValuesClient.GetPolicy(clients.Ctx, policyName)
		if err != nil {
			return fmt.Errorf("reading tenant policy %s: %w", policyName, err)
		}
		_ = testutils.CaptureLiveEvidence(tenantPolicyResourceEvidence,
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")+"/_apis/TenantPolicy/Policies/"+policyName, policy)
		return tenantPolicyHasValueNow(policyName, want)
	}
}

// tenantPolicyRestore writes the original value back and reads it back.
func tenantPolicyRestore(t *testing.T, policyName string, value bool) {
	t.Helper()
	clients, err := getDirectClient()
	if err != nil {
		t.Errorf("restoring tenant policy %s: %v", policyName, err)
		return
	}
	if err := clients.TenantPolicyValuesClient.SetPolicy(clients.Ctx, policyName, value); err != nil {
		t.Errorf("restoring tenant policy %s to %t: %v", policyName, value, err)
		return
	}
	if err := testutils.EventuallyGone(func() error { return tenantPolicyHasValueNow(policyName, value) }); err != nil {
		t.Errorf("restored tenant policy %s did not read back: %v", policyName, err)
	}
}
