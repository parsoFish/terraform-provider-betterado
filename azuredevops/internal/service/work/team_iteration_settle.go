package work

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

var teamIterationDefaultSettle = teamIterationSettleConfig{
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
	o := cfg.options("the iteration to show the write")
	o.Retryable = utils.ResponseWasNotFound
	got, err := retry.UntilValue(ctx, o, func(ctx context.Context) (*adowork.TeamSettingsIteration, bool, error) {
		got, err := teamIterationGet(ctx, c, projectID, teamID, iterationID)
		if err != nil && !utils.ResponseWasNotFound(err) {
			return nil, false, fmt.Errorf("reading iteration %s of team %s after the write: %w", iterationID, teamID, err)
		}
		return got, err == nil, err
	})
	if err != nil {
		return nil, retry.Describe(err, func(timeout *retry.TimeoutError) string {
			return fmt.Sprintf("iteration %s of team %s was not visible within %s of the write", iterationID, teamID, timeout.Timeout)
		})
	}
	return got, nil
}

// teamIterationSettleGone reads the team iteration until stableReads reads in a row
// answer 404. Any other error, and an iteration still served at the timeout, is
// returned.
func teamIterationSettleGone(ctx context.Context, c *client.AggregatedClient, cfg teamIterationSettleConfig, projectID, teamID string, iterationID uuid.UUID) error {
	err := retry.UntilGone(ctx, cfg.options("the iteration to leave the team"), func(ctx context.Context) (bool, error) {
		_, err := teamIterationGet(ctx, c, projectID, teamID, iterationID)
		switch {
		case err == nil:
			return true, nil
		case utils.ResponseWasNotFound(err):
			return false, nil
		}
		return false, fmt.Errorf("reading iteration %s of team %s after the delete: %w", iterationID, teamID, err)
	})
	return retry.Describe(err, func(timeout *retry.TimeoutError) string {
		return fmt.Sprintf("iteration %s of team %s was still served %s after the delete", iterationID, teamID, timeout.Timeout)
	})
}
