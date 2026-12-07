//go:build (all || data_board_rows) && !exclude_data_board_rows

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccBoardRows_DataSource_Basic reads the Features board of the shared
// project's default team (read only; the resource test owns the Epics board):
// the board always has its default lane, which has the empty GUID and no name.
func TestAccBoardRows_DataSource_Basic(t *testing.T) {
	const node = "data.betterado_board_rows.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: boardRowsAccProjectConfig() + fmt.Sprintf(`
data "betterado_board_rows" "test" {
  project_id = data.betterado_project.project.id
  team_id    = data.betterado_team.default.id
  board      = %q
}
`, "Features"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrSet(node, "rows.#"),
					resource.TestCheckResourceAttr(node, "rows.0.id", "00000000-0000-0000-0000-000000000000"),
					resource.TestCheckNoResourceAttr(node, "rows.0.name"),
				),
			},
		},
	})
}
