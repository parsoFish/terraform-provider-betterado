package work

import (
	"context"
	"fmt"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

var teamSettingsDefaultSettle = teamSettingsSettleConfig{
	stableReads: 2,
}

// teamSettingsSettle reads the team's settings until stableReads reads in a row
// show the patch, and returns the last read. It fails with the last difference
// when the service has not shown the write within the timeout, and with the
// service's own error when a read fails.
func (r *TeamSettingsResource) teamSettingsSettle(ctx context.Context, projectID, teamID string, patch *work.TeamSettingsPatch) (*work.TeamSetting, error) {
	cfg := r.settle
	var settled *work.TeamSetting
	err := retry.UntilDiff(ctx, cfg.options(fmt.Sprintf("the settings of team %s to show the write", teamID)), func(ctx context.Context) (string, error) {
		got, err := r.client.WorkClient.GetTeamSettings(ctx, work.GetTeamSettingsArgs{
			Project: converter.String(projectID),
			Team:    converter.String(teamID),
		})
		if err != nil {
			return "", fmt.Errorf("reading the settings of team %s after the write: %w", teamID, err)
		}
		settled = got
		return teamSettingsDifference(patch, got), nil
	})
	if err != nil {
		return nil, retry.Describe(err, func(timeout *retry.TimeoutError) string {
			difference := timeout.LastState
			if difference == "" {
				difference = "reads kept flipping between the old and the new value"
			}
			return fmt.Sprintf("the settings of team %s did not show the write within %s: %s", teamID, timeout.Timeout, difference)
		})
	}
	return settled, nil
}
