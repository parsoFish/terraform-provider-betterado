package dashboard

import (
	"context"
	"fmt"
	"time"

	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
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
	deadline := time.Now().Add(timeout)
	lacking := "the group was not found"
	for {
		group, err := read(ctx)
		switch {
		case err == nil:
			ok, why := dashboardGroupReflects(group, wanted)
			if ok {
				return group, nil
			}
			lacking = why
		case utils.ResponseWasNotFound(err):
			lacking = "the group was not found"
		default:
			return nil, err
		}

		if !time.Now().Add(interval).Before(deadline) {
			return nil, fmt.Errorf("the service still does not show what was written after %s: %s", timeout, lacking)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(interval):
		}
	}
}
