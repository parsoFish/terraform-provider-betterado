//go:build (all || data_serviceendpoint_npm) && !exclude_data_serviceendpoint_npm

package acceptancetests

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccServiceEndpointNpm_dataSource reads an npm endpoint through the data source by ID and by
// name. The name lookup reads in a step after the create: the service's name index lags a write.
func TestAccServiceEndpointNpm_dataSource(t *testing.T) {
	name := testutils.GenerateResourceName()
	node := serviceEndpointNpmResourceType + ".test"
	dsByID := "data." + serviceEndpointNpmResourceType + ".by_id"
	dsByName := "data." + serviceEndpointNpmResourceType + ".by_name"

	create := hclSvcEndpointNpmResource(name, "data source description", "https://data.url.com/", `access_token = "not-a-real-token"`)
	read := create + `
data "betterado_serviceendpoint_npm" "by_id" {
  project_id          = betterado_serviceendpoint_npm.test.project_id
  service_endpoint_id = betterado_serviceendpoint_npm.test.id
}

data "betterado_serviceendpoint_npm" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_npm.test.service_endpoint_name
}
`
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(serviceEndpointNpmResourceType),
		Steps: []resource.TestStep{
			{Config: create},
			{
				Config: read,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(dsByID, "description", "data source description"),
					resource.TestCheckResourceAttr(dsByID, "url", "https://data.url.com/"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "Token"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "description", "data source description"),
					resource.TestCheckResourceAttr(dsByName, "url", "https://data.url.com/"),
					resource.TestCheckResourceAttr(dsByName, "authorization.scheme", "Token"),
				),
			},
		},
	})
}
