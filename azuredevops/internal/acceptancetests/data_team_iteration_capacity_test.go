//go:build (all || data_team_iteration_capacity) && !exclude_data_team_iteration_capacity

package acceptancetests

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const teamIterationCapacityAccDataNode = "data.betterado_team_iteration_capacity.test"

func TestAccTeamIterationCapacity_dataSource(t *testing.T) {
	testutils.LockSharedObjects(t)
	sprintName := testutils.GenerateResourceName()
	config := hclTeamIterationCapacityAcc(sprintName, `
      activities = [
        { name = "Development", capacity_per_day = 6 },
        { name = "Design", capacity_per_day = 1.5 },
      ]`) + `
data "betterado_team_iteration_capacity" "test" {
  project_id   = data.betterado_project.project.id
  team_id      = data.betterado_team.default.id
  iteration_id = betterado_team_iteration.sprint.iteration_id
  depends_on   = [betterado_team_iteration_capacity.test]
}
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             teamIterationCapacityAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(teamIterationCapacityAccDataNode, "id", teamIterationCapacityAccNode, "id"),
					resource.TestCheckResourceAttr(teamIterationCapacityAccDataNode, "team_members.#", "1"),
					resource.TestCheckTypeSetElemNestedAttrs(teamIterationCapacityAccDataNode, "team_members.*", map[string]string{
						"activities.#": "2",
					}),
					resource.TestCheckTypeSetElemAttrPair(teamIterationCapacityAccDataNode, "team_members.*.team_member_id", "data.betterado_team_members.default", "members.0.id"),
					resource.TestCheckResourceAttr(teamIterationCapacityAccDataNode, "total_capacity_per_day", "7.5"),
					resource.TestCheckResourceAttr(teamIterationCapacityAccDataNode, "total_days_off", "0"),
					teamIterationCapacityAccLiveActivities(teamIterationCapacityAccNode, "Development=6", "Design=1.5"),
					teamIterationCapacityAccLiveTotals(teamIterationCapacityAccNode, 7.5, 0),
				),
			},
		},
	})
}
