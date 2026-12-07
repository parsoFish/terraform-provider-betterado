//go:build (all || data_git_permissions) && !exclude_data_git_permissions

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccGitPermissionsDataSource_basic(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	const tfNode = "data.betterado_git_permissions.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclGitPermissionsDataSource(repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "permissions.CreateTag", "allow"),
					resource.TestCheckResourceAttr(tfNode, "permissions.ManageNote", "deny"),
					resource.TestCheckResourceAttr(tfNode, "permissions.ForcePush", "notset"),
					resource.TestCheckResourceAttr(tfNode, "inherit_permissions", "true"),
					resource.TestCheckResourceAttr(tfNode, "effective_permissions.CreateTag", "allow"),
					resource.TestCheckResourceAttr(tfNode, "effective_permissions.ManageNote", "deny"),
					resource.TestCheckResourceAttrSet(tfNode, "inherited_permissions.%"),
					resource.TestCheckResourceAttrPair(tfNode, "id", "betterado_git_permissions.test", "id"),
				),
			},
		},
	})
}

// hclGitPermissionsDataSource sets two permissions on a new repository for the Readers
// group of the shared fixture project and reads them back through the data source.
func hclGitPermissionsDataSource(repoName string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[1]q
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.fixture.id
  name       = %[2]q
  initialization {
    init_type = "Clean"
  }
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.fixture.id
  name       = "Readers"
}

resource "betterado_git_permissions" "test" {
  project_id    = data.betterado_project.fixture.id
  repository_id = betterado_git_repository.test.id
  principal     = data.betterado_group.readers.id
  permissions = {
    CreateTag  = "allow"
    ManageNote = "deny"
  }
}

data "betterado_git_permissions" "test" {
  project_id    = data.betterado_project.fixture.id
  repository_id = betterado_git_repository.test.id
  principal     = data.betterado_group.readers.id
  depends_on    = [betterado_git_permissions.test]
}
`, SharedFixtureProjectName, repoName)
}
