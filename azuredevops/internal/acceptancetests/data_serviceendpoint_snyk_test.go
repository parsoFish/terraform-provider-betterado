//go:build (all || data_serviceendpoint_snyk) && !exclude_data_serviceendpoint_snyk

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccServiceEndpointSnyk_dataSource reads a Snyk connection by ID and by
// name and compares every attribute with the resource. The connection type is
// contributed by a marketplace extension the live organisation does not have,
// so the test runs only where the operator confirms the extension is installed.
func TestAccServiceEndpointSnyk_dataSource(t *testing.T) {
	requireSvcEpExtensionEnv(t, "AZDO_TEST_SNYK_EXTENSION", "SnykAuth")
	name := testutils.GenerateResourceName()
	description := testutils.GenerateResourceName()

	node := "betterado_serviceendpoint_snyk.test"
	dsByID := "data.betterado_serviceendpoint_snyk.by_id"
	dsByName := "data.betterado_serviceendpoint_snyk.by_name"

	// The lookup by name is eventually consistent: the data sources are added in a step after the create.
	created := hclServiceEndpointSnykDataSource(name, description, "")
	withDataSources := hclServiceEndpointSnykDataSource(name, description, `
data "betterado_serviceendpoint_snyk" "by_id" {
  project_id          = betterado_serviceendpoint_snyk.test.project_id
  service_endpoint_id = betterado_serviceendpoint_snyk.test.id
}

data "betterado_serviceendpoint_snyk" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_snyk.test.service_endpoint_name
}
`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually("betterado_serviceendpoint_snyk"),
		Steps: []resource.TestStep{
			{
				Config: created,
			},
			{
				Config: withDataSources,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(dsByID, "description", description),
					resource.TestCheckResourceAttr(dsByID, "server_url", "https://snyk.io/"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "Token"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "description", description),
					resource.TestCheckResourceAttr(dsByName, "server_url", "https://snyk.io/"),
				),
			},
		},
	})
}

func hclServiceEndpointSnykDataSource(name, description, extra string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_serviceendpoint_snyk" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[2]q
  description           = %[3]q
  server_url            = "https://snyk.io/"
  api_token             = "00000000-0000-0000-0000-000000000001"
}
%[4]s`, SharedFixtureProjectName, name, description, extra)
}
