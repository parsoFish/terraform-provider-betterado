//go:build (all || data_serviceendpoint_permissions) && !exclude_data_serviceendpoint_permissions

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccServiceEndpointPermissionsDataSource_basic(t *testing.T) {
	endpointName := testutils.GenerateResourceName()
	const tfNode = "data.betterado_serviceendpoint_permissions.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServiceEndpointPermissionsCleared(serviceendpointPermissionsAccNode, "Use", "Administer"),
		Steps: []resource.TestStep{
			{
				Config: hclServiceEndpointPermissionsDataSource(endpointName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "permissions.Use", "allow"),
					resource.TestCheckResourceAttr(tfNode, "permissions.Administer", "deny"),
					resource.TestCheckResourceAttr(tfNode, "permissions.Create", "notset"),
					resource.TestCheckResourceAttr(tfNode, "inherit_permissions", "true"),
					resource.TestCheckResourceAttr(tfNode, "effective_permissions.Use", "allow"),
					resource.TestCheckResourceAttr(tfNode, "effective_permissions.Administer", "deny"),
					resource.TestCheckResourceAttrSet(tfNode, "inherited_permissions.%"),
					resource.TestCheckResourceAttrPair(tfNode, "id", serviceendpointPermissionsAccNode, "id"),
				),
			},
		},
	})
}

// hclServiceEndpointPermissionsDataSource sets two permissions on a new service
// endpoint for the Readers group of the shared fixture project and reads them back
// through the data source.
func hclServiceEndpointPermissionsDataSource(endpointName string) string {
	return fmt.Sprintf(`
%s

data "betterado_serviceendpoint_permissions" "test" {
  project_id         = data.betterado_project.fixture.id
  serviceendpoint_id = betterado_serviceendpoint_dockerregistry.test.id
  principal          = data.betterado_group.readers.id
  depends_on         = [betterado_serviceendpoint_permissions.test]
}
`, hclServiceEndpointPermissionsEndpoint(endpointName, "", `Use        = "allow"`, `Administer = "deny"`))
}
