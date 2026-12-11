//go:build (all || resource_release_folder) && !exclude_resource_release_folder

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccReleaseFolder_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfNode := "betterado_release_folder.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkReleaseFolderDestroyed,
		Steps: []resource.TestStep{
			// Step 1: create + assert read-back
			{
				Config: hclReleaseFolderBasic(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "description", "Acceptance test folder"),
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrSet(tfNode, "created_by"),
					resource.TestMatchResourceAttr(tfNode, "created_on", releaseFolderTimestampPattern),
				),
			},
			// Step 2: idempotency — no perpetual diff
			{
				Config:             hclReleaseFolderBasic(name),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclReleaseFolderBasic(name string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name               = "%[1]s"
  visibility         = "private"
  version_control    = "Git"
  work_item_template = "Agile"
}

resource "betterado_release_folder" "test" {
  project_id  = betterado_project.test.id
  path        = "\\AccTest-%[1]s"
  description = "Acceptance test folder"
}
`, name)
}

func checkReleaseFolderDestroyed(s *terraform.State) error {
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_release_folder" {
			continue
		}
		path := res.Primary.ID
		projectID := res.Primary.Attributes["project_id"]
		// The project is released to the standing pool, not deleted: look the
		// folder up by exact path and wait for the service to stop answering it.
		err := testutils.EventuallyGone(func() error {
			exists, err := releaseFolderAccExists(projectID, path)
			if err != nil {
				return fmt.Errorf("looking up release folder %q: %w", path, err)
			}
			if exists {
				return fmt.Errorf("release folder %q still exists after destroy", path)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}
