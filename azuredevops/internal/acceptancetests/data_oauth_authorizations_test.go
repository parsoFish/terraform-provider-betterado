//go:build (all || data_oauth_authorizations) && !exclude_data_oauth_authorizations

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const oauthAuthorizationsEvidenceLabel = "acceptance-data-oauth-authorizations"

// oauthAuthorizationsUnknownUser is a user id nobody holds: the service answers
// an empty list for it, which shows that user_id selects the user.
const oauthAuthorizationsUnknownUser = "00000000-0000-4000-8000-000000000f0d"

// TestAccDataOAuthAuthorizations_list reads the signed-in user's delegated
// OAuth authorizations (user_id unset) and those of a user id that nobody holds
// (user_id set), and compares both with what the API returns for the same user.
// The signed-in user may hold none: the test then asserts an empty list. Read
// only: no authorization is created or revoked, and no identifier or name of a
// person is asserted, only values read at run time.
func TestAccDataOAuthAuthorizations_list(t *testing.T) {
	config := fmt.Sprintf(`
data "betterado_oauth_authorizations" "me" {}

data "betterado_oauth_authorizations" "other" {
  user_id = %q
}
`, oauthAuthorizationsUnknownUser)
	me := "data.betterado_oauth_authorizations.me"
	other := "data.betterado_oauth_authorizations.other"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(me, "id"),
					resource.TestCheckResourceAttrSet(me, "user_id"),
					resource.TestCheckResourceAttrPair(me, "id", me, "user_id"),
					resource.TestCheckResourceAttrSet(me, "authorizations.#"),
					checkOAuthAuthorizationsMatchTheAPI(me),
					resource.TestCheckResourceAttr(other, "id", oauthAuthorizationsUnknownUser),
					resource.TestCheckResourceAttr(other, "user_id", oauthAuthorizationsUnknownUser),
					resource.TestCheckResourceAttr(other, "authorizations.#", "0"),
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

// checkOAuthAuthorizationsMatchTheAPI compares the data source with the list the
// API returns for the signed-in user and stores the API response as live evidence.
func checkOAuthAuthorizationsMatchTheAPI(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("build client: %w", err)
		}
		user, err := clients.OAuthAuthorizationsClient.CurrentUserID(context.Background())
		if err != nil {
			return fmt.Errorf("resolving the user: %w", err)
		}
		found, err := clients.OAuthAuthorizationsClient.ListAuthorizations(context.Background(), user)
		if err != nil {
			return fmt.Errorf("listing OAuth authorizations: %w", err)
		}
		_ = testutils.CaptureLiveEvidence(oauthAuthorizationsEvidenceLabel,
			"https://vssps.dev.azure.com/{organization}/_apis/DelegatedAuth/Authorizations/{userId}?api-version=7.1", found)

		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		attrs := res.Primary.Attributes
		if attrs["user_id"] != user.String() {
			return fmt.Errorf("%s reads the authorizations of a different user than the signed-in one", node)
		}
		if got := attrs["authorizations.#"]; got != strconv.Itoa(len(found)) {
			return fmt.Errorf("%s lists %s authorizations, the API returns %d", node, got, len(found))
		}
		want := map[string]bool{}
		for _, a := range found {
			if a.AuthorizationId != nil {
				want[a.AuthorizationId.String()] = true
			}
		}
		for i := range found {
			prefix := fmt.Sprintf("authorizations.%d.", i)
			id := attrs[prefix+"authorization_id"]
			if !want[id] {
				return fmt.Errorf("%s lists authorization %q the API does not return", node, id)
			}
			for _, field := range []string{"scopes", "registration_id", "valid_to"} {
				if attrs[prefix+field] == "" {
					return fmt.Errorf("%s authorization %q has no %s", node, id, field)
				}
			}
			if validTo := attrs[prefix+"valid_to"]; validTo != "" {
				if _, err := time.Parse(time.RFC3339, validTo); err != nil {
					return fmt.Errorf("%s authorization %q has valid_to %q, not an RFC 3339 timestamp", node, id, validTo)
				}
			}
		}
		return nil
	}
}
