//go:build (all || data_oauth_app_registrations) && !exclude_data_oauth_app_registrations

package acceptancetests

import (
	"context"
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

const oauthAppRegistrationsListEvidenceLabel = "acceptance-data-oauth-app-registrations"

// TestAccDataOAuthAppRegistrations_list reads the OAuth application
// registrations of the organisation through the data source and compares them
// with what the API returns. The test never creates a registration (it mints a
// client secret and is a way into the organisation).
func TestAccDataOAuthAppRegistrations_list(t *testing.T) {
	node := "data.betterado_oauth_app_registrations.all"
	config := `data "betterado_oauth_app_registrations" "all" {}`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrSet(node, "registrations.#"),
					checkOAuthAppRegistrationsListMatchesTheAPI(node),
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

func checkOAuthAppRegistrationsListMatchesTheAPI(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("build client: %w", err)
		}
		found, err := clients.OrgSettingsReadsClient.ListOAuthAppRegistrations(context.Background())
		if err != nil {
			return fmt.Errorf("listing OAuth application registrations: %w", err)
		}
		_ = testutils.CaptureLiveEvidence(oauthAppRegistrationsListEvidenceLabel,
			strings.Replace(os.Getenv("AZDO_ORG_SERVICE_URL"), "https://dev.azure.com/", "https://vssps.dev.azure.com/", 1)+"/_apis/DelegatedAuth/Registration?api-version=7.1", found)

		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		attrs := res.Primary.Attributes
		if got := attrs["registrations.#"]; got != strconv.Itoa(len(found)) {
			return fmt.Errorf("%s lists %s registrations, the API returns %d", node, got, len(found))
		}
		if strings.TrimRight(attrs["id"], "/") != strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/") {
			return fmt.Errorf("%s has id %q, want the organisation URL", node, attrs["id"])
		}
		sort.SliceStable(found, func(i, j int) bool { return found[i].RegistrationID < found[j].RegistrationID })
		for i, want := range found {
			prefix := fmt.Sprintf("registrations.%d.", i)
			for name, value := range map[string]string{
				"registration_id":   want.RegistrationID,
				"registration_name": want.RegistrationName,
				"scopes":            want.Scopes,
				"client_type":       want.ClientType,
				"is_valid":          strconv.FormatBool(want.IsValid),
			} {
				if attrs[prefix+name] != value {
					return fmt.Errorf("%s %s%s is %q, the API returns %q", node, prefix, name, attrs[prefix+name], value)
				}
			}
			if attrs[prefix+"secret"] != "" {
				return fmt.Errorf("%s %ssecret must never be exposed", node, prefix)
			}
		}
		return nil
	}
}
