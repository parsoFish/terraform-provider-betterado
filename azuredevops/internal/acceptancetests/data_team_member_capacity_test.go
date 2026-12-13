//go:build (all || data_team_member_capacity) && !exclude_data_team_member_capacity

package acceptancetests

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const teamMemberCapacityAccDataNode = "data.betterado_team_member_capacity.test"

func TestAccTeamMemberCapacity_dataSource(t *testing.T) {
	testutils.LockSharedObjects(t)
	config := hclTeamMemberCapacityAcc("Iteration 2", `
  activities = [
    { name = "Development", capacity_per_day = 5.5 },
    { name = "Deployment", capacity_per_day = 1.5 },
  ]`) + `
data "betterado_team_member_capacity" "test" {
  project_id     = betterado_team_member_capacity.test.project_id
  team_id        = betterado_team_member_capacity.test.team_id
  iteration_id   = betterado_team_member_capacity.test.iteration_id
  team_member_id = betterado_team_member_capacity.test.team_member_id
}
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             teamMemberCapacityAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(teamMemberCapacityAccDataNode, "id", teamMemberCapacityAccNode, "id"),
					resource.TestCheckResourceAttr(teamMemberCapacityAccDataNode, "activities.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(teamMemberCapacityAccDataNode, "activities.*", map[string]string{"name": "Development", "capacity_per_day": "5.5"}),
					resource.TestCheckTypeSetElemNestedAttrs(teamMemberCapacityAccDataNode, "activities.*", map[string]string{"name": "Deployment", "capacity_per_day": "1.5"}),
					resource.TestCheckResourceAttr(teamMemberCapacityAccDataNode, "days_off.#", "0"),
					resource.TestCheckResourceAttrPair(teamMemberCapacityAccDataNode, "team_member.id", teamMemberCapacityAccNode, "team_member_id"),
					resource.TestCheckResourceAttrPair(teamMemberCapacityAccDataNode, "team_member.display_name", teamMemberCapacityAccNode, "team_member.display_name"),
					resource.TestCheckResourceAttrPair(teamMemberCapacityAccDataNode, "team_member.descriptor", teamMemberCapacityAccNode, "team_member.descriptor"),
					resource.TestCheckResourceAttr(teamMemberCapacityAccDataNode, "team_member.is_deleted_in_origin", "false"),
				),
			},
		},
	})
}
