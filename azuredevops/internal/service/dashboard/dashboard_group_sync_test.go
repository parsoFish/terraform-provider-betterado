//go:build all || dashboard

package dashboard

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func dashboardGroupTestNotFound() error {
	status := http.StatusNotFound
	message := "the team does not exist"
	return azuredevops.WrappedError{StatusCode: &status, Message: &message}
}

func dashboardGroupTestWanted() map[string]dashboardGroupWanted {
	name, position := "new", 2
	return map[string]dashboardGroupWanted{dashboardGroupTestIDA: {name: &name, position: &position}}
}

func TestDashboardGroupAwait_WaitsOutStaleReads(t *testing.T) {
	stale := dashboardGroupTestGroup(dashboardGroupTestEntry(dashboardGroupTestIDA, "old", 1))
	fresh := dashboardGroupTestGroup(dashboardGroupTestEntry(dashboardGroupTestIDA, "new", 2))
	reads := 0
	read := func(context.Context) (*azdodashboard.DashboardGroup, error) {
		reads++
		if reads < 3 {
			return stale, nil
		}
		return fresh, nil
	}

	got, err := dashboardGroupAwait(context.Background(), read, dashboardGroupTestWanted(), time.Millisecond, time.Second)
	require.NoError(t, err)
	assert.Equal(t, 3, reads)
	assert.Equal(t, fresh, got)
}

func TestDashboardGroupAwait_WaitsOutNotFound(t *testing.T) {
	fresh := dashboardGroupTestGroup(dashboardGroupTestEntry(dashboardGroupTestIDA, "new", 2))
	reads := 0
	read := func(context.Context) (*azdodashboard.DashboardGroup, error) {
		reads++
		if reads < 2 {
			return nil, dashboardGroupTestNotFound()
		}
		return fresh, nil
	}

	_, err := dashboardGroupAwait(context.Background(), read, dashboardGroupTestWanted(), time.Millisecond, time.Second)
	require.NoError(t, err)
}

func TestDashboardGroupAwait_TimesOutWithWhatWasLacking(t *testing.T) {
	stale := dashboardGroupTestGroup(dashboardGroupTestEntry(dashboardGroupTestIDA, "old", 1))
	read := func(context.Context) (*azdodashboard.DashboardGroup, error) { return stale, nil }

	_, err := dashboardGroupAwait(context.Background(), read, dashboardGroupTestWanted(), time.Millisecond, 20*time.Millisecond)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "still does not show what was written")
	assert.Contains(t, err.Error(), `not yet named "new"`)
}

func TestDashboardGroupAwait_ReturnsOtherErrorsAtOnce(t *testing.T) {
	boom := errors.New("boom")
	reads := 0
	read := func(context.Context) (*azdodashboard.DashboardGroup, error) {
		reads++
		return nil, boom
	}

	_, err := dashboardGroupAwait(context.Background(), read, dashboardGroupTestWanted(), time.Millisecond, time.Second)
	require.ErrorIs(t, err, boom)
	assert.Equal(t, 1, reads)
}

func TestDashboardGroupAwait_StopsWhenTheContextEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	stale := dashboardGroupTestGroup(dashboardGroupTestEntry(dashboardGroupTestIDA, "old", 1))
	read := func(context.Context) (*azdodashboard.DashboardGroup, error) {
		cancel()
		return stale, nil
	}

	_, err := dashboardGroupAwait(ctx, read, dashboardGroupTestWanted(), time.Hour, 2*time.Hour)
	require.ErrorIs(t, err, context.Canceled)
}
