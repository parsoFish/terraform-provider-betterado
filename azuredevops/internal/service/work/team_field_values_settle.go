package work

import (
	"context"
	"fmt"

	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

var teamFieldValuesDefaultSettle = teamFieldValuesSettleConfig{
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
	o := cfg.options(fmt.Sprintf("the area paths of team %s to show the write", teamID))
	o.Retryable = utils.ResponseWasNotFound
	settled, err := retry.UntilValue(ctx, o, func(ctx context.Context) (*adowork.TeamFieldValues, bool, error) {
		got, err := teamFieldValuesGet(ctx, c, projectID, teamID)
		if err != nil {
			return nil, false, err
		}
		return got, teamFieldValuesMatches(got, want), nil
	})
	if err != nil {
		if retry.IsTimeout(err) {
			return nil, retry.Describe(err, func(timeout *retry.TimeoutError) string {
				return fmt.Sprintf("the area paths of team %s did not show the write within %s", teamID, timeout.Timeout)
			})
		}
		return nil, fmt.Errorf("reading the area paths of team %s after the write: %w", teamID, err)
	}
	return settled, nil
}
