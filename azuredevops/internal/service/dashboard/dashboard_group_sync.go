package dashboard

import (
	"context"
	"fmt"
	"time"

	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

const (
	// dashboardGroupAwaitTimeout bounds the wait for a write to show in a read.
	dashboardGroupAwaitTimeout = 90 * time.Second
	// dashboardGroupAwaitInterval is the pause between those reads.
	dashboardGroupAwaitInterval = 2 * time.Second
)

// dashboardGroupAwait reads the group until it shows everything wanted. The service is eventually
// consistent after a write, so a read straight after the write can answer the old names and positions.
// A not-found answer is waited out the same way; any other error is returned. The wait stops when ctx
// ends and gives up after timeout with an error that says what the last read still lacked.
func dashboardGroupAwait(
	ctx context.Context,
	read func(context.Context) (*azdodashboard.DashboardGroup, error),
	wanted map[string]dashboardGroupWanted,
	interval, timeout time.Duration,
) (*azdodashboard.DashboardGroup, error) {
	var lacking string
	group, err := retry.UntilValue(ctx, retry.Options{
		What:      "the dashboard group to show what was written",
		Timeout:   timeout,
		Interval:  interval,
		Retryable: utils.ResponseWasNotFound,
	}, func(ctx context.Context) (*azdodashboard.DashboardGroup, bool, error) {
		group, err := read(ctx)
		if err != nil {
			lacking = "the group was not found"
			return nil, false, err
		}
		ok, why := dashboardGroupReflects(group, wanted)
		lacking = why
		return group, ok, nil
	})
	if err != nil {
		return nil, retry.Describe(err, func(t *retry.TimeoutError) string {
			return fmt.Sprintf("the service still does not show what was written after %s: %s", t.Timeout, lacking)
		})
	}
	return group, nil
}
