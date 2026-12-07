//go:build (all || resource_team_iteration) && !exclude_resource_team_iteration

package acceptancetests

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func teamIterationAccResourceConfig(teamName, futureName, currentName string, future, current [2]string, iteration string) string {
	return teamIterationAccFixture(teamName, futureName, currentName, future, current) + fmt.Sprintf(`
resource "betterado_team_iteration" "test" {
  project_id   = data.betterado_project.project.id
  team_id      = betterado_team.test.id
  iteration_id = betterado_iteration.%s.id
}
`, iteration)
}

// teamIterationAccCheckLive asserts what the service holds for the team iteration: the
// identifiers, the name, the path, the dates and the time frame it computes.
func teamIterationAccCheckLive(tfNode, iterationNode, wantTimeFrame string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got, url, err := teamIterationAccLive(s, tfNode)
		if err != nil {
			return err
		}
		_ = testutils.CaptureLiveEvidence("acceptance-resource-team-iteration", url, got)
		iteration, ok := s.RootModule().Resources[iterationNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", iterationNode)
		}
		if got.Id == nil || !strings.EqualFold(got.Id.String(), iteration.Primary.ID) {
			return fmt.Errorf("live id = %v, want %s", got.Id, iteration.Primary.ID)
		}
		if got.Name == nil || *got.Name != iteration.Primary.Attributes["name"] {
			return fmt.Errorf("live name = %v, want %s", got.Name, iteration.Primary.Attributes["name"])
		}
		if got.Path == nil || !strings.HasSuffix(*got.Path, iteration.Primary.Attributes["name"]) {
			return fmt.Errorf("live path = %v, want one ending in %s", got.Path, iteration.Primary.Attributes["name"])
		}
		if got.Attributes == nil || got.Attributes.StartDate == nil || got.Attributes.FinishDate == nil || got.Attributes.TimeFrame == nil {
			return fmt.Errorf("live attributes = %+v, want dates and a time frame", got.Attributes)
		}
		for attr, live := range map[string]time.Time{"start_date": got.Attributes.StartDate.Time, "finish_date": got.Attributes.FinishDate.Time} {
			want, err := time.Parse(time.RFC3339, iteration.Primary.Attributes[attr])
			if err != nil {
				return fmt.Errorf("iteration %s = %q: %w", attr, iteration.Primary.Attributes[attr], err)
			}
			if !live.Equal(want) {
				return fmt.Errorf("live %s = %s, want %s", attr, live, want)
			}
		}
		if string(*got.Attributes.TimeFrame) != wantTimeFrame {
			return fmt.Errorf("live timeFrame = %s, want %s", *got.Attributes.TimeFrame, wantTimeFrame)
		}
		return nil
	}
}

// teamIterationAccImportID is the "<project_id>/<team_id>/<iteration_id>" import address.
func teamIterationAccImportID(tfNode string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return "", fmt.Errorf("resource %s not found in state", tfNode)
		}
		return rs.Primary.Attributes["project_id"] + "/" + rs.Primary.Attributes["team_id"] + "/" + rs.Primary.Attributes["iteration_id"], nil
	}
}

// TestAccTeamIterationResource_basic adds a dated iteration that lies in the future to a new
// team and asserts what the team sees, then replaces it with an iteration that spans today
// (every argument forces a new resource) and asserts the time frame follows, and imports it.
func TestAccTeamIterationResource_basic(t *testing.T) {
	teamName := testutils.GenerateResourceName()
	futureName := testutils.GenerateResourceName()
	currentName := testutils.GenerateResourceName()
	future, current := teamIterationAccDates()
	tf := "betterado_team_iteration.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             teamIterationAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: teamIterationAccResourceConfig(teamName, futureName, currentName, future, current, "future"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttrPair(tf, "team_id", "betterado_team.test", "id"),
					resource.TestCheckResourceAttrPair(tf, "iteration_id", "betterado_iteration.future", "id"),
					resource.TestCheckResourceAttr(tf, "name", futureName),
					resource.TestCheckResourceAttrSet(tf, "path"),
					resource.TestCheckResourceAttr(tf, "start_date", future[0]),
					resource.TestCheckResourceAttr(tf, "finish_date", future[1]),
					resource.TestCheckResourceAttr(tf, "time_frame", "future"),
					teamIterationAccCheckLive(tf, "betterado_iteration.future", "future"),
				),
			},
			{
				Config:             teamIterationAccResourceConfig(teamName, futureName, currentName, future, current, "future"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: teamIterationAccResourceConfig(teamName, futureName, currentName, future, current, "current"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(tf, plancheck.ResourceActionReplace)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tf, "iteration_id", "betterado_iteration.current", "id"),
					resource.TestCheckResourceAttr(tf, "name", currentName),
					resource.TestCheckResourceAttr(tf, "start_date", current[0]),
					resource.TestCheckResourceAttr(tf, "finish_date", current[1]),
					resource.TestCheckResourceAttr(tf, "time_frame", "current"),
					teamIterationAccCheckLive(tf, "betterado_iteration.current", "current"),
				),
			},
			{
				Config:             teamIterationAccResourceConfig(teamName, futureName, currentName, future, current, "current"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: teamIterationAccImportID(tf),
			},
		},
	})
}

// TestAccTeamIterationResource_undated adds an iteration that has no dates: the team inherits
// none, so the dates are null, and the service still computes a time frame for it.
func TestAccTeamIterationResource_undated(t *testing.T) {
	teamName := testutils.GenerateResourceName()
	iterationName := testutils.GenerateResourceName()
	tf := "betterado_team_iteration.test"
	config := fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

resource "betterado_team" "test" {
  project_id = data.betterado_project.project.id
  name       = %[2]q
}

resource "betterado_iteration" "test" {
  project_id = data.betterado_project.project.id
  name       = %[3]q
}

resource "betterado_team_iteration" "test" {
  project_id   = data.betterado_project.project.id
  team_id      = betterado_team.test.id
  iteration_id = betterado_iteration.test.id
}
`, SharedFixtureProjectName, teamName, iterationName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             teamIterationAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tf, "iteration_id", "betterado_iteration.test", "id"),
					resource.TestCheckResourceAttr(tf, "name", iterationName),
					resource.TestCheckNoResourceAttr(tf, "start_date"),
					resource.TestCheckNoResourceAttr(tf, "finish_date"),
					resource.TestCheckResourceAttrSet(tf, "time_frame"),
					func(s *terraform.State) error {
						got, _, err := teamIterationAccLive(s, tf)
						if err != nil {
							return err
						}
						if got.Attributes != nil && (got.Attributes.StartDate != nil || got.Attributes.FinishDate != nil) {
							return fmt.Errorf("live attributes = %+v, want no dates", got.Attributes)
						}
						return nil
					},
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: teamIterationAccImportID(tf),
			},
		},
	})
}
