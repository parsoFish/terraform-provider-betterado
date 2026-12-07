//go:build (all || resource_build_folder) && !exclude_resource_build_folder

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccBuildFolder_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	path := `\test folder ` + name

	tfNode := "betterado_build_folder.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildFolderFrameworkDestroyed(),
		Steps: []resource.TestStep{
			{
				Config: buildFolderBasic(path, "Acceptance Test Folder"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "project_id"),
					resource.TestCheckResourceAttr(tfNode, "path", path),
					resource.TestCheckResourceAttr(tfNode, "description", "Acceptance Test Folder"),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateIdFunc: importBuildFolderID("betterado_build_folder.test"),
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccBuildFolder_update(t *testing.T) {
	name := testutils.GenerateResourceName()
	path := `\test folder ` + name
	updatedPath := path + ` update`

	tfNode := "betterado_build_folder.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildFolderFrameworkDestroyed(),
		Steps: []resource.TestStep{
			{
				Config: buildFolderBasic(path, "Acceptance Test Folder"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "path", path),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateIdFunc: importBuildFolderID("betterado_build_folder.test"),
				ImportStateVerify: true,
			},
			{
				Config: buildFolderBasic(updatedPath, "Acceptance Test Folder"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "path", updatedPath),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateIdFunc: importBuildFolderID("betterado_build_folder.test"),
				ImportStateVerify: true,
			},
			{
				Config: buildFolderBasic(path, "Acceptance Test Folder"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "path", path),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateIdFunc: importBuildFolderID("betterado_build_folder.test"),
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccBuildFolder_requiresImportErrorStep(t *testing.T) {
	name := testutils.GenerateResourceName()
	path := `\test folder ` + name

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildFolderFrameworkDestroyed(),
		Steps: []resource.TestStep{
			{
				Config: buildFolderBasic(path, "Acceptance Test Folder"),
			},
			{
				ResourceName:      "betterado_build_folder.test",
				ImportState:       true,
				ImportStateIdFunc: importBuildFolderID("betterado_build_folder.test"),
				ImportStateVerify: true,
			},
			{
				Config:      buildFolderRequiresImport(path, "Acceptance Test Folder"),
				ExpectError: buildFolderRequiresImportError(),
			},
		},
	})
}

// buildFolderRequiresImportError matches the service's refusal to create a folder
// that already exists, which the resource returns as its create error. Terraform
// wraps the message at a fixed width, so the words are separated by any whitespace.
func buildFolderRequiresImportError() *regexp.Regexp {
	return regexp.MustCompile(`(?s)Folder .+ already\s+exists\s+for\s+project`)
}

func importBuildFolderID(resName string) func(state *terraform.State) (string, error) {
	return func(state *terraform.State) (string, error) {
		res := state.RootModule().Resources[resName]
		projectID := res.Primary.Attributes["project_id"]
		path := res.Primary.Attributes["path"]
		return fmt.Sprintf("%s/%s", projectID, path), nil
	}
}

func buildFolderBasic(path, description string) string {
	return buildFolderStandingProject + fmt.Sprintf(`
resource "betterado_build_folder" "test" {
  project_id  = data.betterado_project.project.id
  path        = %[1]q
  description = %[2]q
}
`, path, description)
}

func buildFolderRequiresImport(path, description string) string {
	basicConfig := buildFolderBasic(path, description)
	return fmt.Sprintf(`


%s

resource "betterado_build_folder" "import" {
  project_id  = betterado_build_folder.test.project_id
  path        = betterado_build_folder.test.path
  description = betterado_build_folder.test.description
}
`, basicConfig)
}
