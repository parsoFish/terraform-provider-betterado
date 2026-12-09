//go:build (all || resource_team_iteration_days_off) && !exclude_resource_team_iteration_days_off

package acceptancetests

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// teamIterationDaysOffAccResourceIteration is the iteration of the default team the resource test
// uses; the data source test uses another, so the two can run together.
const teamIterationDaysOffAccResourceIteration = "/Iteration 3"

// hclTeamIterationDaysOffResource lists the ranges as "start..end" pairs.
func hclTeamIterationDaysOffResource(iterationPath string, ranges ...string) string {
	items := make([]string, 0, len(ranges))
	for _, r := range ranges {
		parts := strings.SplitN(r, "..", 2)
		items = append(items, fmt.Sprintf("    { start = %q, end = %q },", parts[0], parts[1]))
	}
	return hclTeamIterationDaysOffFixture(iterationPath) + fmt.Sprintf(`
resource "betterado_team_iteration_days_off" "test" {
  project_id   = data.betterado_project.project.id
  team_id      = data.betterado_team.test.id
  iteration_id = data.betterado_iteration.test.id
  days_off = [
%s
  ]
}
`, strings.Join(items, "\n"))
}

// checkTeamIterationDaysOffLive asserts the ranges the service holds.
func checkTeamIterationDaysOffLive(tfNode string, want ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		attrs := rs.Primary.Attributes
		live, got, url, err := teamIterationDaysOffAccLive(attrs["project_id"], attrs["team_id"], attrs["iteration_id"])
		if err != nil {
			return err
		}
		_ = testutils.CaptureLiveEvidence("acceptance-resource-team-iteration-days-off", url, got)
		sorted := append([]string{}, want...)
		sort.Strings(sorted)
		if strings.Join(live, ",") != strings.Join(sorted, ",") {
			return fmt.Errorf("live days off are %v, want %v", live, sorted)
		}
		return nil
	}
}

// TestAccTeamIterationDaysOffResource_basic sets the days off of an iteration of the default team,
// changes the list, and imports it.
func TestAccTeamIterationDaysOffResource_basic(t *testing.T) {
	tf := "betterado_team_iteration_days_off.test"
	var prior teamIterationDaysOffAccPrior
	const (
		christmas = "2026-12-24T00:00:00Z..2026-12-26T00:00:00Z"
		newYear   = "2027-01-01T00:00:00Z..2027-01-01T00:00:00Z"
		easter    = "2027-03-26T00:00:00Z..2027-03-29T00:00:00Z"
	)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             teamIterationDaysOffAccCheckRestored(&prior),
		Steps: []resource.TestStep{
			// Record what the iteration holds before the resource adopts it.
			{
				Config: hclTeamIterationDaysOffFixture(teamIterationDaysOffAccResourceIteration),
				Check:  teamIterationDaysOffAccRecordPrior(t, &prior),
			},
			{
				Config: hclTeamIterationDaysOffResource(teamIterationDaysOffAccResourceIteration, christmas, newYear),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttrPair(tf, "team_id", "data.betterado_team.test", "id"),
					resource.TestCheckResourceAttrPair(tf, "iteration_id", "data.betterado_iteration.test", "id"),
					resource.TestCheckResourceAttr(tf, "days_off.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(tf, "days_off.*", map[string]string{"start": "2026-12-24T00:00:00Z", "end": "2026-12-26T00:00:00Z"}),
					resource.TestCheckTypeSetElemNestedAttrs(tf, "days_off.*", map[string]string{"start": "2027-01-01T00:00:00Z", "end": "2027-01-01T00:00:00Z"}),
					checkTeamIterationDaysOffLive(tf, christmas, newYear),
				),
			},
			{
				Config:             hclTeamIterationDaysOffResource(teamIterationDaysOffAccResourceIteration, christmas, newYear),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclTeamIterationDaysOffResource(teamIterationDaysOffAccResourceIteration, easter, newYear),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(tf, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "days_off.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(tf, "days_off.*", map[string]string{"start": "2027-03-26T00:00:00Z", "end": "2027-03-29T00:00:00Z"}),
					checkTeamIterationDaysOffLive(tf, easter, newYear),
				),
			},
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}
