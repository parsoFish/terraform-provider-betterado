//go:build (all || resource_team_member_capacity) && !exclude_resource_team_member_capacity

package acceptancetests

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccTeamMemberCapacity_basic(t *testing.T) {
	var prior teamMemberCapacityAccPrior
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             teamMemberCapacityAccCheckRestored(&prior),
		Steps: []resource.TestStep{
			// Record what the member holds before the resource adopts it.
			{
				Config: teamMemberCapacityAccBase("Iteration 1"),
				Check:  teamMemberCapacityAccRecordPrior(t, &prior),
			},
			{
				Config: hclTeamMemberCapacityAcc("Iteration 1", `
  activities = [
    { name = "Development", capacity_per_day = 6.5 },
    { name = "Testing", capacity_per_day = 2 },
  ]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(teamMemberCapacityAccNode, "id"),
					resource.TestCheckResourceAttrPair(teamMemberCapacityAccNode, "team_member_id", "data.betterado_team_members.default", "members.0.id"),
					resource.TestCheckResourceAttr(teamMemberCapacityAccNode, "activities.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(teamMemberCapacityAccNode, "activities.*", map[string]string{"name": "Development", "capacity_per_day": "6.5"}),
					resource.TestCheckTypeSetElemNestedAttrs(teamMemberCapacityAccNode, "activities.*", map[string]string{"name": "Testing", "capacity_per_day": "2"}),
					resource.TestCheckResourceAttrPair(teamMemberCapacityAccNode, "team_member.id", teamMemberCapacityAccNode, "team_member_id"),
					resource.TestCheckResourceAttrSet(teamMemberCapacityAccNode, "team_member.display_name"),
					resource.TestCheckResourceAttrSet(teamMemberCapacityAccNode, "team_member.descriptor"),
					resource.TestCheckResourceAttr(teamMemberCapacityAccNode, "team_member.is_deleted_in_origin", "false"),
					teamMemberCapacityAccLiveActivities(teamMemberCapacityAccNode, "Development=6.5", "Testing=2"),
					teamMemberCapacityAccEvidence(teamMemberCapacityAccNode),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config: hclTeamMemberCapacityAcc("Iteration 1", `
  activities = [
    { name = "Development", capacity_per_day = 6.5 },
    { name = "Testing", capacity_per_day = 2 },
  ]`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update in place: change the hours of one activity, drop one, add one.
			{
				Config: hclTeamMemberCapacityAcc("Iteration 1", `
  activities = [
    { name = "Development", capacity_per_day = 7.25 },
    { name = "Design", capacity_per_day = 1 },
  ]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(teamMemberCapacityAccNode, "activities.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(teamMemberCapacityAccNode, "activities.*", map[string]string{"name": "Development", "capacity_per_day": "7.25"}),
					resource.TestCheckTypeSetElemNestedAttrs(teamMemberCapacityAccNode, "activities.*", map[string]string{"name": "Design", "capacity_per_day": "1"}),
					teamMemberCapacityAccLiveActivities(teamMemberCapacityAccNode, "Development=7.25", "Design=1"),
				),
			},
			{
				Config: hclTeamMemberCapacityAcc("Iteration 1", `
  activities = [
    { name = "Development", capacity_per_day = 7.25 },
    { name = "Design", capacity_per_day = 1 },
  ]`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Import by project_id/team_id/iteration_id/team_member_id.
			{
				ResourceName:      teamMemberCapacityAccNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccTeamMemberCapacity_daysOff sets days off with the activities, changes
// them, and then clears both.
func TestAccTeamMemberCapacity_daysOff(t *testing.T) {
	var prior teamMemberCapacityAccPrior
	first := `
  activities = [
    { name = "Development", capacity_per_day = 4 },
  ]
  days_off = [
    { start = "2026-12-14T00:00:00Z", end = "2026-12-15T00:00:00Z" },
  ]`
	second := `
  activities = [
    { name = "Development", capacity_per_day = 4 },
  ]
  days_off = [
    { start = "2026-12-14T00:00:00Z", end = "2026-12-15T00:00:00Z" },
    { start = "2026-12-21T00:00:00Z", end = "2026-12-22T00:00:00Z" },
  ]`
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             teamMemberCapacityAccCheckRestored(&prior),
		Steps: []resource.TestStep{
			// Record what the member holds before the resource adopts it.
			{
				Config: teamMemberCapacityAccBase("Iteration 3"),
				Check:  teamMemberCapacityAccRecordPrior(t, &prior),
			},
			{
				Config: hclTeamMemberCapacityAcc("Iteration 3", first),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(teamMemberCapacityAccNode, "days_off.#", "1"),
					resource.TestCheckTypeSetElemNestedAttrs(teamMemberCapacityAccNode, "days_off.*", map[string]string{
						"start": "2026-12-14T00:00:00Z", "end": "2026-12-15T00:00:00Z",
					}),
					teamMemberCapacityAccLiveDaysOff(teamMemberCapacityAccNode, "2026-12-14T00:00:00Z/2026-12-15T00:00:00Z"),
				),
			},
			{
				Config:             hclTeamMemberCapacityAcc("Iteration 3", first),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update: add a second day off.
			{
				Config: hclTeamMemberCapacityAcc("Iteration 3", second),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(teamMemberCapacityAccNode, "days_off.#", "2"),
					teamMemberCapacityAccLiveDaysOff(teamMemberCapacityAccNode,
						"2026-12-14T00:00:00Z/2026-12-15T00:00:00Z", "2026-12-21T00:00:00Z/2026-12-22T00:00:00Z"),
				),
			},
			{
				Config:             hclTeamMemberCapacityAcc("Iteration 3", second),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      teamMemberCapacityAccNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Clear everything: the resource stays, with no activities and no days off.
			{
				Config: hclTeamMemberCapacityAcc("Iteration 3", ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(teamMemberCapacityAccNode, "activities.#", "0"),
					resource.TestCheckResourceAttr(teamMemberCapacityAccNode, "days_off.#", "0"),
					teamMemberCapacityAccLiveActivities(teamMemberCapacityAccNode),
					teamMemberCapacityAccLiveDaysOff(teamMemberCapacityAccNode),
				),
			},
			{
				Config:             hclTeamMemberCapacityAcc("Iteration 3", ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}
