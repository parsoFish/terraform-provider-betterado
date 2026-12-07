//go:build (all || resource_team_iteration_capacity) && !exclude_resource_team_iteration_capacity

package acceptancetests

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccTeamIterationCapacity_basic(t *testing.T) {
	teamName := testutils.GenerateResourceName()
	first := `
      activities = [
        { name = "Development", capacity_per_day = 6.5 },
        { name = "Testing", capacity_per_day = 2 },
      ]
      days_off = [
        { start = "2026-12-14T00:00:00Z", end = "2026-12-15T00:00:00Z" },
      ]`
	second := `
      activities = [
        { name = "Development", capacity_per_day = 7.25 },
        { name = "Design", capacity_per_day = 1 },
      ]
      days_off = [
        { start = "2026-12-14T00:00:00Z", end = "2026-12-15T00:00:00Z" },
        { start = "2026-12-21T00:00:00Z", end = "2026-12-22T00:00:00Z" },
      ]`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             teamIterationCapacityAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTeamIterationCapacityAcc(teamName, "Iteration 1", first),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(teamIterationCapacityAccNode, "id"),
					resource.TestCheckResourceAttr(teamIterationCapacityAccNode, "team_members.#", "1"),
					resource.TestCheckTypeSetElemNestedAttrs(teamIterationCapacityAccNode, "team_members.*", map[string]string{
						"activities.#": "2",
						"days_off.#":   "1",
					}),
					resource.TestCheckResourceAttrSet(teamIterationCapacityAccNode, "total_capacity_per_day"),
					resource.TestCheckResourceAttrSet(teamIterationCapacityAccNode, "total_days_off"),
					teamIterationCapacityAccLiveActivities(teamIterationCapacityAccNode, "Development=6.5", "Testing=2"),
					teamIterationCapacityAccLiveDaysOff(teamIterationCapacityAccNode, "2026-12-14T00:00:00Z/2026-12-15T00:00:00Z"),
					teamIterationCapacityAccEvidence(teamIterationCapacityAccNode),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclTeamIterationCapacityAcc(teamName, "Iteration 1", first),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update in place: change the hours of one activity, drop one, add one, add a day off.
			{
				Config: hclTeamIterationCapacityAcc(teamName, "Iteration 1", second),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(teamIterationCapacityAccNode, "team_members.#", "1"),
					resource.TestCheckTypeSetElemNestedAttrs(teamIterationCapacityAccNode, "team_members.*", map[string]string{
						"activities.#": "2",
						"days_off.#":   "2",
					}),
					teamIterationCapacityAccLiveActivities(teamIterationCapacityAccNode, "Development=7.25", "Design=1"),
					teamIterationCapacityAccLiveDaysOff(teamIterationCapacityAccNode,
						"2026-12-14T00:00:00Z/2026-12-15T00:00:00Z", "2026-12-21T00:00:00Z/2026-12-22T00:00:00Z"),
				),
			},
			{
				Config:             hclTeamIterationCapacityAcc(teamName, "Iteration 1", second),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Import by project_id/team_id/iteration_id.
			{
				ResourceName:      teamIterationCapacityAccNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccTeamIterationCapacity_totals asserts the totals the service computes
// follow the capacities written, and that clearing a member's activities and
// days off leaves the member listed with no capacity.
func TestAccTeamIterationCapacity_totals(t *testing.T) {
	teamName := testutils.GenerateResourceName()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             teamIterationCapacityAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTeamIterationCapacityAcc(teamName, "Iteration 2", `
      activities = [
        { name = "Development", capacity_per_day = 4 },
        { name = "Testing", capacity_per_day = 1.5 },
      ]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(teamIterationCapacityAccNode, "total_capacity_per_day", "5.5"),
					resource.TestCheckResourceAttr(teamIterationCapacityAccNode, "total_days_off", "0"),
					teamIterationCapacityAccLiveTotals(teamIterationCapacityAccNode, 5.5, 0),
				),
			},
			{
				Config: hclTeamIterationCapacityAcc(teamName, "Iteration 2", `
      activities = [
        { name = "Development", capacity_per_day = 3 },
      ]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(teamIterationCapacityAccNode, "total_capacity_per_day", "3"),
					teamIterationCapacityAccLiveTotals(teamIterationCapacityAccNode, 3, 0),
				),
			},
			// A member with neither activities nor days off stays listed and has no capacity.
			{
				Config: hclTeamIterationCapacityAcc(teamName, "Iteration 2", ``),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(teamIterationCapacityAccNode, "team_members.#", "1"),
					resource.TestCheckResourceAttr(teamIterationCapacityAccNode, "total_capacity_per_day", "0"),
					teamIterationCapacityAccLiveActivities(teamIterationCapacityAccNode),
					teamIterationCapacityAccLiveTotals(teamIterationCapacityAccNode, 0, 0),
				),
			},
			{
				Config:             hclTeamIterationCapacityAcc(teamName, "Iteration 2", ``),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}
