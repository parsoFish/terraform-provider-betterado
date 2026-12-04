//go:build (all || data_serviceendpoint_externaltfs) && !exclude_data_serviceendpoint_externaltfs

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccServiceEndpointExternalTFS_dataSource reads an External TFS endpoint
// by ID and by name.
func TestAccServiceEndpointExternalTFS_dataSource(t *testing.T) {
	name := testutils.GenerateResourceName()

	resourceNode := svcEpExternalTFSNode
	dsByID := "data." + svcEpExternalTFSType + ".by_id"
	dsByName := "data." + svcEpExternalTFSType + ".by_name"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpExternalTFSType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointExternalTFSDataSource(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", resourceNode, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(dsByID, "connection_url", "https://ds.example.com/tfs"),
					resource.TestCheckResourceAttr(dsByID, "description", "data source description"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "UsernamePassword"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", resourceNode, "id"),
					resource.TestCheckResourceAttr(dsByName, "connection_url", "https://ds.example.com/tfs"),
					resource.TestCheckResourceAttr(dsByName, "description", "data source description"),
					resource.TestCheckResourceAttr(dsByName, "authorization.scheme", "UsernamePassword"),
				),
			},
		},
	})
}

func hclSvcEndpointExternalTFSDataSource(name string) string {
	return hclSvcEndpointExternalTFSBasicAuth(name, "https://ds.example.com/tfs", "ds-user", "ds-password", "data source description") +
		fmt.Sprintf(`
data %[1]q "by_id" {
  project_id          = %[1]s.serviceendpoint.project_id
  service_endpoint_id = %[1]s.serviceendpoint.id
}

data %[1]q "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = %[1]s.serviceendpoint.service_endpoint_name
}
`, svcEpExternalTFSType)
}
