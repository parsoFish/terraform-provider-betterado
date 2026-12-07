//go:build (all || data_build_folder_permissions) && !exclude_data_build_folder_permissions

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccBuildFolderPermissionsDataSource_basic(t *testing.T) {
	folder := `\` + testutils.GenerateResourceName()
	const tfNode = "data.betterado_build_folder_permissions.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclBuildFolderPermissionsDataSource(folder),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "permissions.ViewBuilds", "allow"),
					resource.TestCheckResourceAttr(tfNode, "permissions.QueueBuilds", "deny"),
					resource.TestCheckResourceAttr(tfNode, "permissions.DeleteBuilds", "notset"),
					resource.TestCheckResourceAttr(tfNode, "inherit_permissions", "true"),
					resource.TestCheckResourceAttr(tfNode, "effective_permissions.ViewBuilds", "allow"),
					resource.TestCheckResourceAttr(tfNode, "effective_permissions.QueueBuilds", "deny"),
					resource.TestCheckResourceAttrSet(tfNode, "inherited_permissions.%"),
					resource.TestCheckResourceAttrPair(tfNode, "id", "betterado_build_folder_permissions.test", "id"),
				),
			},
		},
	})
}

// hclBuildFolderPermissionsDataSource sets two permissions on a new build folder for the
// Readers group of the shared fixture project and reads them back through the data source.
func hclBuildFolderPermissionsDataSource(folder string) string {
	return fmt.Sprintf(`
%[1]s

resource "betterado_build_folder_permissions" "test" {
  project_id = data.betterado_project.fixture.id
  path       = betterado_build_folder.test.path
  principal  = data.betterado_group.readers.id
  permissions = {
    ViewBuilds  = "allow"
    QueueBuilds = "deny"
  }
}

data "betterado_build_folder_permissions" "test" {
  project_id = data.betterado_project.fixture.id
  path       = betterado_build_folder.test.path
  principal  = data.betterado_group.readers.id
  depends_on = [betterado_build_folder_permissions.test]
}
`, hclBuildFolderPermissionsFixture(folder))
}
