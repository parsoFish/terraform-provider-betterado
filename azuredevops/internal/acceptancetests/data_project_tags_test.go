//go:build (all || data_project_tags) && !exclude_data_project_tags

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccProjectTagsDataSource_basic reads back the tags the betterado_project_tags
// resource set on a project of its own: the fixture project's tags belong to
// TestAccProjectTags_basic, which owns the whole tag set there.
func TestAccProjectTagsDataSource_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	dataNode := "data.betterado_project_tags.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckProjectDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclProjectTagsDataSource(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dataNode, "id", "betterado_project.test", "id"),
					resource.TestCheckResourceAttrPair(dataNode, "project_id", "betterado_project.test", "id"),
					resource.TestCheckResourceAttr(dataNode, "tags.#", "2"),
					resource.TestCheckTypeSetElemAttr(dataNode, "tags.*", "alpha"),
					resource.TestCheckTypeSetElemAttr(dataNode, "tags.*", "beta"),
				),
			},
		},
	})
}

func hclProjectTagsDataSource(name string) string {
	return fmt.Sprintf(`
%s

resource "betterado_project_tags" "test" {
  project_id = betterado_project.test.id
  tags       = ["alpha", "beta"]
}

data "betterado_project_tags" "test" {
  project_id = betterado_project_tags.test.project_id
}
`, hclProjectTagsTemplate(name))
}
