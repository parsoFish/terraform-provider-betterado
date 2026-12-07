//go:build (all || data_team_field_values) && !exclude_data_team_field_values

package acceptancetests

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccTeamFieldValuesDataSource_basic reads the area paths of a team that owns two,
// and those of a team that was just created and owns none.
func TestAccTeamFieldValuesDataSource_basic(t *testing.T) {
	teamName, areaOne, areaTwo := testutils.GenerateResourceName(), testutils.GenerateResourceName(), testutils.GenerateResourceName()
	one, two := teamFieldValuesAccAreaPath(areaOne), teamFieldValuesAccAreaPath(areaTwo)
	config := teamFieldValuesAccResourceConfig(teamName, areaOne, areaTwo) + `
resource "betterado_team" "bare" {
  project_id = data.betterado_project.project.id
  name       = "${betterado_team.test.name} bare"
}

data "betterado_team_field_values" "test" {
  project_id = betterado_team_field_values.test.project_id
  team_id    = betterado_team_field_values.test.team_id
}

data "betterado_team_field_values" "bare" {
  project_id = data.betterado_project.project.id
  team_id    = betterado_team.bare.id
}
`
	ds := "data.betterado_team_field_values.test"
	bare := "data.betterado_team_field_values.bare"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             teamFieldValuesAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(ds, "id"),
					resource.TestCheckResourceAttr(ds, "default_value", one),
					resource.TestCheckResourceAttr(ds, "field_reference_name", "System.AreaPath"),
					resource.TestCheckResourceAttr(ds, "values.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(ds, "values.*", map[string]string{"value": one, "include_children": "true"}),
					resource.TestCheckTypeSetElemNestedAttrs(ds, "values.*", map[string]string{"value": two, "include_children": "false"}),
					resource.TestCheckResourceAttr(bare, "values.#", "0"),
					resource.TestCheckNoResourceAttr(bare, "default_value"),
				),
			},
		},
	})
}
