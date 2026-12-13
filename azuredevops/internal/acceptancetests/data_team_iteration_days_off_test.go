//go:build (all || data_team_iteration_days_off) && !exclude_data_team_iteration_days_off

package acceptancetests

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccTeamIterationDaysOffDataSource_basic reads back the days off the test sets with the
// resource, on an iteration of its own, and reads the days off of an iteration nothing changes.
func TestAccTeamIterationDaysOffDataSource_basic(t *testing.T) {
	testutils.LockSharedObjects(t)
	dataTF := "data.betterado_team_iteration_days_off.test"

	config := hclTeamIterationDaysOffResource("/Iteration 2", "2026-12-24T00:00:00Z..2026-12-26T00:00:00Z") + `
data "betterado_team_iteration_days_off" "test" {
  project_id   = data.betterado_project.project.id
  team_id      = data.betterado_team.test.id
  iteration_id = betterado_team_iteration_days_off.test.iteration_id
}

data "betterado_iteration" "readonly" {
  project_id     = data.betterado_project.project.id
  path           = "/Iteration 1"
  fetch_children = false
}

data "betterado_team_iteration_days_off" "readonly" {
  project_id   = data.betterado_project.project.id
  team_id      = data.betterado_team.test.id
  iteration_id = data.betterado_iteration.readonly.id
}
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTeamIterationDaysOffDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(dataTF, "id"),
					resource.TestCheckResourceAttr(dataTF, "days_off.#", "1"),
					resource.TestCheckTypeSetElemNestedAttrs(dataTF, "days_off.*", map[string]string{"start": "2026-12-24T00:00:00Z", "end": "2026-12-26T00:00:00Z"}),
					resource.TestCheckResourceAttr("data.betterado_team_iteration_days_off.readonly", "days_off.#", "0"),
				),
			},
		},
	})
}
