package dashboard

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
)

// dashboardGroupPrior is the adoption record: the name and position each managed dashboard had
// before Terraform wrote them.
type dashboardGroupPrior struct {
	Entries []dashboardGroupPriorEntry `json:"entries"`
}

type dashboardGroupPriorEntry struct {
	DashboardID string `json:"dashboard_id"`
	Name        string `json:"name"`
	Position    int    `json:"position"`
}

// dashboardGroupPriorOf records the dashboards of group named in desired (every dashboard when
// every is set), as the group holds them now. A desired dashboard the group does not hold is
// left out: the write that follows rejects it.
func dashboardGroupPriorOf(group *azdodashboard.DashboardGroup, desired []dashboardGroupEntryModel, every bool) dashboardGroupPrior {
	prior := dashboardGroupPrior{Entries: []dashboardGroupPriorEntry{}}
	if group == nil || group.DashboardEntries == nil {
		return prior
	}
	wanted := map[string]bool{}
	for _, d := range desired {
		wanted[strings.ToLower(d.DashboardID.ValueString())] = true
	}
	for _, entry := range *group.DashboardEntries {
		key := dashboardGroupEntryKey(entry.Id)
		if key == "" || (!every && !wanted[key]) {
			continue
		}
		item := dashboardGroupPriorEntry{DashboardID: key}
		if entry.Name != nil {
			item.Name = *entry.Name
		}
		if entry.Position != nil {
			item.Position = *entry.Position
		}
		prior.Entries = append(prior.Entries, item)
	}
	return prior
}

// dashboardGroupPriorPresent turns the recorded entries the group still holds into the entries a
// write sets.
func dashboardGroupPriorPresent(prior dashboardGroupPrior, group *azdodashboard.DashboardGroup) []dashboardGroupEntryModel {
	held := map[string]bool{}
	if group != nil && group.DashboardEntries != nil {
		for _, entry := range *group.DashboardEntries {
			held[dashboardGroupEntryKey(entry.Id)] = true
		}
	}
	var present []dashboardGroupEntryModel
	for _, e := range prior.Entries {
		if !held[strings.ToLower(e.DashboardID)] {
			continue
		}
		present = append(present, dashboardGroupEntryModel{
			DashboardID: types.StringValue(e.DashboardID),
			Name:        types.StringValue(e.Name),
			Position:    types.Int64Value(int64(e.Position)),
		})
	}
	return present
}

// dashboardGroupPriorMatches reports whether got shows every recorded dashboard it still holds
// with its recorded name and position.
func dashboardGroupPriorMatches(want, got dashboardGroupPrior) bool {
	now := map[string]dashboardGroupPriorEntry{}
	for _, e := range got.Entries {
		now[strings.ToLower(e.DashboardID)] = e
	}
	for _, e := range want.Entries {
		held, ok := now[strings.ToLower(e.DashboardID)]
		if ok && (held.Name != e.Name || held.Position != e.Position) {
			return false
		}
	}
	return true
}

// dashboardGroupExtendRecord adds to an existing record the dashboards the plan manages that the
// record does not hold yet, with the name and position the group has for them now. A resource
// without a record (an imported one) stays without.
func dashboardGroupExtendRecord(ctx context.Context, store adoption.Store, group *azdodashboard.DashboardGroup, desired []dashboardGroupEntryModel) diag.Diagnostics {
	recorded, found, diags := adoption.Recorded[dashboardGroupPrior](ctx, store, dashboardGroupPriorKey)
	if diags.HasError() || !found {
		return diags
	}
	known := map[string]bool{}
	for _, e := range recorded.Entries {
		known[strings.ToLower(e.DashboardID)] = true
	}
	var fresh []dashboardGroupEntryModel
	for _, d := range desired {
		if !known[strings.ToLower(d.DashboardID.ValueString())] {
			fresh = append(fresh, d)
		}
	}
	if len(fresh) == 0 {
		return diags
	}
	extended := dashboardGroupPrior{Entries: append([]dashboardGroupPriorEntry{}, recorded.Entries...)}
	extended.Entries = append(extended.Entries, dashboardGroupPriorOf(group, fresh, false).Entries...)
	diags.Append(adoption.Record(ctx, store, dashboardGroupPriorKey, extended)...)
	return diags
}
