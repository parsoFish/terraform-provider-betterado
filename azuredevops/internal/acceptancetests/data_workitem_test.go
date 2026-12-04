//go:build (all || data_workitem) && !exclude_data_workitem

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func workItemDataSourceConfig(title string) string {
	return workItemExtConfig(fmt.Sprintf(`
resource "betterado_workitem" "parent" {
  title      = "%[1]s parent"
  project_id = data.betterado_project.test.id
  type       = "Feature"
}

resource "betterado_workitem" "test" {
  title      = %[1]q
  project_id = data.betterado_project.test.id
  type       = "User Story"
  state      = "Active"
  tags       = ["one", "two"]
  parent_id  = betterado_workitem.parent.id
}

data "betterado_workitem" "test" {
  project_id = data.betterado_project.test.id
  id         = betterado_workitem.test.id
}
`, title))
}

// TestAccWorkItemDataSource_basic reads a work item created in the same configuration
// and asserts the data source agrees with the resource, attribute by attribute.
func TestAccWorkItemDataSource_basic(t *testing.T) {
	title := testutils.GenerateResourceName()
	ds := "data.betterado_workitem.test"
	res := "betterado_workitem.test"

	same := []string{
		"title", "type", "state", "area_path", "iteration_path", "rev", "url", "reason", "created_by", "created_date",
		"changed_by", "changed_date", "team_project", "area_id", "iteration_id", "watermark", "parent_id",
		"authorized_as", "state_change_date", "tags.#",
	}
	checks := []resource.TestCheckFunc{
		resource.TestCheckResourceAttr(ds, "title", title),
		resource.TestCheckResourceAttr(ds, "state", "Active"),
		resource.TestCheckResourceAttr(ds, "tags.#", "2"),
		resource.TestCheckResourceAttrPair(ds, "id", res, "id"),
		resource.TestCheckResourceAttrPair(ds, "parent_id", "betterado_workitem.parent", "id"),
		resource.TestCheckResourceAttr(ds, "fields.System.Title", title),
		resource.TestCheckResourceAttrSet(ds, "relations.#"),
	}
	for _, a := range same {
		checks = append(checks, resource.TestCheckResourceAttrPair(ds, a, res, a))
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWorkItemDestroyed,
		Steps: []resource.TestStep{
			{
				Config: workItemDataSourceConfig(title),
				Check:  resource.ComposeTestCheckFunc(checks...),
			},
			{
				Config:             workItemDataSourceConfig(title),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}
