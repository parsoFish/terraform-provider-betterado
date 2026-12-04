//go:build (all || data_serviceendpoint_servicefabric) && !exclude_data_serviceendpoint_servicefabric

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccServiceEndpointServiceFabric_dataSource reads a Service Fabric endpoint by ID and by name.
func TestAccServiceEndpointServiceFabric_dataSource(t *testing.T) {
	name := testutils.GenerateResourceName()
	dsByID := "data." + svcEpServiceFabricType + ".by_id"
	dsByName := "data." + svcEpServiceFabricType + ".by_name"

	config := hclSvcEpServiceFabric(name, "data source description", "tcp://data.example.com:19000",
		hclSvcEpServiceFabricAAD("CommonName", "", "cluster.example.com", "data-user")) + fmt.Sprintf(`
data %[1]q "by_id" {
  project_id          = %[2]s.test.project_id
  service_endpoint_id = %[2]s.test.id
}

data %[1]q "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = %[2]s.test.service_endpoint_name
}
`, svcEpServiceFabricType, svcEpServiceFabricType)

	checks := func(ds string) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttrPair(ds, "service_endpoint_id", svcEpServiceFabricNode, "id"),
			resource.TestCheckResourceAttr(ds, "service_endpoint_name", name),
			resource.TestCheckResourceAttr(ds, "description", "data source description"),
			resource.TestCheckResourceAttr(ds, "cluster_endpoint", "tcp://data.example.com:19000"),
			resource.TestCheckResourceAttr(ds, "authorization.scheme", "UsernamePassword"),
			resource.TestCheckResourceAttr(ds, "server_certificate_lookup", "CommonName"),
			resource.TestCheckResourceAttr(ds, "server_certificate_common_name", "cluster.example.com"),
			resource.TestCheckResourceAttr(ds, "username", "data-user"),
		)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpServiceFabricType),
		Steps: []resource.TestStep{
			{Config: config, Check: resource.ComposeTestCheckFunc(checks(dsByID), checks(dsByName))},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}
