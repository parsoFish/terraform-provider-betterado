package dashboard

import (
	"context"
	"fmt"
	"sync"

	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// dashboardWidgetSettleTimeout bounds how long a write waits for a read to show it.
var dashboardWidgetSettleTimeout = retry.DefaultTimeout

// dashboardWidgetMismatch names the first attribute of the widget the service holds
// that differs from the body that was written, or "" when the read reflects the write.
// Only what the body sets is compared: the service defaults and derives the rest.
func dashboardWidgetMismatch(got, want *azdodashboard.Widget) string {
	if want.Name != nil && (got.Name == nil || *got.Name != *want.Name) {
		return "name"
	}
	if want.Position != nil {
		if want.Position.Row != nil && (got.Position == nil || got.Position.Row == nil || *got.Position.Row != *want.Position.Row) {
			return "position_row"
		}
		if want.Position.Column != nil && (got.Position == nil || got.Position.Column == nil || *got.Position.Column != *want.Position.Column) {
			return "position_column"
		}
	}
	if want.Size != nil {
		if want.Size.RowSpan != nil && (got.Size == nil || got.Size.RowSpan == nil || *got.Size.RowSpan != *want.Size.RowSpan) {
			return "size_row_span"
		}
		if want.Size.ColumnSpan != nil && (got.Size == nil || got.Size.ColumnSpan == nil || *got.Size.ColumnSpan != *want.Size.ColumnSpan) {
			return "size_column_span"
		}
	}
	if want.Settings != nil && (got.Settings == nil || !dashboardWidgetJSONEqual(*got.Settings, *want.Settings)) {
		return "settings"
	}
	if want.SettingsVersion != nil {
		v := dashboardWidgetVersionOf(got.SettingsVersion)
		for _, c := range []struct {
			name      string
			got, want *int
		}{
			{"settings_version_major", v.Major, want.SettingsVersion.Major},
			{"settings_version_minor", v.Minor, want.SettingsVersion.Minor},
			{"settings_version_patch", v.Patch, want.SettingsVersion.Patch},
		} {
			if c.want != nil && (c.got == nil || *c.got != *c.want) {
				return c.name
			}
		}
	}
	if want.ArtifactId != nil && (got.ArtifactId == nil || *got.ArtifactId != *want.ArtifactId) {
		return "artifact_id"
	}
	return ""
}

func dashboardWidgetVersionOf(v *azdodashboard.SemanticVersion) azdodashboard.SemanticVersion {
	if v == nil {
		return azdodashboard.SemanticVersion{}
	}
	return *v
}

// dashboardWidgetAwait reads the widget until the service shows what was written in
// want. The write responses of the service are partial and a read issued straight
// after a write can return the old widget (or none), so state is never built from
// either: it is built from the read that reflects the write. A timeout is an error
// that names the attribute still differing.
func dashboardWidgetAwait(ctx context.Context, c *client.AggregatedClient, args azdodashboard.GetWidgetArgs, want *azdodashboard.Widget) (*azdodashboard.Widget, error) {
	var lacking string
	settled, err := retry.UntilValue(ctx, retry.Options{
		What:      "the widget to show what was written",
		Timeout:   dashboardWidgetSettleTimeout,
		Retryable: utils.ResponseWasNotFound,
	}, func(ctx context.Context) (*azdodashboard.Widget, bool, error) {
		got, err := c.DashboardClient.GetWidget(ctx, args)
		if err != nil {
			lacking = "the widget is not readable yet"
			return nil, false, err
		}
		if got == nil {
			lacking = "the service returned no widget"
			return nil, false, nil
		}
		if attribute := dashboardWidgetMismatch(got, want); attribute != "" {
			lacking = fmt.Sprintf("the service does not show the written %s", attribute)
			return got, false, nil
		}
		return got, true, nil
	})
	if err != nil {
		return nil, retry.Describe(err, func(t *retry.TimeoutError) string {
			return fmt.Sprintf("timed out after %s waiting for the widget to show what was written: %s", t.Timeout, lacking)
		})
	}
	return settled, nil
}

// dashboardWidgetDashboardLocks serialises the writes to the widgets of one dashboard
// within this provider process. The service keeps the widgets of a dashboard in one
// document: two widgets created at the same moment both answer with success, and one of
// them is gone when read back. Terraform applies sibling widgets concurrently, so
// every write (and the read that confirms it) of a dashboard takes its lock first.
var dashboardWidgetDashboardLocks sync.Map

// dashboardWidgetLock takes the lock of the dashboard and returns the function that releases it.
func dashboardWidgetLock(dashboardID string) func() {
	l, _ := dashboardWidgetDashboardLocks.LoadOrStore(dashboardID, &sync.Mutex{})
	mu := l.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}
