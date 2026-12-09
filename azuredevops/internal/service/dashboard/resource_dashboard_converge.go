package dashboard

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// dashboardConvergeConfig bounds the wait for the service to show a write.
type dashboardConvergeConfig struct {
	timeout  time.Duration
	interval time.Duration
}

// dashboardDefaultConverge is the wait after a create or update. The dashboard
// service is eventually consistent: a read straight after a write can answer
// "not found" or the previous values, and the write's own response omits
// server-computed attributes such as dashboard_scope.
var dashboardDefaultConverge dashboardConvergeConfig // zero values: the retry package's defaults

// dashboardWritten is what a write sent, to be matched by a read.
type dashboardWritten struct {
	name            string
	description     string
	refreshInterval *int
	position        *int
}

// mismatch describes the first value of d that differs from what was written,
// or "" when d shows the whole write.
func (w dashboardWritten) mismatch(d *azdodashboard.Dashboard) string {
	if d.Name == nil || *d.Name != w.name {
		return fmt.Sprintf("name is %v, want %q", dashboardDeref(d.Name), w.name)
	}
	description := ""
	if d.Description != nil {
		description = *d.Description
	}
	if description != w.description {
		return fmt.Sprintf("description is %q, want %q", description, w.description)
	}
	if w.refreshInterval != nil {
		got := 0
		if d.RefreshInterval != nil {
			got = *d.RefreshInterval
		}
		if got != *w.refreshInterval {
			return fmt.Sprintf("refresh interval is %d, want %d", got, *w.refreshInterval)
		}
	}
	if w.position != nil {
		if d.Position == nil || *d.Position != *w.position {
			return fmt.Sprintf("position is %v, want %d", dashboardDeref(d.Position), *w.position)
		}
	}
	return ""
}

func dashboardDeref[T any](v *T) any {
	if v == nil {
		return "unset"
	}
	return *v
}

// dashboardAwaitWrite reads the dashboard until it shows what was written, and
// returns what it read. A read that finds nothing yet is retried; any other
// failure is returned at once. It gives up with an error after the configured
// timeout, naming the last difference seen.
func (r *DashboardResource) dashboardAwaitWrite(ctx context.Context, model *dashboardModel, written dashboardWritten, cfg dashboardConvergeConfig) (*azdodashboard.Dashboard, error) {
	dashboardID, err := uuid.Parse(model.ID.ValueString())
	if err != nil {
		return nil, fmt.Errorf("invalid dashboard id %q: %w", model.ID.ValueString(), err)
	}
	projectID := model.ProjectID.ValueString()
	args := azdodashboard.GetDashboardArgs{Project: &projectID, DashboardId: &dashboardID}
	if dashboardTeamSet(model.TeamID) {
		args.Team = converter.String(model.TeamID.ValueString())
	}

	var last string
	dashboard, err := retry.UntilValue(ctx, retry.Options{
		What:      fmt.Sprintf("dashboard %s to show the write", dashboardID),
		Timeout:   cfg.timeout,
		Interval:  cfg.interval,
		Retryable: utils.ResponseWasNotFound,
	}, func(context.Context) (*azdodashboard.Dashboard, bool, error) {
		got, err := r.client.DashboardClient.GetDashboard(r.client.Ctx, args)
		switch {
		case err != nil && utils.ResponseWasNotFound(err):
			last = "not found"
			return nil, false, err
		case err != nil:
			return nil, false, err
		case got == nil:
			last = "empty response"
			return nil, false, nil
		}
		last = written.mismatch(got)
		return got, last == "", nil
	})
	if err != nil {
		return nil, retry.Describe(err, func(t *retry.TimeoutError) string {
			return fmt.Sprintf("dashboard %s did not show the write within %s: %s", dashboardID, t.Timeout, last)
		})
	}
	return dashboard, nil
}
