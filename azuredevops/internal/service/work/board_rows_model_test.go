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
	boardRowsTestLaneA = "11111111-0000-0000-0000-000000000001"
	boardRowsTestLaneB = "11111111-0000-0000-0000-000000000002"
)

// boardRowsTestObject builds one `rows` element. An empty name is the default
// lane (null); an empty id or colour is null; an id of "?" is unknown.
func boardRowsTestObject(id, name, color string) attr.Value {
	str := func(s string) types.String {
		switch s {
		case "":
			return types.StringNull()
		case "?":
			return types.StringUnknown()
		}
		return types.StringValue(s)
	}
	return types.ObjectValueMust(boardRowAttrTypes, map[string]attr.Value{"id": str(id), "name": str(name), "color": str(color)})
}

func boardRowsTestList(rows ...attr.Value) types.List {
	return types.ListValueMust(types.ObjectType{AttrTypes: boardRowAttrTypes}, rows)
}

func boardRowsTestRow(id uuid.UUID, name, color string) azwork.BoardRow {
	row := azwork.BoardRow{Id: &id}
	if name != "" {
		row.Name = &name
	}
	if color != "" {
		row.Color = &color
	}
	return row
}

func TestBoardRowsParseImportID(t *testing.T) {
	p, tm, b, err := boardRowsParseImportID(boardRowsTestLaneA + "/" + boardRowsTestLaneB + "/Stories")
	require.NoError(t, err)
	assert.Equal(t, []string{boardRowsTestLaneA, boardRowsTestLaneB, "Stories"}, []string{p, tm, b})
	for _, bad := range []string{"", "a/b", "a/b/c/d", boardRowsTestLaneA + "/" + boardRowsTestLaneB + "/", "not-a-uuid/" + boardRowsTestLaneB + "/Stories", boardRowsTestLaneA + "/nope/Stories"} {
		_, _, _, err := boardRowsParseImportID(bad)
		assert.Error(t, err, bad)
	}
}

func TestBoardRowsExpand_SendsTheDefaultLaneWithItsFixedID(t *testing.T) {
	planned := boardRowsTestList(boardRowsTestObject("?", "", ""), boardRowsTestObject("?", "Expedite", "#ff0000"))
	body, diags := boardRowsExpand(context.Background(), planned, boardRowsNullList())
	require.False(t, diags.HasError())
	require.Len(t, body, 2)
	require.NotNil(t, body[0].Id)
	assert.Equal(t, uuid.UUID{}, *body[0].Id)
	assert.Nil(t, body[0].Name)
	assert.Nil(t, body[1].Id, "a lane that continues none is created")
	assert.Equal(t, "Expedite", *body[1].Name)
	assert.Equal(t, "#ff0000", *body[1].Color)
}

func TestBoardRowsExpand_ContinuesLanesByNameThenByPosition(t *testing.T) {
	prior := boardRowsTestList(
		boardRowsTestObject("00000000-0000-0000-0000-000000000000", "", ""),
		boardRowsTestObject(boardRowsTestLaneB, "Blocked", ""),
		boardRowsTestObject(boardRowsTestLaneA, "Expedite", ""),
	)
	// Expedite moves to the end and keeps its id; "Blocked" is renamed in
	// place and keeps its id; "Brand new" continues none.
	planned := boardRowsTestList(
		boardRowsTestObject("?", "", ""),
		boardRowsTestObject("?", "Waiting", ""),
		boardRowsTestObject("?", "Expedite", ""),
		boardRowsTestObject("?", "Brand new", ""),
	)
	body, diags := boardRowsExpand(context.Background(), planned, prior)
	require.False(t, diags.HasError())
	require.Len(t, body, 4)
	assert.Equal(t, boardRowsTestLaneB, body[1].Id.String(), "a renamed lane keeps its id")
	assert.Equal(t, boardRowsTestLaneA, body[2].Id.String(), "a lane found by name keeps its id")
	assert.Nil(t, body[3].Id)
}

func TestBoardRowsExpand_UnknownPlanAndNilPrior(t *testing.T) {
	body, diags := boardRowsExpand(context.Background(), boardRowsNullList(), boardRowsNullList())
	require.False(t, diags.HasError())
	assert.Empty(t, body)
}

func TestBoardRowsFlatten(t *testing.T) {
	ctx := context.Background()
	a := uuid.MustParse(boardRowsTestLaneA)
	got := []azwork.BoardRow{boardRowsTestRow(uuid.UUID{}, "", ""), boardRowsTestRow(a, "Expedite", "ff0000")}
	empty := ""
	got = append(got, azwork.BoardRow{Id: &a, Name: &empty})
	// The plan wrote the colour in capitals: the service's lower case answer is
	// the same colour and must not read as a change.
	ref := boardRowsTestList(boardRowsTestObject("?", "", ""), boardRowsTestObject("?", "Expedite", "FF0000"), boardRowsTestObject("?", "", ""))
	var m boardRowsModel
	require.False(t, boardRowsFlatten(ctx, got, ref, &m).HasError())
	rows, _ := boardRowsElements(ctx, m.Rows)
	require.Len(t, rows, 3)
	assert.True(t, rows[0].Name.IsNull())
	assert.True(t, rows[0].Color.IsNull())
	assert.Equal(t, uuid.UUID{}.String(), rows[0].ID.ValueString())
	assert.Equal(t, "FF0000", rows[1].Color.ValueString())
	assert.True(t, rows[2].Name.IsNull(), "an empty name is the default lane")
}

func TestBoardRowsSatisfied(t *testing.T) {
	a := uuid.MustParse(boardRowsTestLaneA)
	def := boardRowsTestRow(uuid.UUID{}, "", "")
	want := []azwork.BoardRow{def, boardRowsTestRow(a, "Expedite", "#FF0000")}
	assert.True(t, boardRowsSatisfied(want, []azwork.BoardRow{def, boardRowsTestRow(a, "Expedite", "#ff0000")}))
	assert.True(t, boardRowsSatisfied([]azwork.BoardRow{def, boardRowsTestRow(a, "Expedite", "")}, []azwork.BoardRow{def, boardRowsTestRow(a, "Expedite", "#00ff00")}), "an unasked colour is not compared")
	assert.False(t, boardRowsSatisfied(want, []azwork.BoardRow{def}), "a stale read with fewer lanes")
	assert.False(t, boardRowsSatisfied(want, []azwork.BoardRow{def, boardRowsTestRow(a, "Old name", "#ff0000")}), "a stale read with the old name")
	assert.False(t, boardRowsSatisfied(want, []azwork.BoardRow{def, boardRowsTestRow(a, "Expedite", "#00ff00")}), "a stale read with the old colour")
}

func TestBoardRowsLayoutProblems(t *testing.T) {
	ctx := context.Background()
	rows := func(l ...attr.Value) []boardRowModel {
		out, diags := boardRowsElements(ctx, boardRowsTestList(l...))
		require.False(t, diags.HasError())
		return out
	}
	assert.Empty(t, boardRowsLayoutProblems(rows(boardRowsTestObject("", "", ""), boardRowsTestObject("", "Expedite", ""))))
	assert.Empty(t, boardRowsLayoutProblems(rows(boardRowsTestObject("", "Expedite", ""), boardRowsTestObject("", "", ""))), "the default lane can be anywhere")
	assert.Empty(t, boardRowsLayoutProblems(rows(boardRowsTestObject("", "", ""))))
	assert.NotEmpty(t, boardRowsLayoutProblems(rows(boardRowsTestObject("", "Expedite", ""))), "no default lane")
	assert.NotEmpty(t, boardRowsLayoutProblems(rows(boardRowsTestObject("", "", ""), boardRowsTestObject("", "", ""))), "two default lanes")
	assert.NotEmpty(t, boardRowsLayoutProblems(rows(boardRowsTestObject("", "", ""), boardRowsTestObject("", "A", ""), boardRowsTestObject("", "A", ""))), "a repeated name")
	assert.Empty(t, boardRowsLayoutProblems(rows(boardRowsTestObject("", "?", ""), boardRowsTestObject("", "A", ""))), "an unknown name is not judged")
}
