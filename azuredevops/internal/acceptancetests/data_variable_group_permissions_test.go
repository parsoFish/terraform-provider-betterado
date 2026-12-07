//go:build (all || data_variable_group_permissions) && !exclude_data_variable_group_permissions

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccVariableGroupPermissionsDataSource_basic(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	const tfNode = "data.betterado_variable_group_permissions.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkVariableGroupPermissionsCleared(variableGroupPermissionsAccNode, "View", "Use", "Owner"),
		Steps: []resource.TestStep{
			{
				Config: hclVariableGroupPermissionsDataSource(groupName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "permissions.View", "allow"),
					resource.TestCheckResourceAttr(tfNode, "permissions.Use", "deny"),
					resource.TestCheckResourceAttr(tfNode, "permissions.Owner", "notset"),
					resource.TestCheckResourceAttrSet(tfNode, "inherit_permissions"),
					resource.TestCheckResourceAttr(tfNode, "effective_permissions.View", "allow"),
					resource.TestCheckResourceAttr(tfNode, "effective_permissions.Use", "deny"),
					resource.TestCheckResourceAttrSet(tfNode, "inherited_permissions.%"),
					resource.TestCheckResourceAttrPair(tfNode, "id", variableGroupPermissionsAccNode, "id"),
				),
			},
		},
	})
}

// hclVariableGroupPermissionsDataSource sets two permissions for a new project group on the
// variable group of the shared fixture project and reads them back through the data source.
func hclVariableGroupPermissionsDataSource(groupName string) string {
	return fmt.Sprintf(`
%[1]s

data "betterado_variable_group_permissions" "test" {
  project_id        = data.betterado_project.fixture.id
  variable_group_id = betterado_variable_group.example.id
  principal         = betterado_group.principal.descriptor
  depends_on        = [betterado_variable_group_permissions.permissions]
}
`, hclVariableGroupPermissions(groupName, "", `View = "allow"`, `Use = "deny"`))
}
