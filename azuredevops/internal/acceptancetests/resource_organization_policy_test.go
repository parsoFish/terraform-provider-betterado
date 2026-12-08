//go:build (all || resource_organization_policy) && !exclude_resource_organization_policy

package acceptancetests

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

const (
	// organizationPolicyAcceptanceName is the one policy this test writes. It was
	// chosen because it only decides whether a person who already reached the
	// organisation's sign-in and has no access is offered a request-access button:
	// it cannot lock out a user, cut a token, change who can sign in or see a
	// project, or touch billing or audit. The test refuses to run when the
	// service's own description of the policy says otherwise (see
	// organizationPolicyAcceptanceDescriptionGuard).
	organizationPolicyAcceptanceName   = "Policy.AllowRequestAccessToken"
	organizationPolicyResourceEvidence = "acceptance-resource-organization-policy"
)

// organizationPolicyLedgerRecord is what the test notes before it writes: the
// value to put back. A run that dies before it restores leaves this behind and
// the next run restores it first.
type organizationPolicyLedgerRecord struct {
	Policy string `json:"policy"`
	Value  bool   `json:"value"`
}

func organizationPolicyResourceConfig(policyName string, value bool) string {
	return fmt.Sprintf(`resource "betterado_organization_policy" "test" {
  policy_name = %q
  value       = %t
}
`, policyName, value)
}

// organizationPolicyAcceptanceDescriptionGuard returns a reason to skip when the
// service describes the policy as something other than the request-access
// setting, so a renamed or repurposed policy is never written.
func organizationPolicyAcceptanceDescriptionGuard(description string) string {
	lower := strings.ToLower(description)
	if !strings.Contains(lower, "request access") {
		return fmt.Sprintf("the service describes %s as %q, not as the request-access setting", organizationPolicyAcceptanceName, description)
	}
	return ""
}

// TestAccOrganizationPolicy_basic adopts the request-access policy at the value
// it has (a write that changes nothing), re-plans, changes it to the opposite
// value, imports it and destroys it. Destroy must write the recorded value back,
// and CheckDestroy reads the value from the service to prove it did: the value
// is the opposite of the recorded one when destroy starts. A ledger file written
// before the first write, and a cleanup, put the value back if a step fails or
// the process dies; a re-run restores a leftover first.
func TestAccOrganizationPolicy_basic(t *testing.T) {
	testutils.SkipHeldBack(t, "betterado_organization_policy")
	testutils.PreCheck(t, nil)
	policyName := organizationPolicyAcceptanceName

	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("build client: %v", err)
	}
	ledger, err := testutils.NewRestoreLedger("organization-policy-" + policyName)
	if err != nil {
		t.Fatalf("restore ledger: %v", err)
	}
	organizationPolicyHealLeftover(t, clients, ledger)

	before, err := clients.OrgPolicyValuesClient.GetPolicy(clients.Ctx, policyName)
	if err != nil {
		t.Skipf("Skip test: policy %s cannot be read in this organization: %v", policyName, err)
	}
	info, err := clients.OrgPolicyValuesClient.GetPolicyInformation(clients.Ctx, policyName)
	if err != nil {
		t.Fatalf("reading the description of %s: %v", policyName, err)
	}
	if reason := organizationPolicyAcceptanceDescriptionGuard(info.Description); reason != "" {
		t.Skipf("Skip test: %s", reason)
	}
	if before.IsValueUndefined {
		t.Logf("policy %s has no value of its own: it carries the explicit value %t after this test", policyName, before.Value)
	}
	prior := before.Value
	if err := ledger.Record(organizationPolicyLedgerRecord{Policy: policyName, Value: prior}); err != nil {
		t.Fatalf("noting the value to restore: %v", err)
	}
	t.Cleanup(func() {
		if err := organizationPolicyRestore(clients, policyName, prior); err != nil {
			t.Errorf("restoring policy %s to %t: %v (the ledger keeps the value, a re-run restores it)", policyName, prior, err)
			return
		}
		if err := ledger.Clear(); err != nil {
			t.Errorf("clearing the restore ledger: %v", err)
		}
	})

	node := "betterado_organization_policy.test"
	// Serial on purpose: the policy is organisation-wide.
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
				// Adopt: the planned value is the one the policy has, so nothing changes.
				Config: organizationPolicyResourceConfig(policyName, prior),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "id", policyName),
					resource.TestCheckResourceAttr(node, "policy_name", policyName),
					resource.TestCheckResourceAttr(node, "value", fmt.Sprintf("%t", prior)),
					resource.TestCheckResourceAttrSet(node, "effective_value"),
					resource.TestCheckResourceAttrSet(node, "description"),
					resource.TestCheckResourceAttrSet(node, "more_info_link"),
					organizationPolicyHasValue(policyName, prior),
				),
			},
			{
				Config:             organizationPolicyResourceConfig(policyName, prior),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// Update: the only step that changes the organisation.
				Config: organizationPolicyResourceConfig(policyName, !prior),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "value", fmt.Sprintf("%t", !prior)),
					organizationPolicyHasValue(policyName, !prior),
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

// organizationPolicyHealLeftover restores a value a dead earlier run noted and
// never put back, then clears the note.
func organizationPolicyHealLeftover(t *testing.T, clients *client.AggregatedClient, ledger *testutils.RestoreLedger) {
	t.Helper()
	var left organizationPolicyLedgerRecord
	pending, err := ledger.Pending(&left)
	if err != nil {
		t.Fatalf("%v", err)
	}
	if !pending {
		return
	}
	if left.Policy != organizationPolicyAcceptanceName {
		t.Fatalf("the restore ledger names policy %q, this test manages %q: check the ledger directory %s", left.Policy, organizationPolicyAcceptanceName, testutils.LedgerDir())
	}
	t.Logf("a previous run died with policy %s changed: restoring it to %t first", left.Policy, left.Value)
	if err := organizationPolicyRestore(clients, left.Policy, left.Value); err != nil {
		t.Fatalf("restoring the value a previous run left: %v", err)
	}
	if err := ledger.Clear(); err != nil {
		t.Fatalf("clearing the restore ledger: %v", err)
	}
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

// organizationPolicyRestore writes the value and reads it back, waiting for the
// service to catch up.
func organizationPolicyRestore(clients *client.AggregatedClient, policyName string, value bool) error {
	if clients == nil {
		return errors.New("no client")
	}
	if err := clients.OrgPolicyValuesClient.SetPolicy(clients.Ctx, policyName, value); err != nil {
		return err
	}
	return testutils.EventuallyGone(func() error {
		policy, err := clients.OrgPolicyValuesClient.GetPolicy(clients.Ctx, policyName)
		if err != nil {
			return err
		}
		if policy.Value != value {
			return fmt.Errorf("policy %s reads %t, want %t", policyName, policy.Value, value)
		}
		return nil
	})
}
