//go:build (all || data_workitem_tag) && !exclude_data_workitem_tag

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// workItemTagDataAccHCL tags a work item, waits for the tag through the
// betterado_workitem_tag resource (which adopts it once the service shows it),
// then reads the tag by name and by id.
func workItemTagDataAccHCL(tag string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = "%[1]s"
}

resource "betterado_workitem" "test" {
  project_id = data.betterado_project.project.id
  title      = "%[2]s"
  type       = "Task"
  tags       = ["%[2]s"]
}

resource "betterado_workitem_tag" "test" {
  project_id = data.betterado_project.project.id
  name       = "%[2]s"

  depends_on = [betterado_workitem.test]
}

data "betterado_workitem_tag" "by_name" {
  project_id = data.betterado_project.project.id
  name       = betterado_workitem_tag.test.name
}

data "betterado_workitem_tag" "by_id" {
  project_id = data.betterado_project.project.id
  id         = betterado_workitem_tag.test.id
}
`, SharedFixtureProjectName, tag)
}

// TestAccWorkItemTagDataSource_basic reads a tag definition by name and by id.
func TestAccWorkItemTagDataSource_basic(t *testing.T) {
	tag := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             workItemTagAccDestroyed,
		Steps: []resource.TestStep{
			{
				Config: workItemTagDataAccHCL(tag),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.betterado_workitem_tag.by_name", "name", tag),
					resource.TestCheckResourceAttrPair("data.betterado_workitem_tag.by_name", "id", "betterado_workitem_tag.test", "id"),
					resource.TestCheckResourceAttrSet("data.betterado_workitem_tag.by_name", "last_updated"),
					resource.TestCheckResourceAttr("data.betterado_workitem_tag.by_id", "name", tag),
					resource.TestCheckResourceAttrPair("data.betterado_workitem_tag.by_id", "id", "betterado_workitem_tag.test", "id"),
					resource.TestCheckResourceAttrPair("data.betterado_workitem_tag.by_id", "project_id", "data.betterado_project.project", "id"),
				),
			},
		},
	})
}

// TestAccWorkItemTagDataSource_notFound: a tag that does not exist is an error, not an empty result.
func TestAccWorkItemTagDataSource_notFound(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_project" "project" {
  name = "%s"
}

data "betterado_workitem_tag" "missing" {
  project_id = data.betterado_project.project.id
  name       = "%s"
}
`, SharedFixtureProjectName, testutils.GenerateResourceName()),
				ExpectError: regexp.MustCompile(`Work item tag not found`),
			},
		},
	})
}
