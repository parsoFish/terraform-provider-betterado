//go:build (all || data_board_columns) && !exclude_data_board_columns

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccBoardColumns_DataSource_Basic reads the Features board of the shared
// project's default team (read only; the resource test owns the Stories board): the board's first column is incoming and
// its last outgoing, whatever the team customised in between.
func TestAccBoardColumns_DataSource_Basic(t *testing.T) {
	const node = "data.betterado_board_columns.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_team" "default" {
  project_id = data.betterado_project.project.id
  name       = "%[1]s Team"
}

data "betterado_board_columns" "test" {
  project_id = data.betterado_project.project.id
  team_id    = data.betterado_team.default.id
  board      = %[2]q
}
`, SharedFixtureProjectName, "Features"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrSet(node, "columns.#"),
					resource.TestCheckResourceAttrSet(node, "columns.0.id"),
					resource.TestCheckResourceAttrSet(node, "columns.0.name"),
					resource.TestCheckResourceAttr(node, "columns.0.column_type", "incoming"),
					resource.TestCheckResourceAttrSet(node, "columns.0.item_limit"),
					resource.TestCheckResourceAttrSet(node, "columns.0.state_mappings.%"),
				),
			},
		},
	})
}
