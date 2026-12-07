package dashboard

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/dashboardextras"
)

// dashboardWithPosition returns the entries of a dashboard group with the
// position of one entry changed. The input is not modified. It reports false
// when the group has no such entry.
func dashboardWithPosition(entries []azdodashboard.DashboardGroupEntry, id uuid.UUID, position int) ([]azdodashboard.DashboardGroupEntry, bool) {
	out := make([]azdodashboard.DashboardGroupEntry, len(entries))
	found := false
	for i, e := range entries {
		out[i] = e
		if e.Id != nil && *e.Id == id {
			p := position
			out[i].Position = &p
			found = true
		}
	}
	return out, found
}

// dashboardWritePosition moves one dashboard within its dashboard group. The
// single-dashboard update ignores the position, which is only written through
// the group: the service answers the group write by setting the name and
// position of every entry it is given and removing the dashboards it is not
// given. So the group is read first and written back whole, every entry
// unchanged but the one being moved.
func (r *DashboardResource) dashboardWritePosition(ctx context.Context, model *dashboardModel, position int) error {
	dashboardID, err := uuid.Parse(model.ID.ValueString())
	if err != nil {
		return fmt.Errorf("invalid dashboard id %q: %w", model.ID.ValueString(), err)
	}
	projectID := model.ProjectID.ValueString()
	var team *string
	if dashboardTeamSet(model.TeamID) {
		team = converter.String(model.TeamID.ValueString())
	}

	group, err := r.client.DashboardClientExtra.GetDashboardGroup(ctx, dashboardextras.GetDashboardGroupArgs{Project: &projectID, Team: team})
	if err != nil {
		return fmt.Errorf("reading the dashboard group to move dashboard %s: %w", dashboardID, err)
	}
	if group == nil || group.DashboardEntries == nil {
		return fmt.Errorf("the dashboard group holds no entries, so dashboard %s cannot be moved", dashboardID)
	}
	entries, found := dashboardWithPosition(*group.DashboardEntries, dashboardID, position)
	if !found {
		return fmt.Errorf("dashboard %s is not in its dashboard group", dashboardID)
	}

	_, err = r.client.DashboardClient.ReplaceDashboards(ctx, azdodashboard.ReplaceDashboardsArgs{
		Group:   &azdodashboard.DashboardGroup{DashboardEntries: &entries},
		Project: &projectID,
		Team:    team,
	})
	if err != nil {
		return fmt.Errorf("moving dashboard %s to position %d: %w", dashboardID, position, err)
	}
	return nil
}
