//go:build (all || data_build_folder) && !exclude_data_build_folder

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccDataBuildFolder_basic creates a build folder with a non-default description
// in the shared fixture project and reads it back through data.betterado_build_folder.
func TestAccDataBuildFolder_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfResNode := "betterado_build_folder.test"
	tfDataNode := "data.betterado_build_folder.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildFolderFrameworkDestroyed(),
		Steps: []resource.TestStep{
			{
				Config: hclDataBuildFolderBasic(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfDataNode, "description", "Data source acceptance folder"),
					resource.TestCheckResourceAttrPair(tfDataNode, "id", tfResNode, "id"),
					resource.TestCheckResourceAttrPair(tfDataNode, "path", tfResNode, "path"),
					resource.TestCheckResourceAttrPair(tfDataNode, "created_by.display_name", tfResNode, "created_by.display_name"),
					resource.TestCheckResourceAttrPair(tfDataNode, "created_by.id", tfResNode, "created_by.id"),
					resource.TestCheckResourceAttrPair(tfDataNode, "created_on", tfResNode, "created_on"),
					resource.TestCheckResourceAttrPair(tfDataNode, "last_changed_by.display_name", tfResNode, "last_changed_by.display_name"),
					resource.TestCheckResourceAttrPair(tfDataNode, "last_changed_date", tfResNode, "last_changed_date"),
					resource.TestCheckResourceAttrSet(tfDataNode, "created_on"),
					resource.TestCheckResourceAttrSet(tfDataNode, "last_changed_date"),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclDataBuildFolderBasic(name),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclDataBuildFolderBasic(name string) string {
	return buildFolderStandingProject + fmt.Sprintf(`
resource "betterado_build_folder" "test" {
  project_id  = data.betterado_project.project.id
  path        = "\\DataBuildFolder-%[1]s"
  description = "Data source acceptance folder"
}

data "betterado_build_folder" "test" {
  project_id = betterado_build_folder.test.project_id
  path       = betterado_build_folder.test.path
}
`, name)
}
