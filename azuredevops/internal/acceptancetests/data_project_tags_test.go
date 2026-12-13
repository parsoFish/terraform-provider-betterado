//go:build (all || data_project_tags) && !exclude_data_project_tags

package acceptancetests

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccProjectTagsDataSource_basic reads back the tags the betterado_project_tags
// resource set on the fixture project. Every project tags test owns the fixture's
// whole tag set, so this one runs serially with them (resource.Test).
func TestAccProjectTagsDataSource_basic(t *testing.T) {
	testutils.LockSharedObjects(t)
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testutils.PreCheck(t, nil)
	projectID := ResolveFixtureProjectID(t)
	clearProjectTagsTestNames(t, projectID)
	dataNode := "data.betterado_project_tags.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkProjectTagsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclProjectTagsDataSource(projectID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(dataNode, "id", projectID),
					resource.TestCheckResourceAttr(dataNode, "project_id", projectID),
					resource.TestCheckResourceAttr(dataNode, "tags.#", "2"),
					resource.TestCheckTypeSetElemAttr(dataNode, "tags.*", "alpha"),
					resource.TestCheckTypeSetElemAttr(dataNode, "tags.*", "beta"),
				),
			},
		},
	})
}

func hclProjectTagsDataSource(projectID string) string {
	return fmt.Sprintf(`
resource "betterado_project_tags" "test" {
  project_id = %[1]q
  tags       = ["alpha", "beta"]
}

data "betterado_project_tags" "test" {
  project_id = betterado_project_tags.test.project_id
}
`, projectID)
}
