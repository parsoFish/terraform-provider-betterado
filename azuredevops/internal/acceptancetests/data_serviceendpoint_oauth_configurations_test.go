//go:build (all || data_serviceendpoint_oauth_configurations) && !exclude_data_serviceendpoint_oauth_configurations

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const svcEpOAuthConfigurationsEvidenceLabel = "acceptance-data-serviceendpoint-oauth-configurations"

// TestAccDataServiceEndpointOAuthConfigurations_list lists the OAuth
// configurations of the organisation through the data source, unfiltered and
// with both filters, and compares each list with what the API returns. The
// organisation may hold none: the test then asserts an empty list and that the
// filters are accepted.
func TestAccDataServiceEndpointOAuthConfigurations_list(t *testing.T) {
	all := "data.betterado_serviceendpoint_oauth_configurations.all"
	filtered := "data.betterado_serviceendpoint_oauth_configurations.filtered"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_serviceendpoint_oauth_configurations" "all" {}

data "betterado_serviceendpoint_oauth_configurations" "filtered" {
  endpoint_type = "github"
  action_filter = "use"
}
`,
				Check: resource.ComposeTestCheckFunc(
					checkSvcEpOAuthConfigurationsMatchTheAPI(all, "", ""),
					checkSvcEpOAuthConfigurationsMatchTheAPI(filtered, "github", "use"),
				),
			},
		},
	})
}

// checkSvcEpOAuthConfigurationsMatchTheAPI compares the data source with the
// list the API returns for the same filters and stores the API response as
// live evidence.
func checkSvcEpOAuthConfigurationsMatchTheAPI(node, endpointType, actionFilter string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("build client: %w", err)
		}
		found, err := clients.OAuthConfigurationListClient.ListOAuthConfigurations(context.Background(), endpointType, actionFilter)
		if err != nil {
			return fmt.Errorf("listing OAuth configurations: %w", err)
		}
		_ = testutils.CaptureLiveEvidence(svcEpOAuthConfigurationsEvidenceLabel,
			os.Getenv("AZDO_ORG_SERVICE_URL")+"/_apis/serviceendpoint/oauthconfiguration?api-version=7.1-preview.1", found)

		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		attrs := res.Primary.Attributes
		if got := attrs["configurations.#"]; got != strconv.Itoa(len(found)) {
			return fmt.Errorf("%s lists %s configurations, the API returns %d", node, got, len(found))
		}
		want := map[string]string{}
		for _, c := range found {
			if c.Id != nil && c.Name != nil {
				want[c.Id.String()] = *c.Name
			}
		}
		for i := 0; i < len(found); i++ {
			id := attrs[fmt.Sprintf("configurations.%d.id", i)]
			if name, ok := want[id]; !ok || attrs[fmt.Sprintf("configurations.%d.name", i)] != name {
				return fmt.Errorf("%s lists configuration %q the API does not return with that name", node, id)
			}
		}
		return nil
	}
}
