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

func teamIterationAccResourceConfig(futureName, pastName string, future, past [2]string, iteration string) string {
	return teamIterationAccFixture(futureName, pastName, future, past) + fmt.Sprintf(`
resource "betterado_team_iteration" "test" {
  project_id   = data.betterado_project.project.id
  team_id      = data.betterado_team.default.id
  iteration_id = betterado_iteration.%s.id
}
`, iteration)
}

// teamIterationAccAnyTimeFrame, as the wanted time frame of teamIterationAccCheckLive, leaves the
// time frame unchecked: iterations created side by side change each other's time frame, so the
// value in the state of the apply is not the one the service holds a moment later.
const teamIterationAccAnyTimeFrame = "*"

// teamIterationAccCheckLive asserts what the service holds for the team iteration: the
// identifiers, the name, the path, the dates and the time frame it computes.
func teamIterationAccCheckLive(tfNode, iterationNode, wantTimeFrame string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got, err := teamIterationAccLive(s, tfNode)
		if err != nil {
			return err
		}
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
		live := string(*got.Attributes.TimeFrame)
		if wantTimeFrame == teamIterationAccAnyTimeFrame {
			return nil
		}
		if wantTimeFrame == "" {
			// The service ranks the iterations of a team against each other (a dated iteration
			// alone on the team can be "current" whatever its dates), so only the state is compared.
			if live != s.RootModule().Resources[tfNode].Primary.Attributes["time_frame"] {
				return fmt.Errorf("live timeFrame = %s, state time_frame = %s", live, s.RootModule().Resources[tfNode].Primary.Attributes["time_frame"])
			}
			return nil
		}
		if live != wantTimeFrame {
			return fmt.Errorf("live timeFrame = %s, want %s", live, wantTimeFrame)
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

// The tests that add iterations to the fixture project's default team run serially, one write to
// the iteration list of that team at a time.
//
// TestAccTeamIterationResource_basic adds a dated iteration that lies in the future to the fixture
// project's default team and asserts what the team sees, then replaces it with an iteration in the past (every
// argument forces a new resource) and asserts the dates and the time frame follow, and imports it.
func TestAccTeamIterationResource_basic(t *testing.T) {
	testutils.LockSharedObjects(t)
	futureName := testutils.GenerateResourceName()
	pastName := testutils.GenerateResourceName()
	future, past := teamIterationAccDates()
	tf := "betterado_team_iteration.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             teamIterationAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: teamIterationAccResourceConfig(futureName, pastName, future, past, "future"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttrPair(tf, "team_id", "data.betterado_team.default", "id"),
					resource.TestCheckResourceAttrPair(tf, "iteration_id", "betterado_iteration.future", "id"),
					resource.TestCheckResourceAttr(tf, "name", futureName),
					resource.TestCheckResourceAttrSet(tf, "path"),
					resource.TestCheckResourceAttr(tf, "start_date", future[0]),
					resource.TestCheckResourceAttr(tf, "finish_date", future[1]),
					resource.TestCheckResourceAttrSet(tf, "time_frame"),
					teamIterationAccCheckLive(tf, "betterado_iteration.future", ""),
				),
			},
			{
				Config:             teamIterationAccResourceConfig(futureName, pastName, future, past, "future"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: teamIterationAccResourceConfig(futureName, pastName, future, past, "past"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(tf, plancheck.ResourceActionReplace)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tf, "iteration_id", "betterado_iteration.past", "id"),
					resource.TestCheckResourceAttr(tf, "name", pastName),
					resource.TestCheckResourceAttr(tf, "start_date", past[0]),
					resource.TestCheckResourceAttr(tf, "finish_date", past[1]),
					resource.TestCheckResourceAttrSet(tf, "time_frame"),
					teamIterationAccCheckLive(tf, "betterado_iteration.past", ""),
				),
			},
			{
				Config:             teamIterationAccResourceConfig(futureName, pastName, future, past, "past"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// The service ranks the iterations of a team against each other, so adding one can
				// move the time frame of another without a change to it: the refresh must pick the
				// service's value up, not keep the one from the apply.
				Config: teamIterationAccResourceConfig(futureName, pastName, future, past, "past") + `
resource "betterado_team_iteration" "later" {
  project_id   = data.betterado_project.project.id
  team_id      = data.betterado_team.default.id
  iteration_id = betterado_iteration.future.id
  depends_on   = [betterado_team_iteration.test]
}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair("betterado_team_iteration.later", "iteration_id", "betterado_iteration.future", "id"),
					teamIterationAccCheckLive("betterado_team_iteration.later", "betterado_iteration.future", ""),
				),
			},
			{
				Config: teamIterationAccResourceConfig(futureName, pastName, future, past, "past") + `
resource "betterado_team_iteration" "later" {
  project_id   = data.betterado_project.project.id
  team_id      = data.betterado_team.default.id
  iteration_id = betterado_iteration.future.id
  depends_on   = [betterado_team_iteration.test]
}
`,
				Check: resource.ComposeTestCheckFunc(
					teamIterationAccCheckLive(tf, "betterado_iteration.past", ""),
				),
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
	testutils.LockSharedObjects(t)
	iterationName := testutils.GenerateResourceName()
	tf := "betterado_team_iteration.test"
	config := fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_team" "default" {
  project_id = data.betterado_project.project.id
  name       = "%[1]s Team"
}

resource "betterado_iteration" "test" {
  project_id = data.betterado_project.project.id
  name       = %[2]q
}

resource "betterado_team_iteration" "test" {
  project_id   = data.betterado_project.project.id
  team_id      = data.betterado_team.default.id
  iteration_id = betterado_iteration.test.id
}
`, SharedFixtureProjectName, iterationName)

	resource.Test(t, resource.TestCase{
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
						got, err := teamIterationAccLive(s, tf)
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

// TestAccTeamIterationResource_several adds three iterations to one team in a single apply, as a
// configuration that lists the sprints of a release does: Terraform creates them side by side,
// and every one must be on the team afterwards.
func TestAccTeamIterationResource_several(t *testing.T) {
	testutils.LockSharedObjects(t)
	names := []string{testutils.GenerateResourceName(), testutils.GenerateResourceName(), testutils.GenerateResourceName()}
	base := time.Now().UTC().Truncate(24*time.Hour).AddDate(6, 0, 0)
	var iterations, memberships strings.Builder
	for i, name := range names {
		start := base.AddDate(0, 0, 14*i)
		fmt.Fprintf(&iterations, `
resource "betterado_iteration" "sprint%[1]d" {
  project_id  = data.betterado_project.project.id
  name        = %[2]q
  start_date  = %[3]q
  finish_date = %[4]q
}
`, i, name, start.Format(time.RFC3339), start.AddDate(0, 0, 13).Format(time.RFC3339))
		fmt.Fprintf(&memberships, `
resource "betterado_team_iteration" "sprint%[1]d" {
  project_id   = data.betterado_project.project.id
  team_id      = data.betterado_team.default.id
  iteration_id = betterado_iteration.sprint%[1]d.id
}
`, i)
	}
	config := fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_team" "default" {
  project_id = data.betterado_project.project.id
  name       = "%[1]s Team"
}
`, SharedFixtureProjectName) + iterations.String() + memberships.String()

	checks := []resource.TestCheckFunc{}
	for i, name := range names {
		node := fmt.Sprintf("betterado_team_iteration.sprint%d", i)
		checks = append(
			checks,
			resource.TestCheckResourceAttr(node, "name", name),
			teamIterationAccCheckLive(node, fmt.Sprintf("betterado_iteration.sprint%d", i), teamIterationAccAnyTimeFrame),
		)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             teamIterationAccCheckDestroyed,
		Steps: []resource.TestStep{
			{Config: config, Check: resource.ComposeTestCheckFunc(checks...)},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}
