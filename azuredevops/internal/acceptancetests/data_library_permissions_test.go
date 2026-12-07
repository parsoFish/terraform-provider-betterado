//go:build (all || data_library_permissions) && !exclude_data_library_permissions

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccLibraryPermissionsDataSource_basic(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	const tfNode = "data.betterado_library_permissions.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkLibraryPermissionsCleared(libraryPermissionsAccNode, "View", "Use", "Owner"),
		Steps: []resource.TestStep{
			{
				Config: hclLibraryPermissionsDataSource(groupName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "permissions.View", "allow"),
					resource.TestCheckResourceAttr(tfNode, "permissions.Use", "deny"),
					resource.TestCheckResourceAttr(tfNode, "permissions.Owner", "notset"),
					resource.TestCheckResourceAttrSet(tfNode, "inherit_permissions"),
					resource.TestCheckResourceAttr(tfNode, "effective_permissions.View", "allow"),
					resource.TestCheckResourceAttr(tfNode, "effective_permissions.Use", "deny"),
					resource.TestCheckResourceAttrSet(tfNode, "inherited_permissions.%"),
					resource.TestCheckResourceAttrPair(tfNode, "id", libraryPermissionsAccNode, "id"),
				),
			},
		},
	})
}

// hclLibraryPermissionsDataSource sets two permissions for a new project group on the
// library of the shared fixture project and reads them back through the data source.
func hclLibraryPermissionsDataSource(groupName string) string {
	return fmt.Sprintf(`
%[1]s

data "betterado_library_permissions" "test" {
  project_id = data.betterado_project.fixture.id
  principal  = betterado_group.principal.descriptor
  depends_on = [betterado_library_permissions.permissions]
}
`, hclLibraryPermissions(groupName, "", `View = "allow"`, `Use = "deny"`))
}
