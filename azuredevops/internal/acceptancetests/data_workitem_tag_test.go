//go:build (all || data_workitem_tag) && !exclude_data_workitem_tag

package acceptancetests

import (
	"context"
	"fmt"
	"regexp"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// workItemTagDataAccHCL tags a work item, waits for the tag through the
// betterado_workitem_tag resource (which adopts it once the service shows it),
// then, when withData is set, reads the tag by name and by id.
func workItemTagDataAccHCL(tag string, withData bool) string {
	hcl := fmt.Sprintf(`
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
`, SharedFixtureProjectName, tag)
	if !withData {
		return hcl
	}
	return hcl + fmt.Sprintf(`
data "betterado_workitem_tag" "by_name" {
  project_id = data.betterado_project.project.id
  name       = betterado_workitem_tag.test.name
}

data "betterado_workitem_tag" "by_id" {
  project_id = data.betterado_project.project.id
  id         = betterado_workitem_tag.test.id
}
`)
}

// workItemTagDataAccListedSettled waits until the tag listing, which the data
// source reads, shows the tag of the resource under its id on many reads in a
// row. The listing is served by replicas that catch up one at a time, so a
// listing right after the tag was created, or one good read among them, can
// still lack it.
func workItemTagDataAccListedSettled(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		clients, err := witCatalogAccClient()
		if err != nil {
			return err
		}
		project, id := res.Primary.Attributes["project_id"], res.Primary.ID
		return retry.Until(context.Background(), retry.Options{
			What:     fmt.Sprintf("the listing of project %s to show tag %s", project, id),
			Timeout:  90 * time.Second,
			Interval: time.Second,
			Stable:   workItemTagDataAccStableReads,
		}, func(context.Context) (bool, error) {
			tags, listErr := witTagsListFromAPI(clients, project)
			if listErr != nil {
				return false, listErr
			}
			for _, apiTag := range *tags {
				if apiTag.Id != nil && apiTag.Id.String() == id {
					return true, nil
				}
			}
			return false, nil
		})
	}
}

// workItemTagDataAccStableReads is how many consecutive listings must show the tag.
const workItemTagDataAccStableReads = 15

// TestAccWorkItemTagDataSource_basic reads a tag definition by name and by id.
func TestAccWorkItemTagDataSource_basic(t *testing.T) {
	tag := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             workItemTagAccDestroyed,
		Steps: []resource.TestStep{
			// Step 1: the tag alone, until the listing settles on showing it.
			{
				Config: workItemTagDataAccHCL(tag, false),
				Check:  workItemTagDataAccListedSettled("betterado_workitem_tag.test"),
			},
			// Step 2: read it by name and by id.
			{
				Config: workItemTagDataAccHCL(tag, true),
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
