//go:build (all || resource_team_iteration_capacity) && !exclude_resource_team_iteration_capacity

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccTeamIterationCapacity_basic(t *testing.T) {
	testutils.LockSharedObjects(t)
	sprintName := testutils.GenerateResourceName()
	dayOne := teamIterationCapacityAccDay(1) + "/" + teamIterationCapacityAccDay(2)
	dayTwo := teamIterationCapacityAccDay(8) + "/" + teamIterationCapacityAccDay(9)
	first := fmt.Sprintf(`
      activities = [
        { name = "Development", capacity_per_day = 6.5 },
        { name = "Testing", capacity_per_day = 2 },
      ]
      days_off = [
        { start = %q, end = %q },
      ]`, teamIterationCapacityAccDay(1), teamIterationCapacityAccDay(2))
	second := fmt.Sprintf(`
      activities = [
        { name = "Development", capacity_per_day = 7.25 },
        { name = "Design", capacity_per_day = 1 },
      ]
      days_off = [
        { start = %q, end = %q },
        { start = %q, end = %q },
      ]`, teamIterationCapacityAccDay(1), teamIterationCapacityAccDay(2), teamIterationCapacityAccDay(8), teamIterationCapacityAccDay(9))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             teamIterationCapacityAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTeamIterationCapacityAcc(sprintName, first),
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
					teamIterationCapacityAccLiveDaysOff(teamIterationCapacityAccNode, dayOne),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclTeamIterationCapacityAcc(sprintName, first),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update in place: change the hours of one activity, drop one, add one, add a day off.
			{
				Config: hclTeamIterationCapacityAcc(sprintName, second),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(teamIterationCapacityAccNode, "team_members.#", "1"),
					resource.TestCheckTypeSetElemNestedAttrs(teamIterationCapacityAccNode, "team_members.*", map[string]string{
						"activities.#": "2",
						"days_off.#":   "2",
					}),
					teamIterationCapacityAccLiveActivities(teamIterationCapacityAccNode, "Development=7.25", "Design=1"),
					teamIterationCapacityAccLiveDaysOff(teamIterationCapacityAccNode, dayOne, dayTwo),
				),
			},
			{
				Config:             hclTeamIterationCapacityAcc(sprintName, second),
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
	testutils.LockSharedObjects(t)
	sprintName := testutils.GenerateResourceName()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             teamIterationCapacityAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTeamIterationCapacityAcc(sprintName, `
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
				Config: hclTeamIterationCapacityAcc(sprintName, `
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
				Config: hclTeamIterationCapacityAcc(sprintName, ``),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(teamIterationCapacityAccNode, "team_members.#", "1"),
					resource.TestCheckResourceAttr(teamIterationCapacityAccNode, "total_capacity_per_day", "0"),
					teamIterationCapacityAccLiveActivities(teamIterationCapacityAccNode),
					teamIterationCapacityAccLiveTotals(teamIterationCapacityAccNode, 0, 0),
				),
			},
			{
				Config:             hclTeamIterationCapacityAcc(sprintName, ``),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccTeamIterationCapacity_restoresTheAdoptedCapacity gives the sprint's member a
// capacity before the resource exists, lets the resource adopt and overwrite it, and then
// removes the resource: the capacity the member held is read back through the API.
func TestAccTeamIterationCapacity_restoresTheAdoptedCapacity(t *testing.T) {
	testutils.LockSharedObjects(t)
	sprintName := testutils.GenerateResourceName()
	var prior teamIterationCapacityAccPrior
	adopted := `
      activities = [
        { name = "Testing", capacity_per_day = 5 },
      ]`

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             teamIterationCapacityAccCheckRestored(&prior, true),
		Steps: []resource.TestStep{
			// The sprint and its member have a capacity before Terraform manages it.
			{
				Config: teamIterationCapacityAccBase(sprintName),
				Check:  teamIterationCapacityAccSeedPrior(&prior),
			},
			// The resource adopts it and writes its own.
			{
				Config: hclTeamIterationCapacityAcc(sprintName, adopted),
				Check: resource.ComposeTestCheckFunc(
					teamIterationCapacityAccLiveActivities(teamIterationCapacityAccNode, "Testing=5"),
					teamIterationCapacityAccLiveDaysOff(teamIterationCapacityAccNode),
				),
			},
			// The resource is removed: destroying it puts the adopted capacity back.
			{
				Config: teamIterationCapacityAccBase(sprintName),
				Check:  teamIterationCapacityAccCheckRestored(&prior, false),
			},
		},
	})
}
