//go:build (all || data_release_definition_permissions) && !exclude_data_release_definition_permissions

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// Covers security-permissions-071: the data source reads what the resource wrote,
// every permission of the namespace, and the inheritance flag of the token.
func TestAccDataReleaseDefinitionPermissions_basic(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	node := releaseDefinitionPermissionsNode
	dataNode := "data.betterado_release_definition_permissions.permissions"

	config := hclReleaseDefinitionPermissionsAcl(fixture.ProjectID, testutils.GenerateResourceName(),
		map[string]string{"ViewReleases": "allow", "DeleteReleases": "deny"}, "") + fmt.Sprintf(`
data "betterado_release_definition_permissions" "permissions" {
  project_id            = %q
  principal             = betterado_release_definition_permissions.permissions.principal
  release_definition_id = betterado_release_definition_permissions.permissions.release_definition_id
}
`, fixture.ProjectID)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkReleaseDefinitionPermissionsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dataNode, "id", node, "id"),
					resource.TestCheckResourceAttrPair(dataNode, "inherit_permissions", node, "inherit_permissions"),
					resource.TestCheckResourceAttr(dataNode, "permissions.ViewReleases", "allow"),
					resource.TestCheckResourceAttr(dataNode, "permissions.DeleteReleases", "deny"),
					resource.TestCheckResourceAttr(dataNode, "permissions.CreateReleases", "notset"),
					resource.TestCheckResourceAttr(dataNode, "effective_permissions.ViewReleases", "allow"),
					resource.TestCheckResourceAttr(dataNode, "effective_permissions.DeleteReleases", "deny"),
					resource.TestCheckResourceAttrSet(dataNode, "inherited_permissions.ViewReleases"),
					resource.TestCheckResourceAttrSet(dataNode, "permissions.%"),
				),
			},
		},
	})
}
