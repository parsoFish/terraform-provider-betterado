//go:build all || work

package work

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
)

func boardColumnsTestLayoutCol(name, columnType string, split types.Bool) boardColumnModel {
	return boardColumnModel{
		Name:       types.StringValue(name),
		ColumnType: types.StringValue(columnType),
		IsSplit:    split,
	}
}

func TestBoardColumnsLayoutProblems(t *testing.T) {
	in, prog, out := "incoming", "inProgress", "outgoing"
	cases := []struct {
		name string
		cols []boardColumnModel
		want int
	}{
		{"minimal board", []boardColumnModel{boardColumnsTestLayoutCol("New", in, types.BoolNull()), boardColumnsTestLayoutCol("Closed", out, types.BoolNull())}, 0},
		{"with in-progress and split", []boardColumnModel{
			boardColumnsTestLayoutCol("New", in, types.BoolNull()),
			boardColumnsTestLayoutCol("Doing", prog, types.BoolValue(true)),
			boardColumnsTestLayoutCol("Closed", out, types.BoolNull()),
		}, 0},
		{"no columns", nil, 1},
		{"one column", []boardColumnModel{boardColumnsTestLayoutCol("New", in, types.BoolNull())}, 1},
		{"first is not incoming", []boardColumnModel{
			boardColumnsTestLayoutCol("Doing", prog, types.BoolNull()),
			boardColumnsTestLayoutCol("Closed", out, types.BoolNull()),
		}, 1},
		{"last is not outgoing", []boardColumnModel{
			boardColumnsTestLayoutCol("New", in, types.BoolNull()),
			boardColumnsTestLayoutCol("Doing", prog, types.BoolNull()),
		}, 1},
		{"second incoming", []boardColumnModel{
			boardColumnsTestLayoutCol("New", in, types.BoolNull()),
			boardColumnsTestLayoutCol("Backlog", in, types.BoolNull()),
			boardColumnsTestLayoutCol("Closed", out, types.BoolNull()),
		}, 1},
		{"incoming column split", []boardColumnModel{
			boardColumnsTestLayoutCol("New", in, types.BoolValue(true)),
			boardColumnsTestLayoutCol("Closed", out, types.BoolNull()),
		}, 1},
		{"split false is accepted anywhere", []boardColumnModel{
			boardColumnsTestLayoutCol("New", in, types.BoolValue(false)),
			boardColumnsTestLayoutCol("Closed", out, types.BoolNull()),
		}, 0},
		{"type not known yet is not judged", []boardColumnModel{
			{Name: types.StringValue("New"), ColumnType: types.StringUnknown(), IsSplit: types.BoolNull()},
			boardColumnsTestLayoutCol("Closed", out, types.BoolNull()),
		}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Len(t, boardColumnsLayoutProblems(tc.cols), tc.want)
		})
	}
}

func TestBoardColumnsLayoutValidator_List(t *testing.T) {
	ctx := context.Background()
	run := func(list types.List) *validator.ListResponse {
		resp := &validator.ListResponse{}
		boardColumnsLayoutValidator{}.ValidateList(ctx, validator.ListRequest{Path: path.Root("columns"), ConfigValue: list}, resp)
		return resp
	}
	good := boardColumnsTestList(
		t,
		boardColumnsTestObject(t, "", "New", "incoming", 0, types.BoolNull(), "", nil),
		boardColumnsTestObject(t, "", "Closed", "outgoing", 0, types.BoolNull(), "", nil),
	)
	assert.False(t, run(good).Diagnostics.HasError())
	bad := boardColumnsTestList(
		t,
		boardColumnsTestObject(t, "", "Closed", "outgoing", 0, types.BoolNull(), "", nil),
		boardColumnsTestObject(t, "", "New", "incoming", 0, types.BoolNull(), "", nil),
	)
	assert.True(t, run(bad).Diagnostics.HasError(), "reversed columns are rejected")
	assert.False(t, run(types.ListUnknown(good.ElementType(ctx))).Diagnostics.HasError(), "an unknown list is not judged")
}

func TestBoardColumnsTypeValidator(t *testing.T) {
	ctx := context.Background()
	v := boardColumnsTypeValidators()[0]
	for value, wantErr := range map[string]bool{"incoming": false, "inProgress": false, "outgoing": false, "Incoming": true, "done": true, "": true} {
		resp := &validator.StringResponse{}
		v.ValidateString(ctx, validator.StringRequest{Path: path.Root("column_type"), ConfigValue: types.StringValue(value)}, resp)
		assert.Equal(t, wantErr, resp.Diagnostics.HasError(), "value %q", value)
	}
}
