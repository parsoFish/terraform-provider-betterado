//go:build (all || data_serviceendpoint_azure_service_bus) && !exclude_data_serviceendpoint_azure_service_bus

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccServiceEndpointAzureServiceBus_dataSource reads one endpoint through
// the data source by ID and by name, and asserts every attribute it exposes
// against the resource that created it.
func TestAccServiceEndpointAzureServiceBus_dataSource(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()
	description := testutils.GenerateResourceName()
	node := svcEpAzureServiceBusType + ".test"
	dsByID := "data." + svcEpAzureServiceBusType + ".by_id"
	dsByName := "data." + svcEpAzureServiceBusType + ".by_name"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpAzureServiceBusType),
		Steps: []resource.TestStep{
			{
				Config: hclDataSvcEndpointAzureServiceBus(serviceEndpointName, description),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(dsByID, "description", description),
					resource.TestCheckResourceAttr(dsByID, "queue_name", "dataqueue"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "None"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "description", description),
					resource.TestCheckResourceAttr(dsByName, "queue_name", "dataqueue"),
					resource.TestCheckResourceAttr(dsByName, "authorization.scheme", "None"),
				),
			},
		},
	})
}

func hclDataSvcEndpointAzureServiceBus(serviceEndpointName, description string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[3]q
}

resource "betterado_serviceendpoint_azure_service_bus" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = %[2]q
  connection_string     = "connectionstring"
  queue_name            = "dataqueue"
}

data "betterado_serviceendpoint_azure_service_bus" "by_id" {
  project_id          = data.betterado_project.test.id
  service_endpoint_id = betterado_serviceendpoint_azure_service_bus.test.id
}

data "betterado_serviceendpoint_azure_service_bus" "by_name" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = betterado_serviceendpoint_azure_service_bus.test.service_endpoint_name
}
`, serviceEndpointName, description, SharedFixtureProjectName)
}
