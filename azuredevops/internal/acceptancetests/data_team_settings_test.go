//go:build (all || data_team_settings) && !exclude_data_team_settings

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func hclTeamSettingsDataSource(teamName string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

resource "betterado_team" "test" {
  project_id = data.betterado_project.project.id
  name       = %[2]q
}

data "betterado_team_settings" "test" {
  project_id = data.betterado_project.project.id
  team_id    = betterado_team.test.id
}
`, SharedFixtureProjectName, teamName)
}

// TestAccTeamSettingsDataSource_basic reads the settings of a new team and compares each
// attribute with the service.
func TestAccTeamSettingsDataSource_basic(t *testing.T) {
	teamName := testutils.GenerateResourceName()
	tf := "data.betterado_team_settings.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTeamSettingsTeamDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTeamSettingsDataSource(teamName),
				Check: resource.ComposeTestCheckFunc(
					checkTeamSettingsDataSourceLive(tf),
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttrPair(tf, "team_id", "betterado_team.test", "id"),
					resource.TestCheckResourceAttrSet(tf, "bugs_behavior"),
					resource.TestCheckResourceAttrSet(tf, "working_days.#"),
					resource.TestCheckResourceAttrSet(tf, "backlog_visibilities.%"),
					resource.TestCheckResourceAttrSet(tf, "default_iteration_macro"),
				),
			},
		},
	})
}

// TestAccTeamSettingsDataSource_defaultTeam reads the settings of the fixture project's default
// team, which has chosen its iterations, and asserts the resolved iteration attributes.
func TestAccTeamSettingsDataSource_defaultTeam(t *testing.T) {
	tf := "data.betterado_team_settings.test"
	config := fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_team" "default" {
  project_id = data.betterado_project.project.id
  name       = "%[1]s Team"
}

data "betterado_team_settings" "test" {
  project_id = data.betterado_project.project.id
  team_id    = data.betterado_team.default.id
}
`, SharedFixtureProjectName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					checkTeamSettingsDataSourceLive(tf),
					resource.TestCheckResourceAttrSet(tf, "backlog_iteration_id"),
					resource.TestCheckResourceAttr(tf, "backlog_iteration_name", SharedFixtureProjectName),
					resource.TestCheckResourceAttr(tf, "backlog_iteration_path", ""),
					resource.TestCheckResourceAttrSet(tf, "default_iteration_id"),
					resource.TestCheckResourceAttrSet(tf, "default_iteration_name"),
					resource.TestCheckResourceAttrSet(tf, "default_iteration_path"),
					resource.TestCheckResourceAttr(tf, "default_iteration_macro", "@currentIteration"),
				),
			},
		},
	})
}
