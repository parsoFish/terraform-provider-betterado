//go:build (all || resource_team_settings) && !exclude_resource_team_settings

package acceptancetests

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// hclTeamSettingsFixture is the team and the iteration the settings tests share. The team is
// new, so no other test shares its settings, and the iteration is a node of its own to point the
// backlog and the default iteration at.
func hclTeamSettingsFixture(teamName, iterationName string) string {
	return fmt.Sprintf(`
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
`, SharedFixtureProjectName, teamName, iterationName)
}

func hclTeamSettingsResource(teamName, iterationName, body string) string {
	return hclTeamSettingsFixture(teamName, iterationName) + fmt.Sprintf(`
resource "betterado_team_settings" "test" {
  project_id = data.betterado_project.project.id
  team_id    = betterado_team.test.id
%s
}
`, body)
}

// checkTeamSettingsLive asserts what the service holds against the wanted values. A value the
// caller leaves empty is not compared.
func checkTeamSettingsLive(tfNode, bugs string, days []string, visibilities map[string]bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got, url, err := teamSettingsAccLive(s, tfNode)
		if err != nil {
			return err
		}
		_ = testutils.CaptureLiveEvidence("acceptance-resource-team-settings", url, got)
		if bugs != "" && (got.BugsBehavior == nil || string(*got.BugsBehavior) != bugs) {
			return fmt.Errorf("live bugsBehavior = %v, want %q", got.BugsBehavior, bugs)
		}
		if days != nil {
			live := []string{}
			if got.WorkingDays != nil {
				live = append(live, *got.WorkingDays...)
			}
			sort.Strings(live)
			want := append([]string{}, days...)
			sort.Strings(want)
			if strings.Join(live, ",") != strings.Join(want, ",") {
				return fmt.Errorf("live workingDays = %v, want %v", live, want)
			}
		}
		for key, want := range visibilities {
			if got.BacklogVisibilities == nil {
				return fmt.Errorf("live backlogVisibilities is empty, want %s=%t", key, want)
			}
			if have, ok := (*got.BacklogVisibilities)[key]; !ok || have != want {
				return fmt.Errorf("live backlogVisibilities[%s] = %t (present %t), want %t", key, have, ok, want)
			}
		}
		return nil
	}
}

// checkTeamSettingsLiveIteration asserts the live backlog and default iteration ids against the
// iteration resource of the test, when wanted.
func checkTeamSettingsLiveIteration(tfNode, backlogFrom, defaultFrom, wantMacro string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got, _, err := teamSettingsAccLive(s, tfNode)
		if err != nil {
			return err
		}
		if backlogFrom != "" {
			it, ok := s.RootModule().Resources[backlogFrom]
			if !ok {
				return fmt.Errorf("resource %s not found in state", backlogFrom)
			}
			if got.BacklogIteration == nil || got.BacklogIteration.Id == nil || !strings.EqualFold(got.BacklogIteration.Id.String(), it.Primary.ID) {
				return fmt.Errorf("live backlogIteration = %+v, want %s", got.BacklogIteration, it.Primary.ID)
			}
		}
		if defaultFrom != "" {
			it, ok := s.RootModule().Resources[defaultFrom]
			if !ok {
				return fmt.Errorf("resource %s not found in state", defaultFrom)
			}
			if got.DefaultIteration == nil || got.DefaultIteration.Id == nil || !strings.EqualFold(got.DefaultIteration.Id.String(), it.Primary.ID) {
				return fmt.Errorf("live defaultIteration = %+v, want %s", got.DefaultIteration, it.Primary.ID)
			}
		}
		if wantMacro != "" && (got.DefaultIterationMacro == nil || *got.DefaultIterationMacro != wantMacro) {
			return fmt.Errorf("live defaultIterationMacro = %v, want %q", got.DefaultIterationMacro, wantMacro)
		}
		return nil
	}
}

// teamSettingsAccImportID is the "<project_id>/<team_id>" import address of the settings.
func teamSettingsAccImportID(tfNode string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return "", fmt.Errorf("resource %s not found in state", tfNode)
		}
		return rs.Primary.Attributes["project_id"] + "/" + rs.Primary.Attributes["team_id"], nil
	}
}

// TestAccTeamSettingsResource_basic sets every writable attribute of the settings of a new team
// to a value that is not the default, changes them, and imports them.
func TestAccTeamSettingsResource_basic(t *testing.T) {
	teamName := testutils.GenerateResourceName()
	iterationName := testutils.GenerateResourceName()
	tf := "betterado_team_settings.test"

	first := `
  bugs_behavior        = "off"
  working_days         = ["monday", "tuesday", "wednesday", "thursday"]
  backlog_iteration_id = betterado_iteration.test.id
  default_iteration_id = betterado_iteration.test.id
  backlog_visibilities = {
    "Microsoft.EpicCategory"        = true
    "Microsoft.FeatureCategory"     = false
    "Microsoft.RequirementCategory" = true
  }`
	second := `
  bugs_behavior           = "asRequirements"
  working_days            = ["monday", "wednesday", "saturday"]
  backlog_iteration_id    = betterado_iteration.test.id
  default_iteration_macro = "@currentIteration"
  backlog_visibilities = {
    "Microsoft.EpicCategory"        = false
    "Microsoft.FeatureCategory"     = true
    "Microsoft.RequirementCategory" = true
  }`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTeamSettingsTeamDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTeamSettingsResource(teamName, iterationName, first),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttrPair(tf, "team_id", "betterado_team.test", "id"),
					resource.TestCheckResourceAttr(tf, "bugs_behavior", "off"),
					resource.TestCheckResourceAttr(tf, "working_days.#", "4"),
					resource.TestCheckTypeSetElemAttr(tf, "working_days.*", "thursday"),
					resource.TestCheckResourceAttr(tf, "backlog_visibilities.%", "3"),
					resource.TestCheckResourceAttr(tf, "backlog_visibilities.Microsoft.EpicCategory", "true"),
					resource.TestCheckResourceAttr(tf, "backlog_visibilities.Microsoft.FeatureCategory", "false"),
					resource.TestCheckResourceAttr(tf, "backlog_visibilities.Microsoft.RequirementCategory", "true"),
					resource.TestCheckResourceAttrPair(tf, "backlog_iteration_id", "betterado_iteration.test", "id"),
					resource.TestCheckResourceAttr(tf, "backlog_iteration_name", iterationName),
					resource.TestCheckResourceAttrSet(tf, "backlog_iteration_path"),
					resource.TestCheckResourceAttrPair(tf, "default_iteration_id", "betterado_iteration.test", "id"),
					resource.TestCheckResourceAttr(tf, "default_iteration_name", iterationName),
					resource.TestCheckResourceAttrSet(tf, "default_iteration_path"),
					checkTeamSettingsLive(tf, "off", []string{"monday", "tuesday", "wednesday", "thursday"}, map[string]bool{
						"Microsoft.EpicCategory": true, "Microsoft.FeatureCategory": false, "Microsoft.RequirementCategory": true,
					}),
					checkTeamSettingsLiveIteration(tf, "betterado_iteration.test", "betterado_iteration.test", ""),
				),
			},
			{
				Config:             hclTeamSettingsResource(teamName, iterationName, first),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclTeamSettingsResource(teamName, iterationName, second),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(tf, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "bugs_behavior", "asRequirements"),
					resource.TestCheckResourceAttr(tf, "working_days.#", "3"),
					resource.TestCheckTypeSetElemAttr(tf, "working_days.*", "saturday"),
					resource.TestCheckResourceAttr(tf, "backlog_visibilities.Microsoft.EpicCategory", "false"),
					resource.TestCheckResourceAttr(tf, "backlog_visibilities.Microsoft.FeatureCategory", "true"),
					resource.TestCheckResourceAttr(tf, "default_iteration_macro", "@currentIteration"),
					// A new team has no current iteration, so the macro resolves to none.
					resource.TestCheckNoResourceAttr(tf, "default_iteration_id"),
					resource.TestCheckNoResourceAttr(tf, "default_iteration_name"),
					checkTeamSettingsLive(tf, "asRequirements", []string{"monday", "wednesday", "saturday"}, map[string]bool{
						"Microsoft.EpicCategory": false, "Microsoft.FeatureCategory": true,
					}),
					checkTeamSettingsLiveIteration(tf, "betterado_iteration.test", "", "@currentIteration"),
				),
			},
			{
				Config:             hclTeamSettingsResource(teamName, iterationName, second),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: teamSettingsAccImportID(tf),
			},
		},
	})
}

// TestAccTeamSettingsResource_restoresOnDestroy proves that destroying the resource puts the
// settings of the team back to what they were before the resource: the team stays, only the
// settings resource is removed in the last step, and the live settings must be the first ones.
func TestAccTeamSettingsResource_restoresOnDestroy(t *testing.T) {
	teamName := testutils.GenerateResourceName()
	iterationName := testutils.GenerateResourceName()
	tf := "betterado_team_settings.test"

	var original *work.TeamSetting
	record := func(s *terraform.State) error {
		got, _, err := teamSettingsAccLive(s, "betterado_team.test")
		original = got
		return err
	}
	restored := func(s *terraform.State) error {
		got, _, err := teamSettingsAccLive(s, "betterado_team.test")
		if err != nil {
			return err
		}
		if original == nil || original.BugsBehavior == nil || got.BugsBehavior == nil || *got.BugsBehavior != *original.BugsBehavior {
			return fmt.Errorf("live bugsBehavior = %v after the destroy, want %v", got.BugsBehavior, original)
		}
		if original.WorkingDays == nil || got.WorkingDays == nil || len(*got.WorkingDays) != len(*original.WorkingDays) {
			return fmt.Errorf("live workingDays = %v after the destroy, want %v", got.WorkingDays, original.WorkingDays)
		}
		for key, want := range *original.BacklogVisibilities {
			if have := (*got.BacklogVisibilities)[key]; have != want {
				return fmt.Errorf("live backlogVisibilities[%s] = %t after the destroy, want %t", key, have, want)
			}
		}
		if got.DefaultIterationMacro == nil || original.DefaultIterationMacro == nil || *got.DefaultIterationMacro != *original.DefaultIterationMacro {
			return fmt.Errorf("live defaultIterationMacro = %v after the destroy, want %v", got.DefaultIterationMacro, original.DefaultIterationMacro)
		}
		return nil
	}

	settings := `
  bugs_behavior           = "off"
  working_days            = ["saturday", "sunday"]
  backlog_iteration_id    = betterado_iteration.test.id
  default_iteration_id    = betterado_iteration.test.id
  backlog_visibilities    = { "Microsoft.EpicCategory" = true }`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTeamSettingsTeamDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTeamSettingsFixture(teamName, iterationName),
				Check:  resource.ComposeTestCheckFunc(record),
			},
			{
				Config: hclTeamSettingsResource(teamName, iterationName, settings),
				Check: resource.ComposeTestCheckFunc(
					checkTeamSettingsLive(tf, "off", []string{"saturday", "sunday"}, map[string]bool{"Microsoft.EpicCategory": true}),
				),
			},
			{
				Config: hclTeamSettingsFixture(teamName, iterationName),
				Check:  resource.ComposeTestCheckFunc(restored),
			},
		},
	})
}
