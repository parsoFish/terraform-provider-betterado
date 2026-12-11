//go:build (all || data_release_work_items) && !exclude_data_release_work_items

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccDataReleaseWorkItems_Basic reads the work items of a release created through the SDK (Terraform
// cannot create one). The release has no build artifact, so the service links no work item to it: the
// test proves the route answers for the release and that the data source reports the empty list the
// service returns, then proves a second read with every optional argument set answers too.
func TestAccDataReleaseWorkItems_Basic(t *testing.T) {
	fixture := releaseInstanceFixture(t)
	tfDataNode := "data.betterado_release_work_items.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataReleaseWorkItems(fixture),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfDataNode, "release_id", fmt.Sprint(fixture.ReleaseID)),
					resource.TestCheckResourceAttrSet(tfDataNode, "id"),
					resource.TestCheckResourceAttr(tfDataNode, "work_items.#", "0"),
				),
			},
			// Idempotency.
			{
				Config:             hclDataReleaseWorkItems(fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Every optional argument set.
			{
				Config: hclDataReleaseWorkItemsWithOptions(fixture),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfDataNode, "top", "5"),
					resource.TestCheckResourceAttr(tfDataNode, "work_items.#", "0"),
				),
			},
		},
	})
}

func hclDataReleaseWorkItems(fixture releaseInstanceFixtureResult) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %q
}

data "betterado_release_work_items" "test" {
  project_id = data.betterado_project.project.id
  release_id = %d
}
`, SharedFixtureProjectName, fixture.ReleaseID)
}

func hclDataReleaseWorkItemsWithOptions(fixture releaseInstanceFixtureResult) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %q
}

data "betterado_release_work_items" "test" {
  project_id      = data.betterado_project.project.id
  release_id      = %d
  base_release_id = %d
  top             = 5
  artifact_alias  = "_build"
}
`, SharedFixtureProjectName, fixture.ReleaseID, fixture.BaseReleaseID)
}
