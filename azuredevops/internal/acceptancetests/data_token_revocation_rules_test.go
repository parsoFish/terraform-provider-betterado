//go:build (all || data_token_revocation_rules) && !exclude_data_token_revocation_rules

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

const tokenRevocationRulesEvidenceLabel = "acceptance-data-token-revocation-rules"

// TestAccDataTokenRevocationRules_list reads the revocation rules of the
// organisation through the data source and compares them with what the API
// returns. The test organisation holds no rule, so the test asserts an empty
// list; a rule is never created because it would revoke live tokens.
func TestAccDataTokenRevocationRules_list(t *testing.T) {
	node := "data.betterado_token_revocation_rules.all"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `data "betterado_token_revocation_rules" "all" {}`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrSet(node, "rules.#"),
					checkTokenRevocationRulesMatchTheAPI(node),
				),
			},
			{
				Config:             `data "betterado_token_revocation_rules" "all" {}`,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func checkTokenRevocationRulesMatchTheAPI(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("build client: %w", err)
		}
		found, err := clients.TokenRevocationRulesClient.ListRevocationRules(context.Background())
		if err != nil {
			return fmt.Errorf("listing token revocation rules: %w", err)
		}
		_ = testutils.CaptureLiveEvidence(tokenRevocationRulesEvidenceLabel,
			strings.Replace(os.Getenv("AZDO_ORG_SERVICE_URL"), "https://dev.azure.com/", "https://vssps.dev.azure.com/", 1)+"/_apis/TokenRevocation/Rules?api-version=7.1-preview.1", found)

		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		attrs := res.Primary.Attributes
		if got := attrs["rules.#"]; got != strconv.Itoa(len(found)) {
			return fmt.Errorf("%s lists %s rules, the API returns %d", node, got, len(found))
		}
		if attrs["id"] != os.Getenv("AZDO_ORG_SERVICE_URL") && attrs["id"] != strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/") {
			return fmt.Errorf("%s has id %q, want the organisation URL", node, attrs["id"])
		}
		want := map[string]string{}
		for _, r := range found {
			want[r.ID] = r.Scopes
		}
		for i := 0; i < len(found); i++ {
			id := attrs[fmt.Sprintf("rules.%d.id", i)]
			if scopes, ok := want[id]; !ok || attrs[fmt.Sprintf("rules.%d.scopes", i)] != scopes {
				return fmt.Errorf("%s lists rule %q the API does not return with those scopes", node, id)
			}
		}
		return nil
	}
}
