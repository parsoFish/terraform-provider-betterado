//go:build all || dashboard

package dashboard

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	dashboardGroupTestIDA = "9c6c9082-95a8-48b7-b7ca-9b1405c22a00"
	dashboardGroupTestIDB = "855a6257-4d38-4ecb-a24f-e0a504111b4a"
	dashboardGroupTestIDC = "11111111-2222-3333-4444-555555555555"
)

func dashboardGroupTestEntry(id, name string, position int) azdodashboard.DashboardGroupEntry {
	u := uuid.MustParse(id)
	description := "kept"
	return azdodashboard.DashboardGroupEntry{Id: &u, Name: &name, Position: &position, Description: &description}
}

func dashboardGroupTestGroup(entries ...azdodashboard.DashboardGroupEntry) *azdodashboard.DashboardGroup {
	permission := azdodashboard.TeamDashboardPermission("read")
	return &azdodashboard.DashboardGroup{DashboardEntries: &entries, TeamDashboardPermission: &permission}
}

func dashboardGroupTestDesired(id, name string, position int64) dashboardGroupEntryModel {
	return dashboardGroupEntryModel{DashboardID: types.StringValue(id), Name: types.StringValue(name), Position: types.Int64Value(position)}
}

func TestDashboardGroupBuildWrite_AppliesNameAndPositionAndKeepsTheRest(t *testing.T) {
	current := dashboardGroupTestGroup(
		dashboardGroupTestEntry(dashboardGroupTestIDA, "alpha", 1),
		dashboardGroupTestEntry(dashboardGroupTestIDB, "bravo", 2),
		dashboardGroupTestEntry(dashboardGroupTestIDC, "charlie", 3),
	)

	body, wanted, err := dashboardGroupBuildWrite(current, []dashboardGroupEntryModel{
		dashboardGroupTestDesired(dashboardGroupTestIDA, "alpha-renamed", 2),
		dashboardGroupTestDesired(dashboardGroupTestIDB, "bravo", 1),
	})
	require.NoError(t, err)

	got := *body.DashboardEntries
	require.Len(t, got, 3, "no dashboard may be left out of the write: the service removes what is omitted")
	assert.Equal(t, "alpha-renamed", *got[0].Name)
	assert.Equal(t, 2, *got[0].Position)
	assert.Equal(t, "kept", *got[0].Description, "fields the write does not manage go back as read")
	assert.Equal(t, 1, *got[1].Position)
	assert.Equal(t, "charlie", *got[2].Name, "a dashboard that is not listed is untouched")
	assert.Equal(t, 3, *got[2].Position)

	require.Len(t, wanted, 2)
	assert.Equal(t, "alpha-renamed", *wanted[dashboardGroupTestIDA].name)
	assert.Equal(t, 1, *wanted[dashboardGroupTestIDB].position)
}

func TestDashboardGroupBuildWrite_DoesNotMutateTheInput(t *testing.T) {
	current := dashboardGroupTestGroup(dashboardGroupTestEntry(dashboardGroupTestIDA, "alpha", 1))

	_, _, err := dashboardGroupBuildWrite(current, []dashboardGroupEntryModel{dashboardGroupTestDesired(dashboardGroupTestIDA, "renamed", 9)})
	require.NoError(t, err)

	entry := (*current.DashboardEntries)[0]
	assert.Equal(t, "alpha", *entry.Name)
	assert.Equal(t, 1, *entry.Position)
}

func TestDashboardGroupBuildWrite_UnsetNameAndPositionAreNotWritten(t *testing.T) {
	current := dashboardGroupTestGroup(dashboardGroupTestEntry(dashboardGroupTestIDA, "alpha", 1))

	body, wanted, err := dashboardGroupBuildWrite(current, []dashboardGroupEntryModel{{
		DashboardID: types.StringValue(dashboardGroupTestIDA),
		Name:        types.StringUnknown(),
		Position:    types.Int64Null(),
	}})
	require.NoError(t, err)

	entry := (*body.DashboardEntries)[0]
	assert.Equal(t, "alpha", *entry.Name)
	assert.Equal(t, 1, *entry.Position)
	assert.Nil(t, wanted[dashboardGroupTestIDA].name)
	assert.Nil(t, wanted[dashboardGroupTestIDA].position)
}

func TestDashboardGroupBuildWrite_Rejects(t *testing.T) {
	current := dashboardGroupTestGroup(dashboardGroupTestEntry(dashboardGroupTestIDA, "alpha", 1))

	cases := map[string]struct {
		group   *azdodashboard.DashboardGroup
		desired []dashboardGroupEntryModel
		message string
	}{
		"a dashboard that is not in the group": {
			group:   current,
			desired: []dashboardGroupEntryModel{dashboardGroupTestDesired(dashboardGroupTestIDC, "x", 1)},
			message: "is not in the team's dashboard group",
		},
		"a dashboard listed twice": {
			group: current,
			desired: []dashboardGroupEntryModel{
				dashboardGroupTestDesired(dashboardGroupTestIDA, "x", 1),
				dashboardGroupTestDesired(dashboardGroupTestIDA, "y", 2),
			},
			message: "listed more than once",
		},
		"an id that is not a uuid": {
			group:   current,
			desired: []dashboardGroupEntryModel{dashboardGroupTestDesired("not-a-uuid", "x", 1)},
			message: "is not a dashboard id",
		},
		"a group the service sent without dashboards": {
			group:   &azdodashboard.DashboardGroup{},
			desired: []dashboardGroupEntryModel{dashboardGroupTestDesired(dashboardGroupTestIDA, "x", 1)},
			message: "no dashboards",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, _, err := dashboardGroupBuildWrite(tc.group, tc.desired)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.message)
		})
	}
}

func TestDashboardGroupReflects(t *testing.T) {
	name, position := "alpha", 2
	wanted := map[string]dashboardGroupWanted{dashboardGroupTestIDA: {name: &name, position: &position}}

	ok, _ := dashboardGroupReflects(dashboardGroupTestGroup(dashboardGroupTestEntry(dashboardGroupTestIDA, "alpha", 2)), wanted)
	assert.True(t, ok)

	ok, why := dashboardGroupReflects(dashboardGroupTestGroup(dashboardGroupTestEntry(dashboardGroupTestIDA, "old", 2)), wanted)
	assert.False(t, ok)
	assert.Contains(t, why, "not yet named")

	ok, why = dashboardGroupReflects(dashboardGroupTestGroup(dashboardGroupTestEntry(dashboardGroupTestIDA, "alpha", 1)), wanted)
	assert.False(t, ok)
	assert.Contains(t, why, "not yet at position 2")

	ok, why = dashboardGroupReflects(dashboardGroupTestGroup(), wanted)
	assert.False(t, ok)
	assert.Contains(t, why, "is not in the group")
}

func TestDashboardGroupFlattenEntries(t *testing.T) {
	group := dashboardGroupTestGroup(
		dashboardGroupTestEntry(dashboardGroupTestIDA, "alpha", 1),
		dashboardGroupTestEntry(dashboardGroupTestIDB, "bravo", 2),
	)

	var all []dashboardGroupEntryModel
	list, diags := dashboardGroupFlattenEntries(context.Background(), group, nil, true)
	require.False(t, diags.HasError())
	require.False(t, list.ElementsAs(context.Background(), &all, false).HasError())
	require.Len(t, all, 2)
	assert.Equal(t, dashboardGroupTestIDA, all[0].DashboardID.ValueString())

	// Only the kept ones, in the kept order, spelled as given; one the group no longer holds is left out.
	var kept []dashboardGroupEntryModel
	list, diags = dashboardGroupFlattenEntries(context.Background(), group, []string{"855A6257-4D38-4ECB-A24F-E0A504111B4A", dashboardGroupTestIDC}, false)
	require.False(t, diags.HasError())
	require.False(t, list.ElementsAs(context.Background(), &kept, false).HasError())
	require.Len(t, kept, 1)
	assert.Equal(t, "855A6257-4D38-4ECB-A24F-E0A504111B4A", kept[0].DashboardID.ValueString())
	assert.Equal(t, "bravo", kept[0].Name.ValueString())
	assert.EqualValues(t, 2, kept[0].Position.ValueInt64())

	// Nothing kept is an empty list, not every dashboard.
	list, diags = dashboardGroupFlattenEntries(context.Background(), group, nil, false)
	require.False(t, diags.HasError())
	assert.Empty(t, list.Elements())
}

func TestDashboardGroupFlattenDataEntries(t *testing.T) {
	refresh := 5
	entry := dashboardGroupTestEntry(dashboardGroupTestIDA, "alpha", 1)
	entry.RefreshInterval = &refresh

	var got []dashboardGroupDataEntryModel
	list, diags := dashboardGroupFlattenDataEntries(context.Background(), dashboardGroupTestGroup(entry))
	require.False(t, diags.HasError())
	require.False(t, list.ElementsAs(context.Background(), &got, false).HasError())
	require.Len(t, got, 1)
	assert.Equal(t, "kept", got[0].Description.ValueString())
	assert.EqualValues(t, 5, got[0].RefreshInterval.ValueInt64())

	empty, diags := dashboardGroupFlattenDataEntries(context.Background(), nil)
	require.False(t, diags.HasError())
	assert.False(t, empty.IsNull())
	assert.Empty(t, empty.Elements())
}

func TestDashboardGroupParseID(t *testing.T) {
	project, team, err := dashboardGroupParseID("p/t")
	require.NoError(t, err)
	assert.Equal(t, "p", project)
	assert.Equal(t, "t", team)

	for _, bad := range []string{"", "p", "p/", "/t", "p/t/d", " /t"} {
		_, _, err := dashboardGroupParseID(bad)
		assert.Error(t, err, "%q", bad)
	}
}

func TestDashboardGroupPermission(t *testing.T) {
	assert.Equal(t, "read", dashboardGroupPermission(dashboardGroupTestGroup()).ValueString())
	assert.Equal(t, "", dashboardGroupPermission(&azdodashboard.DashboardGroup{}).ValueString())
	assert.Equal(t, "", dashboardGroupPermission(nil).ValueString())
}
