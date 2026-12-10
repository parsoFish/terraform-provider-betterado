//go:build (all || data_oauth_whitelist_entries) && !exclude_data_oauth_whitelist_entries

package acceptancetests

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const oauthWhitelistEntriesEvidenceLabel = "acceptance-data-oauth-whitelist-entries"

// TestAccDataOAuthWhitelistEntries_list reads the OAuth whitelist through the
// data source and compares it with what the API returns. The read is free; the
// whitelist is never written (an entry changes who can get into the organisation).
func TestAccDataOAuthWhitelistEntries_list(t *testing.T) {
	node := "data.betterado_oauth_whitelist_entries.all"
	config := `data "betterado_oauth_whitelist_entries" "all" {}`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrSet(node, "entries.#"),
					checkOAuthWhitelistEntriesMatchTheAPI(node),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

func checkOAuthWhitelistEntriesMatchTheAPI(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("build client: %w", err)
		}
		listed, err := clients.OAuthWhitelistClient.ListEntries(context.Background())
		if err != nil {
			return fmt.Errorf("listing the OAuth whitelist: %w", err)
		}
		if listed == nil {
			return fmt.Errorf("the whitelist read answered nothing")
		}
		_ = testutils.CaptureLiveEvidence(oauthWhitelistEntriesEvidenceLabel,
			strings.Replace(os.Getenv("AZDO_ORG_SERVICE_URL"), "https://dev.azure.com/", "https://vssps.dev.azure.com/", 1)+"/_apis/OAuthWhitelist/OAuthWhitelistEntries?api-version=7.1-preview.1", listed)

		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		attrs := res.Primary.Attributes
		want := make([]string, 0, len(*listed))
		for _, entry := range *listed {
			text, err := json.Marshal(map[string]interface{}(entry))
			if err != nil {
				return fmt.Errorf("encoding a listed entry: %w", err)
			}
			want = append(want, string(text))
		}
		sort.Strings(want)
		if got := attrs["entries.#"]; got != strconv.Itoa(len(want)) {
			return fmt.Errorf("%s lists %s entries, the API returns %d", node, got, len(want))
		}
		for i, text := range want {
			if got := attrs[fmt.Sprintf("entries.%d", i)]; got != text {
				return fmt.Errorf("%s entries.%d is %q, the API returns %q", node, i, got, text)
			}
		}
		return nil
	}
}
