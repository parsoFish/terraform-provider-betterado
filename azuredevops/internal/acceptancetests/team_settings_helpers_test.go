//go:build all || resource_team_settings || data_team_settings

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// teamSettingsAccLive reads the settings of the team the test created straight from the API.
func teamSettingsAccLive(s *terraform.State, tfNode string) (*work.TeamSetting, string, error) {
	rs, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return nil, "", fmt.Errorf("resource %s not found in state", tfNode)
	}
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return nil, "", fmt.Errorf("building the client: %w", err)
	}
	projectID, teamID := rs.Primary.Attributes["project_id"], rs.Primary.Attributes["team_id"]
	got, err := clients.WorkClient.GetTeamSettings(context.Background(), work.GetTeamSettingsArgs{
		Project: converter.String(projectID),
		Team:    converter.String(teamID),
	})
	if err != nil {
		return nil, "", fmt.Errorf("reading the settings of team %s: %w", teamID, err)
	}
	url := fmt.Sprintf("%s/%s/%s/_apis/work/teamsettings?api-version=7.1-preview.1",
		strings.TrimSuffix(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, teamID)
	return got, url, nil
}

// checkTeamSettingsTeamDestroyed asserts that the teams of the test are gone. The settings of a
// team have no delete of their own: they leave with the team (a team deleted from the project
// list is the authority; a GET by id keeps serving it for minutes).
func checkTeamSettingsTeamDestroyed(s *terraform.State) error {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return fmt.Errorf("building the client: %w", err)
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_team" {
			continue
		}
		projectID, teamID := rs.Primary.Attributes["project_id"], rs.Primary.ID
		err := testutils.EventuallyGone(func() error {
			teams, listErr := clients.CoreClient.GetTeams(context.Background(), adocore.GetTeamsArgs{
				ProjectId: converter.String(projectID),
				Top:       converter.Int(1000),
			})
			if listErr != nil {
				return fmt.Errorf("listing the teams of project %s: %w", projectID, listErr)
			}
			if teams != nil {
				for _, team := range *teams {
					if team.Id != nil && strings.EqualFold(team.Id.String(), teamID) {
						return fmt.Errorf("team %s is still listed in project %s", teamID, projectID)
					}
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// checkTeamSettingsDataSourceLive compares the data source's attributes with the service.
func checkTeamSettingsDataSourceLive(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got, url, err := teamSettingsAccLive(s, tfNode)
		if err != nil {
			return err
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-team-settings", url, got)
		if got.BugsBehavior == nil || teamSettingsAccAttr(s, tfNode, "bugs_behavior") != string(*got.BugsBehavior) {
			return fmt.Errorf("bugs_behavior = %q, live = %v", teamSettingsAccAttr(s, tfNode, "bugs_behavior"), got.BugsBehavior)
		}
		if got.BacklogVisibilities == nil || teamSettingsAccAttr(s, tfNode, "backlog_visibilities.%") != fmt.Sprint(len(*got.BacklogVisibilities)) {
			return fmt.Errorf("backlog_visibilities.%% = %q, live = %v", teamSettingsAccAttr(s, tfNode, "backlog_visibilities.%"), got.BacklogVisibilities)
		}
		if got.WorkingDays == nil || teamSettingsAccAttr(s, tfNode, "working_days.#") != fmt.Sprint(len(*got.WorkingDays)) {
			return fmt.Errorf("working_days.# = %q, live = %v", teamSettingsAccAttr(s, tfNode, "working_days.#"), got.WorkingDays)
		}
		if got.DefaultIterationMacro != nil && teamSettingsAccAttr(s, tfNode, "default_iteration_macro") != *got.DefaultIterationMacro {
			return fmt.Errorf("default_iteration_macro = %q, live = %q", teamSettingsAccAttr(s, tfNode, "default_iteration_macro"), *got.DefaultIterationMacro)
		}
		return nil
	}
}

// teamSettingsAccAttr is the flat-map value of an attribute of the resource at tfNode.
func teamSettingsAccAttr(s *terraform.State, tfNode, key string) string {
	rs, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return ""
	}
	return rs.Primary.Attributes[key]
}
