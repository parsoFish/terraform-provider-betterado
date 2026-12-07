//go:build all || work

package work

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	boardColumnsTestIDNew    = "11111111-0000-0000-0000-000000000001"
	boardColumnsTestIDActive = "11111111-0000-0000-0000-000000000002"
	boardColumnsTestIDClosed = "11111111-0000-0000-0000-000000000003"
)

func boardColumnsTestObject(t *testing.T, id, name, columnType string, limit int64, split types.Bool, desc string, mappings map[string]string) attr.Value {
	t.Helper()
	m := map[string]attr.Value{}
	for k, v := range mappings {
		m[k] = types.StringValue(v)
	}
	idv := types.StringUnknown()
	if id != "" {
		idv = types.StringValue(id)
	}
	obj, diags := types.ObjectValue(boardColumnAttrTypes, map[string]attr.Value{
		"id":             idv,
		"name":           types.StringValue(name),
		"column_type":    types.StringValue(columnType),
		"item_limit":     types.Int64Value(limit),
		"is_split":       split,
		"description":    types.StringValue(desc),
		"state_mappings": types.MapValueMust(types.StringType, m),
	})
	require.False(t, diags.HasError(), "%v", diags)
	return obj
}

func boardColumnsTestList(t *testing.T, elems ...attr.Value) types.List {
	t.Helper()
	l, diags := types.ListValue(types.ObjectType{AttrTypes: boardColumnAttrTypes}, elems)
	require.False(t, diags.HasError(), "%v", diags)
	return l
}

func boardColumnsTestPrior(t *testing.T) types.List {
	return boardColumnsTestList(
		t,
		boardColumnsTestObject(t, boardColumnsTestIDNew, "New", "incoming", 0, types.BoolNull(), "", map[string]string{"User Story": "New"}),
		boardColumnsTestObject(t, boardColumnsTestIDActive, "Active", "inProgress", 5, types.BoolValue(false), "", map[string]string{"User Story": "Active"}),
		boardColumnsTestObject(t, boardColumnsTestIDClosed, "Closed", "outgoing", 0, types.BoolNull(), "", map[string]string{"User Story": "Closed"}),
	)
}

func TestBoardColumnsParseImportID(t *testing.T) {
	proj, team := "6ddb680c-093d-4953-9561-2266eb7af800", "38554ab3-9894-475a-b85f-f4b5e3c6167b"
	p, tm, b, err := boardColumnsParseImportID(proj + "/" + team + "/Stories")
	require.NoError(t, err)
	assert.Equal(t, []string{proj, team, "Stories"}, []string{p, tm, b})

	for _, bad := range []string{"", proj, proj + "/" + team, proj + "/" + team + "/", "x/" + team + "/Stories", proj + "/y/Stories", proj + "/" + team + "/a/b"} {
		_, _, _, err := boardColumnsParseImportID(bad)
		assert.Error(t, err, "id %q", bad)
	}
}

func TestBoardColumnsExpand_KeepsIdsAcrossRename(t *testing.T) {
	ctx := context.Background()
	planned := boardColumnsTestList(
		t,
		boardColumnsTestObject(t, "", "New", "incoming", 0, types.BoolNull(), "", map[string]string{"User Story": "New"}),
		// Renamed: same position and type as the prior "Active".
		boardColumnsTestObject(t, "", "Doing", "inProgress", 3, types.BoolValue(true), "Ready when reviewed", map[string]string{"User Story": "Active"}),
		// Added: nothing in the prior set continues it.
		boardColumnsTestObject(t, "", "Review", "inProgress", 2, types.BoolValue(false), "", map[string]string{"User Story": "Resolved"}),
		boardColumnsTestObject(t, "", "Closed", "outgoing", 0, types.BoolNull(), "", map[string]string{"User Story": "Closed"}),
	)
	body, diags := boardColumnsExpand(ctx, planned, boardColumnsTestPrior(t))
	require.False(t, diags.HasError(), "%v", diags)
	require.Len(t, body, 4)

	assert.Equal(t, boardColumnsTestIDNew, body[0].Id.String())
	require.NotNil(t, body[1].Id, "a renamed column keeps its id")
	assert.Equal(t, boardColumnsTestIDActive, body[1].Id.String())
	assert.Equal(t, "Doing", *body[1].Name)
	assert.Equal(t, azwork.BoardColumnTypeValues.InProgress, *body[1].ColumnType)
	assert.Equal(t, 3, *body[1].ItemLimit)
	assert.True(t, *body[1].IsSplit)
	assert.Equal(t, "Ready when reviewed", *body[1].Description)
	assert.Equal(t, map[string]string{"User Story": "Active"}, *body[1].StateMappings)
	assert.Nil(t, body[2].Id, "a new column is sent without an id")
	assert.Equal(t, boardColumnsTestIDClosed, body[3].Id.String())
	assert.Nil(t, body[0].IsSplit, "an unset flag is not sent")
}

func TestBoardColumnsExpand_UnknownComputedValuesAreNotSent(t *testing.T) {
	ctx := context.Background()
	obj, diags := types.ObjectValue(boardColumnAttrTypes, map[string]attr.Value{
		"id":             types.StringUnknown(),
		"name":           types.StringValue("Active"),
		"column_type":    types.StringValue("inProgress"),
		"item_limit":     types.Int64Unknown(),
		"is_split":       types.BoolUnknown(),
		"description":    types.StringUnknown(),
		"state_mappings": types.MapUnknown(types.StringType),
	})
	require.False(t, diags.HasError())
	body, diags := boardColumnsExpand(ctx, boardColumnsTestList(t, obj), types.ListNull(types.ObjectType{AttrTypes: boardColumnAttrTypes}))
	require.False(t, diags.HasError(), "%v", diags)
	require.Len(t, body, 1)
	assert.Nil(t, body[0].ItemLimit)
	assert.Nil(t, body[0].IsSplit)
	assert.Nil(t, body[0].Description)
	assert.Nil(t, body[0].Id)
	assert.Empty(t, *body[0].StateMappings)
}

func boardColumnsTestAPIColumn(id, name string, columnType azwork.BoardColumnType, limit int) azwork.BoardColumn {
	u := uuid.MustParse(id)
	return azwork.BoardColumn{Id: &u, Name: &name, ColumnType: &columnType, ItemLimit: &limit, StateMappings: &map[string]string{"User Story": name}}
}

func TestBoardColumnsFlatten_KeepsZeroValuesTheServiceOmits(t *testing.T) {
	ctx := context.Background()
	// The service leaves isSplit and description out of incoming and outgoing columns.
	got := []azwork.BoardColumn{
		boardColumnsTestAPIColumn(boardColumnsTestIDNew, "New", azwork.BoardColumnTypeValues.Incoming, 0),
		boardColumnsTestAPIColumn(boardColumnsTestIDClosed, "Closed", azwork.BoardColumnTypeValues.Outgoing, 0),
	}
	ref := boardColumnsTestList(
		t,
		boardColumnsTestObject(t, "", "New", "incoming", 0, types.BoolValue(false), "", nil),
		boardColumnsTestObject(t, "", "Closed", "outgoing", 0, types.BoolNull(), "", nil),
	)
	var model boardColumnsModel
	diags := boardColumnsFlatten(ctx, got, ref, &model)
	require.False(t, diags.HasError(), "%v", diags)
	cols, diags := boardColumnsElements(ctx, model.Columns)
	require.False(t, diags.HasError(), "%v", diags)
	require.Len(t, cols, 2)

	assert.Equal(t, types.BoolValue(false), cols[0].IsSplit, "a false the plan holds stays false")
	assert.Equal(t, types.StringValue(""), cols[0].Description)
	assert.True(t, cols[1].IsSplit.IsNull(), "an omitted value the plan does not set stays null")
	assert.Equal(t, boardColumnsTestIDNew, cols[0].ID.ValueString())
	assert.Equal(t, "incoming", cols[0].ColumnType.ValueString())
	assert.Equal(t, map[string]attr.Value{"User Story": types.StringValue("Closed")}, cols[1].StateMappings.Elements())

	// A read with no reference (import, data source) leaves them null.
	var imported boardColumnsModel
	require.False(t, boardColumnsFlatten(ctx, got, types.ListNull(types.ObjectType{AttrTypes: boardColumnAttrTypes}), &imported).HasError())
	cols, _ = boardColumnsElements(ctx, imported.Columns)
	assert.True(t, cols[0].IsSplit.IsNull())
	assert.True(t, cols[0].Description.IsNull())
}

func TestBoardColumnsSatisfied(t *testing.T) {
	limit, split, desc := 3, true, "done means merged"
	active := azwork.BoardColumnTypeValues.InProgress
	want := []azwork.BoardColumn{{
		Name: boardColumnsTestStr("Doing"), ColumnType: &active, ItemLimit: &limit, IsSplit: &split, Description: &desc,
		StateMappings: &map[string]string{"User Story": "Active"},
	}}
	exact := []azwork.BoardColumn{{
		Name: boardColumnsTestStr("Doing"), ColumnType: &active, ItemLimit: &limit, IsSplit: &split, Description: &desc,
		StateMappings: &map[string]string{"User Story": "Active"},
	}}
	assert.True(t, boardColumnsSatisfied(want, exact))
	assert.False(t, boardColumnsSatisfied(want, nil), "an empty answer is stale")

	stale := func(mutate func(c *azwork.BoardColumn)) bool {
		c := exact[0]
		mutate(&c)
		return boardColumnsSatisfied(want, []azwork.BoardColumn{c})
	}
	assert.False(t, stale(func(c *azwork.BoardColumn) { c.Name = boardColumnsTestStr("Active") }), "old name")
	assert.False(t, stale(func(c *azwork.BoardColumn) { n := 5; c.ItemLimit = &n }), "old limit")
	assert.False(t, stale(func(c *azwork.BoardColumn) { c.IsSplit = nil }), "split not yet shown")
	assert.False(t, stale(func(c *azwork.BoardColumn) { d := ""; c.Description = &d }), "old description")
	assert.False(t, stale(func(c *azwork.BoardColumn) { c.StateMappings = &map[string]string{"User Story": "New"} }), "old mapping")
	assert.False(t, stale(func(c *azwork.BoardColumn) { t := azwork.BoardColumnTypeValues.Outgoing; c.ColumnType = &t }), "old type")

	// A value the write did not set is not compared.
	loose := []azwork.BoardColumn{{Name: boardColumnsTestStr("Doing")}}
	assert.True(t, boardColumnsSatisfied(loose, exact))
}

func boardColumnsTestStr(s string) *string { return &s }
