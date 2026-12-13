package dashboard

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
)

// dashboardGroupResourceModel is the state of betterado_dashboard_group.
type dashboardGroupResourceModel struct {
	ID                      types.String `tfsdk:"id"`
	ProjectID               types.String `tfsdk:"project_id"`
	TeamID                  types.String `tfsdk:"team_id"`
	TeamDashboardPermission types.String `tfsdk:"team_dashboard_permission"`
	DashboardEntries        types.List   `tfsdk:"dashboard_entries"`
}

// dashboardGroupEntryModel is one dashboard of the group as the resource manages it.
type dashboardGroupEntryModel struct {
	DashboardID types.String `tfsdk:"dashboard_id"`
	Name        types.String `tfsdk:"name"`
	Position    types.Int64  `tfsdk:"position"`
}

// dashboardGroupDataSourceModel is the state of the betterado_dashboard_group data source.
type dashboardGroupDataSourceModel struct {
	ID                      types.String `tfsdk:"id"`
	ProjectID               types.String `tfsdk:"project_id"`
	TeamID                  types.String `tfsdk:"team_id"`
	TeamDashboardPermission types.String `tfsdk:"team_dashboard_permission"`
	DashboardEntries        types.List   `tfsdk:"dashboard_entries"`
}

// dashboardGroupDataEntryModel is one dashboard of the group as the data source reports it.
type dashboardGroupDataEntryModel struct {
	DashboardID     types.String `tfsdk:"dashboard_id"`
	Name            types.String `tfsdk:"name"`
	Position        types.Int64  `tfsdk:"position"`
	Description     types.String `tfsdk:"description"`
	RefreshInterval types.Int64  `tfsdk:"refresh_interval"`
}

var (
	dashboardGroupEntryAttrTypes = map[string]attr.Type{
		"dashboard_id": types.StringType,
		"name":         types.StringType,
		"position":     types.Int64Type,
	}
	dashboardGroupDataEntryAttrTypes = map[string]attr.Type{
		"dashboard_id":     types.StringType,
		"name":             types.StringType,
		"position":         types.Int64Type,
		"description":      types.StringType,
		"refresh_interval": types.Int64Type,
	}
)

// dashboardGroupID is the id of a group: the group belongs to one team and has no id of its own.
func dashboardGroupID(projectID, teamID string) string {
	return projectID + "/" + teamID
}

// dashboardGroupParseID splits "<project>/<team>".
func dashboardGroupParseID(id string) (projectID, teamID string, err error) {
	parts := strings.Split(id, "/")
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return "", "", fmt.Errorf("unexpected ID format (%q), expected: <projectId>/<teamId>", id)
	}
	return parts[0], parts[1], nil
}

// dashboardGroupWanted is what a write asked for one dashboard; a nil field was not asked for.
type dashboardGroupWanted struct {
	name     *string
	position *int
}

// dashboardGroupDesired reads the managed entries out of a plan or state list. A null or unknown list
// manages nothing.
func dashboardGroupDesired(ctx context.Context, list types.List) ([]dashboardGroupEntryModel, diag.Diagnostics) {
	if list.IsNull() || list.IsUnknown() {
		return nil, nil
	}
	var entries []dashboardGroupEntryModel
	diags := list.ElementsAs(ctx, &entries, false)
	return entries, diags
}

// dashboardGroupEntryKey is the comparison key of a dashboard id.
func dashboardGroupEntryKey(id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return strings.ToLower(id.String())
}

// dashboardGroupBuildWrite returns the body that applies the desired names and positions to current and
// leaves every other dashboard of the group as it is: the service removes the dashboards a write omits, so
// the whole group goes back. current is not modified. The second result is what the write asked for, by
// dashboard id, for the read that confirms it.
func dashboardGroupBuildWrite(current *azdodashboard.DashboardGroup, desired []dashboardGroupEntryModel) (*azdodashboard.DashboardGroup, map[string]dashboardGroupWanted, error) {
	if current == nil || current.DashboardEntries == nil {
		return nil, nil, fmt.Errorf("the team's dashboard group has no dashboards to write to")
	}

	body := *current
	entries := make([]azdodashboard.DashboardGroupEntry, len(*current.DashboardEntries))
	index := make(map[string]int, len(entries))
	for i, entry := range *current.DashboardEntries {
		entries[i] = entry
		index[dashboardGroupEntryKey(entry.Id)] = i
	}

	wanted := make(map[string]dashboardGroupWanted, len(desired))
	for _, want := range desired {
		id, err := uuid.Parse(want.DashboardID.ValueString())
		if err != nil {
			return nil, nil, fmt.Errorf("dashboard_id %q is not a dashboard id: %w", want.DashboardID.ValueString(), err)
		}
		key := strings.ToLower(id.String())
		i, ok := index[key]
		if !ok {
			return nil, nil, fmt.Errorf("dashboard %s is not in the team's dashboard group", id)
		}
		if _, dup := wanted[key]; dup {
			return nil, nil, fmt.Errorf("dashboard %s is listed more than once in dashboard_entries", id)
		}

		var request dashboardGroupWanted
		if !want.Name.IsNull() && !want.Name.IsUnknown() {
			name := want.Name.ValueString()
			entries[i].Name = &name
			request.name = &name
		}
		if !want.Position.IsNull() && !want.Position.IsUnknown() {
			position := int(want.Position.ValueInt64())
			entries[i].Position = &position
			request.position = &position
		}
		wanted[key] = request
	}

	body.DashboardEntries = &entries
	return &body, wanted, nil
}

// dashboardGroupReflects reports whether group shows everything wanted, and says what it does not.
func dashboardGroupReflects(group *azdodashboard.DashboardGroup, wanted map[string]dashboardGroupWanted) (bool, string) {
	seen := map[string]azdodashboard.DashboardGroupEntry{}
	if group != nil && group.DashboardEntries != nil {
		for _, entry := range *group.DashboardEntries {
			seen[dashboardGroupEntryKey(entry.Id)] = entry
		}
	}
	for key, want := range wanted {
		entry, ok := seen[key]
		if !ok {
			return false, fmt.Sprintf("dashboard %s is not in the group", key)
		}
		if want.name != nil && (entry.Name == nil || *entry.Name != *want.name) {
			return false, fmt.Sprintf("dashboard %s is not yet named %q", key, *want.name)
		}
		if want.position != nil && (entry.Position == nil || *entry.Position != *want.position) {
			return false, fmt.Sprintf("dashboard %s is not yet at position %d", key, *want.position)
		}
	}
	return true, ""
}

func dashboardGroupString(v *string) types.String {
	if v == nil {
		return types.StringValue("")
	}
	return types.StringValue(*v)
}

func dashboardGroupInt(v *int) types.Int64 {
	if v == nil {
		return types.Int64Value(0)
	}
	return types.Int64Value(int64(*v))
}

func dashboardGroupPermission(group *azdodashboard.DashboardGroup) types.String {
	if group == nil || group.TeamDashboardPermission == nil {
		return types.StringValue("")
	}
	return types.StringValue(string(*group.TeamDashboardPermission))
}

// dashboardGroupFlattenEntries lists the dashboards of group as the resource manages them: every dashboard
// in the service's order when all is set, otherwise only those whose id is in keep, in keep's order.
// A kept dashboard the group no longer holds is left out.
func dashboardGroupFlattenEntries(ctx context.Context, group *azdodashboard.DashboardGroup, keep []string, all bool) (types.List, diag.Diagnostics) {
	byKey := map[string]azdodashboard.DashboardGroupEntry{}
	var order []string // the ids to list, as spelled in keep when they come from it
	if group != nil && group.DashboardEntries != nil {
		for _, entry := range *group.DashboardEntries {
			key := dashboardGroupEntryKey(entry.Id)
			byKey[key] = entry
			if all {
				order = append(order, key)
			}
		}
	}
	if !all {
		for _, id := range keep {
			if _, ok := byKey[strings.ToLower(id)]; ok {
				order = append(order, id)
			}
		}
	}

	models := make([]dashboardGroupEntryModel, 0, len(order))
	for _, id := range order {
		entry := byKey[strings.ToLower(id)]
		models = append(models, dashboardGroupEntryModel{
			DashboardID: types.StringValue(id),
			Name:        dashboardGroupString(entry.Name),
			Position:    dashboardGroupInt(entry.Position),
		})
	}
	return types.ListValueFrom(ctx, types.ObjectType{AttrTypes: dashboardGroupEntryAttrTypes}, models)
}

// dashboardGroupFlattenDataEntries lists every dashboard of group with what the service reports of it.
func dashboardGroupFlattenDataEntries(ctx context.Context, group *azdodashboard.DashboardGroup) (types.List, diag.Diagnostics) {
	models := []dashboardGroupDataEntryModel{}
	if group != nil && group.DashboardEntries != nil {
		for _, entry := range *group.DashboardEntries {
			models = append(models, dashboardGroupDataEntryModel{
				DashboardID:     types.StringValue(dashboardGroupEntryKey(entry.Id)),
				Name:            dashboardGroupString(entry.Name),
				Position:        dashboardGroupInt(entry.Position),
				Description:     dashboardGroupString(entry.Description),
				RefreshInterval: dashboardGroupInt(entry.RefreshInterval),
			})
		}
	}
	return types.ListValueFrom(ctx, types.ObjectType{AttrTypes: dashboardGroupDataEntryAttrTypes}, models)
}

// dashboardGroupDesiredIDs is the ids of the managed entries, in order.
func dashboardGroupDesiredIDs(desired []dashboardGroupEntryModel) []string {
	ids := make([]string, 0, len(desired))
	for _, d := range desired {
		ids = append(ids, d.DashboardID.ValueString())
	}
	return ids
}
