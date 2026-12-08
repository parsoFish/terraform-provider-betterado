//go:build (all || resource_organization_policy) && !exclude_resource_organization_policy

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
	// organizationPolicyWriteEnv opts the test in and names the policy it flips. Every
	// organization policy governs how people or tokens get into the organization, so
	// the campaign never sets this variable and the test is skipped without it.
	organizationPolicyWriteEnv         = "AZDO_TEST_ORG_WRITE_POLICY"
	organizationPolicyResourceEvidence = "acceptance-resource-organization-policy"
)

func organizationPolicyResourceConfig(policyName string, value bool) string {
	return fmt.Sprintf(`resource "betterado_organization_policy" "test" {
  policy_name = %q
  value       = %t
}
`, policyName, value)
}

// TestAccOrganizationPolicy_basic sets the policy named by AZDO_TEST_ORG_WRITE_POLICY to
// the opposite of its current value, reads it back, sets it to the value it had, imports it
// and, on destroy, checks the value is the one it had before the test. A cleanup writes the
// original value back even when a step fails, and reads it back.
func TestAccOrganizationPolicy_basic(t *testing.T) {
	testutils.SkipHeldBack(t, "betterado_organization_policy")
	policyName := os.Getenv(organizationPolicyWriteEnv)
	if policyName == "" {
		t.Skipf("Skip test: %s not set (it names the organization policy this test may flip and restore)", organizationPolicyWriteEnv)
	}
	testutils.PreCheck(t, nil)

	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("build client: %v", err)
	}
	before, err := clients.OrgPolicyValuesClient.GetPolicy(clients.Ctx, policyName)
	if err != nil {
		t.Fatalf("reading policy %s before the test: %v", policyName, err)
	}
	prior := before.Value
	t.Cleanup(func() { organizationPolicyRestore(t, policyName, prior) })

	node := "betterado_organization_policy.test"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy: func(*terraform.State) error {
			return testutils.EventuallyGone(func() error {
				policy, err := clients.OrgPolicyValuesClient.GetPolicy(clients.Ctx, policyName)
				if err != nil {
					return err
				}
				if policy.Value != prior {
					return fmt.Errorf("policy %s is %t after destroy, it was %t before the test", policyName, policy.Value, prior)
				}
				return nil
			})
		},
		Steps: []resource.TestStep{
			{
				Config: organizationPolicyResourceConfig(policyName, !prior),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "id", policyName),
					resource.TestCheckResourceAttr(node, "policy_name", policyName),
					resource.TestCheckResourceAttr(node, "value", fmt.Sprintf("%t", !prior)),
					resource.TestCheckResourceAttrSet(node, "effective_value"),
					resource.TestCheckResourceAttrSet(node, "description"),
					resource.TestCheckResourceAttrSet(node, "more_info_link"),
					organizationPolicyHasValue(policyName, !prior),
				),
			},
			{
				Config:             organizationPolicyResourceConfig(policyName, !prior),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: organizationPolicyResourceConfig(policyName, prior),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "value", fmt.Sprintf("%t", prior)),
					organizationPolicyHasValue(policyName, prior),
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

// organizationPolicyHasValue reads the policy from the service and compares it, and
// captures the response once as live evidence.
func organizationPolicyHasValue(policyName string, want bool) resource.TestCheckFunc {
	return func(*terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("build client: %w", err)
		}
		policy, err := clients.OrgPolicyValuesClient.GetPolicy(clients.Ctx, policyName)
		if err != nil {
			return fmt.Errorf("reading policy %s: %w", policyName, err)
		}
		_ = testutils.CaptureLiveEvidence(organizationPolicyResourceEvidence,
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")+"/_apis/Contribution/HierarchyQuery?api-version=7.1-preview.1", policy)
		if policy.Value != want {
			return fmt.Errorf("policy %s is %t on the service, want %t", policyName, policy.Value, want)
		}
		return nil
	}
}

// organizationPolicyRestore writes the original value back and reads it back.
func organizationPolicyRestore(t *testing.T, policyName string, value bool) {
	t.Helper()
	clients, err := getDirectClient()
	if err != nil {
		t.Errorf("restoring policy %s: %v", policyName, err)
		return
	}
	if err := clients.OrgPolicyValuesClient.SetPolicy(clients.Ctx, policyName, value); err != nil {
		t.Errorf("restoring policy %s to %t: %v", policyName, value, err)
		return
	}
	err = testutils.EventuallyGone(func() error {
		policy, err := clients.OrgPolicyValuesClient.GetPolicy(clients.Ctx, policyName)
		if err != nil {
			return err
		}
		if policy.Value != value {
			return fmt.Errorf("policy %s reads %t, want %t", policyName, policy.Value, value)
		}
		return nil
	})
	if err != nil {
		t.Errorf("restored policy %s did not read back: %v", policyName, err)
	}
}
