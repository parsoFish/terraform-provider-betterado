//go:build (all || data_tfvc_changeset) && !exclude_data_tfvc_changeset

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// Changeset 1 is the root changeset every organisation has, so it is readable
// through the Git fixture project: it checked the root folder in.
func TestAccTfvcChangesetDataSource_rootChangeset(t *testing.T) {
	tf := "data.betterado_tfvc_changeset.root"
	config := fmt.Sprintf(`
data "betterado_project" "project" {
  name = %q
}

data "betterado_tfvc_changeset" "root" {
  changeset_id       = 1
  project_id         = data.betterado_project.project.id
  include_details    = true
  include_work_items = true
  max_change_count   = 10
}
`, SharedFixtureProjectName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "id", "1"),
					resource.TestCheckResourceAttr(tf, "changeset_id", "1"),
					resource.TestCheckResourceAttrSet(tf, "author.display_name"),
					resource.TestCheckResourceAttrSet(tf, "checked_in_by.id"),
					resource.TestMatchResourceAttr(tf, "created_date", regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T`)),
					resource.TestCheckResourceAttr(tf, "changes.#", "1"),
					resource.TestCheckResourceAttr(tf, "changes.0.item_path", "$/"),
					resource.TestCheckResourceAttr(tf, "changes.0.is_folder", "true"),
					resource.TestMatchResourceAttr(tf, "changes.0.change_type", regexp.MustCompile(`add`)),
					resource.TestCheckResourceAttr(tf, "work_items.#", "0"),
					captureTfvcEvidence("acceptance-data-tfvc-changeset", "_apis/tfvc/changesets/1?api-version=7.1", tf),
				),
			},
		},
	})
}

func TestAccTfvcChangesetDataSource_unknownChangesetIsAnError(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_tfvc_changeset" "missing" {
  changeset_id = 2147483647
}
`,
				ExpectError: regexp.MustCompile(`TFVC changeset not found`),
			},
		},
	})
}

func TestAccTfvcChangesetDataSource_validation(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_tfvc_changeset" "bad" {
  changeset_id     = 1
  max_change_count = 101
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`max_change_count`),
			},
		},
	})
}
