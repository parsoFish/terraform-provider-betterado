//go:build (all || resource_oauth_whitelist_entry) && !exclude_resource_oauth_whitelist_entry

package acceptancetests

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/oauthwhitelist"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

const (
	// oauthWhitelistEntryWriteOptIn lets the write test run. Whitelisting an OAuth
	// application changes who can get into the organization.
	oauthWhitelistEntryWriteOptIn = "AZDO_TEST_ORG_WRITE_OAUTH_WHITELIST"
	// oauthWhitelistEntryJSONEnv holds the entry to whitelist: its fields have never
	// been seen on the live service, so the operator supplies a shape known to be accepted.
	oauthWhitelistEntryJSONEnv = "AZDO_TEST_OAUTH_WHITELIST_ENTRY"
)

func oauthWhitelistEntryLiveClient(t *testing.T) oauthwhitelist.Client {
	t.Helper()
	testutils.PreCheck(t, nil)
	agg, err := client.GetAzdoClient(azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
	if err != nil {
		t.Fatalf("building the client: %v", err)
	}
	return agg.OAuthWhitelistClient
}

// oauthWhitelistEntryListed reports whether the live whitelist holds an entry with
// every field of want.
func oauthWhitelistEntryListed(t *testing.T, want oauthwhitelist.Entry) (bool, error) {
	listed, err := oauthWhitelistEntryLiveClient(t).ListEntries(context.Background())
	if err != nil {
		return false, err
	}
	for _, e := range *listed {
		matches := true
		for k, v := range want {
			if fmt.Sprint(e[k]) != fmt.Sprint(v) {
				matches = false
				break
			}
		}
		if matches {
			return true, nil
		}
	}
	return false, nil
}

// TestAccOAuthWhitelistEntry_listReadable reads the organization's OAuth
// whitelist through the provider's own client. It writes nothing.
func TestAccOAuthWhitelistEntry_listReadable(t *testing.T) {
	testutils.SkipHeldBack(t, "betterado_oauth_whitelist_entry")
	c := oauthWhitelistEntryLiveClient(t)
	listed, err := c.ListEntries(context.Background())
	if err != nil {
		t.Fatalf("listing the OAuth whitelist: %v", err)
	}
	if listed == nil {
		t.Fatal("the list is nil: an empty whitelist is an empty list")
	}
	_ = testutils.CaptureLiveEvidence("acceptance-resource-oauth-whitelist-entry", "GET vssps _apis/OAuthWhitelist/OAuthWhitelistEntries",
		map[string]interface{}{"count": len(*listed)})
}

// TestAccOAuthWhitelistEntry_complete adds an entry to the whitelist and removes
// it. It skips unless AZDO_TEST_ORG_WRITE_OAUTH_WHITELIST and
// AZDO_TEST_OAUTH_WHITELIST_ENTRY (the entry, as a JSON object) are set.
func TestAccOAuthWhitelistEntry_complete(t *testing.T) {
	testutils.SkipHeldBack(t, "betterado_oauth_whitelist_entry")
	if os.Getenv(oauthWhitelistEntryWriteOptIn) == "" {
		t.Skipf("%s not set: whitelisting an OAuth application changes who can get into the organization", oauthWhitelistEntryWriteOptIn)
	}
	raw := os.Getenv(oauthWhitelistEntryJSONEnv)
	if raw == "" {
		t.Skipf("%s not set: the whitelist entry's fields are not known and the operator supplies them", oauthWhitelistEntryJSONEnv)
	}
	var want oauthwhitelist.Entry
	if err := json.Unmarshal([]byte(raw), &want); err != nil {
		t.Fatalf("%s is not a JSON object: %v", oauthWhitelistEntryJSONEnv, err)
	}
	tf := "betterado_oauth_whitelist_entry.test"
	config := fmt.Sprintf(`
resource "betterado_oauth_whitelist_entry" "test" {
  entry = jsonencode(jsondecode(%q))
}
`, raw)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy: func(_ *terraform.State) error {
			return testutils.EventuallyGone(func() error {
				listed, err := oauthWhitelistEntryListed(t, want)
				if err != nil {
					return err
				}
				if listed {
					return fmt.Errorf("the whitelist entry is still listed after destroy")
				}
				return nil
			})
		},
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttrSet(tf, "entry"),
					resource.TestCheckResourceAttrSet(tf, "server_entry"),
					func(*terraform.State) error {
						listed, err := oauthWhitelistEntryListed(t, want)
						if err != nil {
							return err
						}
						if !listed {
							return fmt.Errorf("the whitelist entry is not in the live list")
						}
						return nil
					},
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					return s.RootModule().Resources[tf].Primary.Attributes["entry"], nil
				},
			},
		},
	})
}
