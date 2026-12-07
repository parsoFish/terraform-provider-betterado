package work

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// teamIterationSettleConfig bounds how long a write waits for the service's reads
// to show it. The service is eventually consistent after a POST or a DELETE of a
// team iteration: a read issued straight after can still answer as it did before.
type teamIterationSettleConfig struct {
	timeout     time.Duration
	interval    time.Duration
	stableReads int
}

var teamIterationDefaultSettle = teamIterationSettleConfig{
	timeout:     60 * time.Second,
	interval:    time.Second,
	stableReads: 2,
}

// teamIterationGet reads one iteration of a team.
func teamIterationGet(ctx context.Context, c *client.AggregatedClient, projectID, teamID string, iterationID uuid.UUID) (*adowork.TeamSettingsIteration, error) {
	return c.WorkClient.GetTeamIteration(ctx, adowork.GetTeamIterationArgs{
		Project: converter.String(projectID),
		Team:    converter.String(teamID),
		Id:      &iterationID,
	})
}

// teamIterationSettleVisible reads the team iteration until stableReads reads in a
// row return it, and returns the last read. A 404 is the service not showing the
// write yet and is retried until the timeout; any other error is returned at once.
func teamIterationSettleVisible(ctx context.Context, c *client.AggregatedClient, cfg teamIterationSettleConfig, projectID, teamID string, iterationID uuid.UUID) (*adowork.TeamSettingsIteration, error) {
	deadline := time.Now().Add(cfg.timeout)
	stable := 0
	for {
		got, err := teamIterationGet(ctx, c, projectID, teamID, iterationID)
		switch {
		case err == nil:
			stable++
			if stable >= cfg.stableReads {
				return got, nil
			}
		case utils.ResponseWasNotFound(err):
			stable = 0
		default:
			return nil, fmt.Errorf("reading iteration %s of team %s after the write: %w", iterationID, teamID, err)
		}
		if !time.Now().Add(cfg.interval).Before(deadline) {
			return nil, fmt.Errorf("iteration %s of team %s was not visible within %s of the write", iterationID, teamID, cfg.timeout)
		}
		if err := teamIterationSleep(ctx, cfg.interval, "the iteration to show the write"); err != nil {
			return nil, err
		}
	}
}

// teamIterationSettleGone reads the team iteration until stableReads reads in a row
// answer 404. Any other error, and an iteration still served at the timeout, is
// returned.
func teamIterationSettleGone(ctx context.Context, c *client.AggregatedClient, cfg teamIterationSettleConfig, projectID, teamID string, iterationID uuid.UUID) error {
	deadline := time.Now().Add(cfg.timeout)
	stable := 0
	for {
		_, err := teamIterationGet(ctx, c, projectID, teamID, iterationID)
		switch {
		case err == nil:
			stable = 0
		case utils.ResponseWasNotFound(err):
			stable++
			if stable >= cfg.stableReads {
				return nil
			}
		default:
			return fmt.Errorf("reading iteration %s of team %s after the delete: %w", iterationID, teamID, err)
		}
		if !time.Now().Add(cfg.interval).Before(deadline) {
			return fmt.Errorf("iteration %s of team %s was still served %s after the delete", iterationID, teamID, cfg.timeout)
		}
		if err := teamIterationSleep(ctx, cfg.interval, "the iteration to leave the team"); err != nil {
			return err
		}
	}
}

func teamIterationSleep(ctx context.Context, interval time.Duration, waitingFor string) error {
	select {
	case <-ctx.Done():
		return fmt.Errorf("waiting for %s: %w", waitingFor, ctx.Err())
	case <-time.After(interval):
		return nil
	}
}
