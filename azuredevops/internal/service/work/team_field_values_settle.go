package work

import (
	"context"
	"fmt"
	"time"

	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// teamFieldValuesSettleConfig bounds how long a write waits for the service's reads
// to show it. The service is eventually consistent after a PATCH of the team field
// values: a read issued straight after can still answer as it did before.
type teamFieldValuesSettleConfig struct {
	timeout     time.Duration
	interval    time.Duration
	stableReads int
}

var teamFieldValuesDefaultSettle = teamFieldValuesSettleConfig{
	timeout:     60 * time.Second,
	interval:    time.Second,
	stableReads: 2,
}

// teamFieldValuesGet reads the area paths of one team.
func teamFieldValuesGet(ctx context.Context, c *client.AggregatedClient, projectID, teamID string) (*adowork.TeamFieldValues, error) {
	return c.WorkClient.GetTeamFieldValues(ctx, adowork.GetTeamFieldValuesArgs{
		Project: converter.String(projectID),
		Team:    converter.String(teamID),
	})
}

// teamFieldValuesPatch writes the area paths of one team and returns the service's answer.
func teamFieldValuesPatch(ctx context.Context, c *client.AggregatedClient, projectID, teamID string, patch *adowork.TeamFieldValuesPatch) (*adowork.TeamFieldValues, error) {
	return c.WorkClient.UpdateTeamFieldValues(ctx, adowork.UpdateTeamFieldValuesArgs{
		Project: converter.String(projectID),
		Team:    converter.String(teamID),
		Patch:   patch,
	})
}

// teamFieldValuesSettle reads the team field values until stableReads reads in a row
// match the patch, and returns the last read. A read that does not match yet, and a
// 404, are the service not showing the write yet and are retried until the timeout;
// any other error is returned at once.
func teamFieldValuesSettle(ctx context.Context, c *client.AggregatedClient, cfg teamFieldValuesSettleConfig, projectID, teamID string, want *adowork.TeamFieldValuesPatch) (*adowork.TeamFieldValues, error) {
	deadline := time.Now().Add(cfg.timeout)
	stable := 0
	for {
		got, err := teamFieldValuesGet(ctx, c, projectID, teamID)
		switch {
		case err == nil && teamFieldValuesMatches(got, want):
			stable++
			if stable >= cfg.stableReads {
				return got, nil
			}
		case err == nil || utils.ResponseWasNotFound(err):
			stable = 0
		default:
			return nil, fmt.Errorf("reading the area paths of team %s after the write: %w", teamID, err)
		}
		if !time.Now().Add(cfg.interval).Before(deadline) {
			return nil, fmt.Errorf("the area paths of team %s did not show the write within %s", teamID, cfg.timeout)
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("waiting for the area paths of team %s to show the write: %w", teamID, ctx.Err())
		case <-time.After(cfg.interval):
		}
	}
}
