//go:build (all || resource_taskboard_card_settings) && !exclude_resource_taskboard_card_settings

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const taskboardCardSettingsTF = "betterado_taskboard_card_settings.test"

func taskboardCardSettingsHCL(teamName, cards string) string {
	return taskboardCardTeamHCL(teamName) + fmt.Sprintf(`
resource "betterado_taskboard_card_settings" "test" {
  project_id = data.betterado_project.project.id
  team_id    = betterado_team.test.id
  cards = [
%[1]s
  ]
}
`, cards)
}

// taskboardCardSettingsPrepareTeam gives the team the test created the backlog
// iteration and the team field (area path) of the fixture project's default team.
// Until a team has both the service refuses its taskboard card settings
// (TF400497, TF400499), and nothing else in the provider sets them. It writes to the
// team of this test only, which is destroyed with the test.
func taskboardCardSettingsPrepareTeam(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the client: %w", err)
		}
		project := rs.Primary.Attributes["project_id"]
		defaults, err := clients.WorkClient.GetTeamSettings(context.Background(), adowork.GetTeamSettingsArgs{
			Project: converter.String(project),
			Team:    converter.String(SharedFixtureProjectName + " Team"),
		})
		if err != nil {
			return fmt.Errorf("reading the settings of the default team: %w", err)
		}
		if defaults == nil || defaults.BacklogIteration == nil || defaults.BacklogIteration.Id == nil {
			return fmt.Errorf("the default team of the fixture project has no backlog iteration")
		}
		_, err = clients.WorkClient.UpdateTeamSettings(context.Background(), adowork.UpdateTeamSettingsArgs{
			TeamSettingsPatch: &adowork.TeamSettingsPatch{BacklogIteration: defaults.BacklogIteration.Id},
			Project:           converter.String(project),
			Team:              converter.String(rs.Primary.ID),
		})
		if err != nil {
			return fmt.Errorf("choosing the backlog iteration of team %s: %w", rs.Primary.ID, err)
		}

		fields, err := clients.WorkClient.GetTeamFieldValues(context.Background(), adowork.GetTeamFieldValuesArgs{
			Project: converter.String(project),
			Team:    converter.String(SharedFixtureProjectName + " Team"),
		})
		if err != nil {
			return fmt.Errorf("reading the team field of the default team: %w", err)
		}
		if fields == nil || fields.DefaultValue == nil || fields.Values == nil {
			return fmt.Errorf("the default team of the fixture project has no team field values")
		}
		_, err = clients.WorkClient.UpdateTeamFieldValues(context.Background(), adowork.UpdateTeamFieldValuesArgs{
			Patch:   &adowork.TeamFieldValuesPatch{DefaultValue: fields.DefaultValue, Values: fields.Values},
			Project: converter.String(project),
			Team:    converter.String(rs.Primary.ID),
		})
		if err != nil {
			return fmt.Errorf("choosing the team field of team %s: %w", rs.Primary.ID, err)
		}
		return nil
	}
}

// TestAccTaskboardCardSettings_basic sets the fields of the taskboard cards of a
// team created for the test, changes them, and destroys the team. The service
// accepts the settings with a PUT and offers no GET (it answers 405), so the
// test asserts what Terraform records and that the service accepted each write;
// it cannot read the settings back, and the resource cannot be imported.
func TestAccTaskboardCardSettings_basic(t *testing.T) {
	testutils.LockSharedObjects(t)
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	teamName := testutils.GenerateResourceName()

	first := `
    { work_item_type = "Task", field_identifier = "System.Id" },
    { work_item_type = "Task", field_identifier = "System.Title" },
    { work_item_type = "Task", field_identifier = "System.AssignedTo", display_format = "AvatarAndFullName" },
    { work_item_type = "Bug", field_identifier = "System.Title" },
    { work_item_type = "Bug", field_identifier = "System.State" },`
	second := `
    { work_item_type = "Task", field_identifier = "System.Title" },
    { work_item_type = "Task", field_identifier = "System.State" },
    { work_item_type = "Task", field_identifier = "System.AssignedTo", display_format = "FullName" },
    { work_item_type = "Bug", field_identifier = "System.Title" },`

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             taskboardCardCheckTeamDestroyed,
		Steps: []resource.TestStep{
			{
				// The team first, so it can be given a backlog iteration and a team field.
				Config: taskboardCardTeamHCL(teamName),
				Check:  taskboardCardSettingsPrepareTeam("betterado_team.test"),
			},
			{
				Config: taskboardCardSettingsHCL(teamName, first),
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr(taskboardCardSettingsTF, "id", regexp.MustCompile(`^[0-9a-f-]{36}/[0-9a-f-]{36}$`)),
					resource.TestCheckResourceAttrPair(taskboardCardSettingsTF, "team_id", "betterado_team.test", "id"),
					resource.TestCheckResourceAttr(taskboardCardSettingsTF, "cards.#", "5"),
					resource.TestCheckResourceAttr(taskboardCardSettingsTF, "cards.0.work_item_type", "Task"),
					resource.TestCheckResourceAttr(taskboardCardSettingsTF, "cards.0.field_identifier", "System.Id"),
					resource.TestCheckResourceAttr(taskboardCardSettingsTF, "cards.2.field_identifier", "System.AssignedTo"),
					resource.TestCheckResourceAttr(taskboardCardSettingsTF, "cards.2.display_format", "AvatarAndFullName"),
					resource.TestCheckResourceAttr(taskboardCardSettingsTF, "cards.4.work_item_type", "Bug"),
					resource.TestCheckResourceAttr(taskboardCardSettingsTF, "cards.4.field_identifier", "System.State"),
				),
			},
			{
				// Idempotency: with no read the plan is the state.
				Config:             taskboardCardSettingsHCL(teamName, first),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: taskboardCardSettingsHCL(teamName, second),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(taskboardCardSettingsTF, "cards.#", "4"),
					resource.TestCheckResourceAttr(taskboardCardSettingsTF, "cards.1.field_identifier", "System.State"),
					resource.TestCheckResourceAttr(taskboardCardSettingsTF, "cards.2.display_format", "FullName"),
					resource.TestCheckResourceAttr(taskboardCardSettingsTF, "cards.3.field_identifier", "System.Title"),
				),
			},
		},
	})
}

// TestAccTaskboardCardSettings_rejectsACardWithoutATitle expects the plan-time
// refusal of a work item type whose fields leave out System.Title.
func TestAccTaskboardCardSettings_rejectsACardWithoutATitle(t *testing.T) {
	testutils.LockSharedObjects(t)
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: taskboardCardSettingsHCL(testutils.GenerateResourceName(),
					`    { work_item_type = "Task", field_identifier = "System.Id" },`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)do not include System\.Title`),
			},
		},
	})
}
