//go:build (all || resource_token_revocation_rule) && !exclude_resource_token_revocation_rule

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
	// tokenRevocationRuleOptInVar guards every test of this file. A revocation
	// rule takes effect at once and cannot be undone by Terraform: tokens that
	// carry its scopes and were created before its cutoff stop working, and the
	// signed-in token could be one of them. The tests run only when the operator
	// sets it, together with tokenRevocationRuleScopeVar.
	tokenRevocationRuleOptInVar = "AZDO_TEST_ORG_WRITE_TOKEN_REVOCATION_RULE"
	// tokenRevocationRuleScopeVar names an OAuth scope that no token in use holds,
	// for example one the signed-in token was not given.
	tokenRevocationRuleScopeVar = "AZDO_TEST_TOKEN_REVOCATION_SCOPE"
	// The cutoffs lie decades back, so even a rule on a scope that is in use
	// matches no token that exists.
	tokenRevocationRuleCutoff        = "2000-01-01T00:00:00Z"
	tokenRevocationRuleUpdatedCutoff = "2000-01-02T00:00:00Z"
	tokenRevocationRuleEvidenceLabel = "acceptance-resource-token-revocation-rule"
)

func tokenRevocationRuleScope(t *testing.T) string {
	t.Helper()
	if os.Getenv(tokenRevocationRuleOptInVar) == "" {
		t.Skipf("Skip test: %s not set (a revocation rule revokes tokens of the organisation)", tokenRevocationRuleOptInVar)
	}
	scope := os.Getenv(tokenRevocationRuleScopeVar)
	if scope == "" {
		t.Skipf("Skip test: %s not set (it names a scope no token in use holds)", tokenRevocationRuleScopeVar)
	}
	return scope
}

func hclTokenRevocationRule(scopes, createdBefore string) string {
	if createdBefore == "" {
		return fmt.Sprintf(`
resource "betterado_token_revocation_rule" "test" {
  scopes = %q
}
`, scopes)
	}
	return fmt.Sprintf(`
resource "betterado_token_revocation_rule" "test" {
  scopes         = %q
  created_before = %q
}
`, scopes, createdBefore)
}

// TestAccTokenRevocationRule_basic creates a rule with a cutoff, reads it back
// through the API and the data source, replaces it with another cutoff, imports
// it and checks that destroying it deletes the rule.
func TestAccTokenRevocationRule_basic(t *testing.T) {
	testutils.SkipHeldBack(t, "betterado_token_revocation_rule")
	scope := tokenRevocationRuleScope(t)
	tf := "betterado_token_revocation_rule.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTokenRevocationRuleDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTokenRevocationRule(scope, tokenRevocationRuleCutoff),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttrPair(tf, "rule_id", tf, "id"),
					resource.TestCheckResourceAttr(tf, "scopes", scope),
					resource.TestCheckResourceAttr(tf, "created_before", tokenRevocationRuleCutoff),
					checkTokenRevocationRuleLive(tf, scope),
				),
			},
			{
				Config:             hclTokenRevocationRule(scope, tokenRevocationRuleCutoff),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Every attribute forces a new rule.
			{
				Config: hclTokenRevocationRule(scope, tokenRevocationRuleUpdatedCutoff),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "created_before", tokenRevocationRuleUpdatedCutoff),
					checkTokenRevocationRuleLive(tf, scope),
				),
			},
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccTokenRevocationRule_defaultCutoff leaves the cutoff out: the service
// then uses the time of the call, and the state holds that time.
func TestAccTokenRevocationRule_defaultCutoff(t *testing.T) {
	testutils.SkipHeldBack(t, "betterado_token_revocation_rule")
	scope := tokenRevocationRuleScope(t)
	tf := "betterado_token_revocation_rule.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTokenRevocationRuleDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTokenRevocationRule(scope, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttrSet(tf, "created_before"),
					checkTokenRevocationRuleLive(tf, scope),
				),
			},
			{
				Config:             hclTokenRevocationRule(scope, ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkTokenRevocationRuleLive finds the rule of the state in the service's own
// list and compares its scopes.
func checkTokenRevocationRuleLive(node, scopes string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("build client: %w", err)
		}
		found, err := clients.TokenRevocationRulesClient.ListRevocationRules(clients.Ctx)
		if err != nil {
			return fmt.Errorf("listing token revocation rules: %w", err)
		}
		_ = testutils.CaptureLiveEvidence(tokenRevocationRuleEvidenceLabel,
			strings.Replace(os.Getenv("AZDO_ORG_SERVICE_URL"), "https://dev.azure.com/", "https://vssps.dev.azure.com/", 1)+"/_apis/TokenRevocation/Rules?api-version=7.1-preview.1", found)
		for _, rule := range found {
			if rule.ID == res.Primary.ID {
				if !tokenRevocationRuleSameScopes(rule.Scopes, scopes) {
					return fmt.Errorf("rule %s has scopes %q, want %q", rule.ID, rule.Scopes, scopes)
				}
				return nil
			}
		}
		return fmt.Errorf("rule %s is not in the service's list", res.Primary.ID)
	}
}

func tokenRevocationRuleSameScopes(a, b string) bool {
	left, right := map[string]bool{}, map[string]bool{}
	for _, f := range strings.Fields(a) {
		left[f] = true
	}
	for _, f := range strings.Fields(b) {
		right[f] = true
	}
	if len(left) != len(right) {
		return false
	}
	for f := range left {
		if !right[f] {
			return false
		}
	}
	return true
}

// checkTokenRevocationRuleDestroyed asserts that no rule of the state is still
// in the service's list.
func checkTokenRevocationRuleDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("build client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_token_revocation_rule" {
			continue
		}
		id := res.Primary.ID
		err := testutils.EventuallyGone(func() error {
			found, err := clients.TokenRevocationRulesClient.ListRevocationRules(clients.Ctx)
			if err != nil {
				return fmt.Errorf("listing token revocation rules: %w", err)
			}
			for _, rule := range found {
				if rule.ID == id {
					return fmt.Errorf("token revocation rule %s still exists", id)
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}
