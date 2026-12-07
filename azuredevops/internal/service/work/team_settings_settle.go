package work

import (
	"context"
	"fmt"
	"time"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// teamSettingsSettleConfig bounds how long a write waits for the service's reads
// to show it. The service is eventually consistent after a PATCH: a read issued
// straight after can still return the settings as they were.
type teamSettingsSettleConfig struct {
	timeout     time.Duration
	interval    time.Duration
	stableReads int
}

var teamSettingsDefaultSettle = teamSettingsSettleConfig{
	timeout:     60 * time.Second,
	interval:    time.Second,
	stableReads: 2,
}

// teamSettingsSettle reads the team's settings until stableReads reads in a row
// show the patch, and returns the last read. It fails with the last difference
// when the service has not shown the write within the timeout, and with the
// service's own error when a read fails.
func (r *TeamSettingsResource) teamSettingsSettle(ctx context.Context, projectID, teamID string, patch *work.TeamSettingsPatch) (*work.TeamSetting, error) {
	cfg := r.settle
	deadline := time.Now().Add(cfg.timeout)
	stable := 0
	lastDifference := ""
	for {
		got, err := r.client.WorkClient.GetTeamSettings(ctx, work.GetTeamSettingsArgs{
			Project: converter.String(projectID),
			Team:    converter.String(teamID),
		})
		if err != nil {
			return nil, fmt.Errorf("reading the settings of team %s after the write: %w", teamID, err)
		}
		difference := teamSettingsDifference(patch, got)
		if difference == "" {
			stable++
			if stable >= cfg.stableReads {
				return got, nil
			}
		} else {
			stable = 0
			lastDifference = difference
		}
		if !time.Now().Add(cfg.interval).Before(deadline) {
			if lastDifference == "" {
				lastDifference = "reads kept flipping between the old and the new value"
			}
			return nil, fmt.Errorf("the settings of team %s did not show the write within %s: %s", teamID, cfg.timeout, lastDifference)
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("waiting for the settings of team %s to show the write: %w", teamID, ctx.Err())
		case <-time.After(cfg.interval):
		}
	}
}
