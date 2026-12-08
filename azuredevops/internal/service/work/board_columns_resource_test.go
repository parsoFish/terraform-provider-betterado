//go:build all || work

package work

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	boardColumnsTestProject = "6ddb680c-093d-4953-9561-2266eb7af800"
	boardColumnsTestTeam    = "38554ab3-9894-475a-b85f-f4b5e3c6167b"
	boardColumnsTestBoard   = "Stories"
)

func boardColumnsTestResource(mock *azdosdkmocks.MockWorkClient) *BoardColumnsResource {
	return &BoardColumnsResource{client: &client.AggregatedClient{WorkClient: mock, Ctx: context.Background()}}
}

func boardColumnsTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewBoardColumnsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func boardColumnsTestModel(columns types.List) *boardColumnsModel {
	return &boardColumnsModel{
		ID:        types.StringUnknown(),
		ProjectID: types.StringValue(boardColumnsTestProject),
		TeamID:    types.StringValue(boardColumnsTestTeam),
		Board:     types.StringValue(boardColumnsTestBoard),
		Columns:   columns,
	}
}

func boardColumnsTestPlan(t *testing.T, m *boardColumnsModel) tfsdk.Plan {
	t.Helper()
	s := boardColumnsTestSchema(t).Schema
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), m).HasError())
	return plan
}

func boardColumnsTestState(t *testing.T, m *boardColumnsModel) tfsdk.State {
	t.Helper()
	s := boardColumnsTestSchema(t).Schema
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), m).HasError())
	return st
}

// boardColumnsTestPlanned is a two-column plan: the first column is renamed and
// limited, the second left to the service (its computed values unknown).
func boardColumnsTestPlanned(t *testing.T) types.List {
	return boardColumnsTestList(
		t,
		boardColumnsTestObject(t, "", "Backlog", "incoming", 0, types.BoolValue(false), "", map[string]string{"User Story": "New"}),
		boardColumnsTestObject(t, "", "Done", "outgoing", 0, types.BoolValue(false), "", map[string]string{"User Story": "Closed"}),
	)
}

func boardColumnsTestWritten(names ...string) *[]azwork.BoardColumn {
	in, out := azwork.BoardColumnTypeValues.Incoming, azwork.BoardColumnTypeValues.Outgoing
	cols := []azwork.BoardColumn{}
	for i, n := range names {
		id := uuid.MustParse("22222222-0000-0000-0000-00000000000" + string(rune('1'+i)))
		ct, limit := in, 0
		if i == len(names)-1 {
			ct = out
		}
		name := n
		state := "New"
		if ct == out {
			state = "Closed"
		}
		cols = append(cols, azwork.BoardColumn{Id: &id, Name: &name, ColumnType: &ct, ItemLimit: &limit, StateMappings: &map[string]string{"User Story": state}})
	}
	return &cols
}

// boardColumnsTestCreate creates through the framework server, which hands the resource
// the private state that records what the board had.
func boardColumnsTestCreate(t *testing.T, mock *azdosdkmocks.MockWorkClient, m *boardColumnsModel) *resource.CreateResponse {
	t.Helper()
	r := boardColumnsTestResource(mock)
	h := newWorkAdoptionHarness(t, "betterado_board_columns", r.client, func() resource.Resource { return r })
	raw, _, diags := h.create(context.Background(), boardColumnsTestPlan(t, m).Raw)
	return &resource.CreateResponse{State: tfsdk.State{Schema: boardColumnsTestSchema(t).Schema, Raw: raw}, Diagnostics: diags}
}

func boardColumnsTestSettleFast(t *testing.T) {
	t.Helper()
	oldInterval, oldTimeout := boardColumnsPollInterval, boardColumnsPollTimeout
	boardColumnsPollInterval, boardColumnsPollTimeout = time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { boardColumnsPollInterval, boardColumnsPollTimeout = oldInterval, oldTimeout })
}

func boardColumnsTestNotFound() error {
	status := http.StatusNotFound
	return azuredevops.WrappedError{StatusCode: &status}
}

func TestBoardColumnsResource_Create_BuildsStateFromTheWriteResponse(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	// The live board holds its default columns, whose ids the write continues.
	mock.EXPECT().GetBoardColumns(gomock.Any(), gomock.Any()).Return(boardColumnsTestWritten("New", "Closed"), nil).Times(1)
	mock.EXPECT().UpdateBoardColumns(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azwork.UpdateBoardColumnsArgs) (*[]azwork.BoardColumn, error) {
			assert.Equal(t, boardColumnsTestProject, *args.Project)
			assert.Equal(t, boardColumnsTestTeam, *args.Team)
			assert.Equal(t, boardColumnsTestBoard, *args.Board)
			body := *args.BoardColumns
			require.Len(t, body, 2)
			require.NotNil(t, body[0].Id, "the default incoming column is continued")
			assert.Equal(t, "22222222-0000-0000-0000-000000000001", body[0].Id.String())
			return boardColumnsTestWritten("Backlog", "Done"), nil
		},
	).Times(1)

	resp := boardColumnsTestCreate(t, mock, boardColumnsTestModel(boardColumnsTestPlanned(t)))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got boardColumnsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, boardColumnsID(boardColumnsTestProject, boardColumnsTestTeam, boardColumnsTestBoard), got.ID.ValueString())
	cols, _ := boardColumnsElements(context.Background(), got.Columns)
	require.Len(t, cols, 2)
	assert.Equal(t, "Backlog", cols[0].Name.ValueString())
	assert.Equal(t, "22222222-0000-0000-0000-000000000001", cols[0].ID.ValueString())
}

// The service can answer a write with the previous columns and serve the new
// ones a moment later: state comes from the poll, never from the stale answer.
func TestBoardColumnsResource_Update_PollsPastAStaleWriteResponse(t *testing.T) {
	boardColumnsTestSettleFast(t)
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateBoardColumns(gomock.Any(), gomock.Any()).Return(boardColumnsTestWritten("New", "Closed"), nil).Times(1)
	gomock.InOrder(
		mock.EXPECT().GetBoardColumns(gomock.Any(), gomock.Any()).Return(boardColumnsTestWritten("New", "Closed"), nil).Times(1),
		mock.EXPECT().GetBoardColumns(gomock.Any(), gomock.Any()).Return(boardColumnsTestWritten("Backlog", "Done"), nil).Times(1),
	)

	prior := boardColumnsTestPrior(t)
	stateModel := boardColumnsTestModel(prior)
	stateModel.ID = types.StringValue("x")
	resp := &resource.UpdateResponse{State: boardColumnsTestState(t, stateModel)}
	boardColumnsTestResource(mock).Update(context.Background(), resource.UpdateRequest{
		Plan:  boardColumnsTestPlan(t, boardColumnsTestModel(boardColumnsTestPlanned(t))),
		State: boardColumnsTestState(t, stateModel),
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got boardColumnsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	cols, _ := boardColumnsElements(context.Background(), got.Columns)
	require.Len(t, cols, 2)
	assert.Equal(t, []string{"Backlog", "Done"}, []string{cols[0].Name.ValueString(), cols[1].Name.ValueString()})
}

func TestBoardColumnsResource_Update_TimesOutWithAClearErrorAndKeepsTheWrite(t *testing.T) {
	boardColumnsTestSettleFast(t)
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateBoardColumns(gomock.Any(), gomock.Any()).Return(boardColumnsTestWritten("New", "Closed"), nil).Times(1)
	mock.EXPECT().GetBoardColumns(gomock.Any(), gomock.Any()).Return(boardColumnsTestWritten("New", "Closed"), nil).AnyTimes()

	stateModel := boardColumnsTestModel(boardColumnsTestPrior(t))
	stateModel.ID = types.StringValue("x")
	resp := &resource.UpdateResponse{State: boardColumnsTestState(t, stateModel)}
	boardColumnsTestResource(mock).Update(context.Background(), resource.UpdateRequest{
		Plan:  boardColumnsTestPlan(t, boardColumnsTestModel(boardColumnsTestPlanned(t))),
		State: boardColumnsTestState(t, stateModel),
	}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not show the written values")
}

func TestBoardColumnsResource_Update_WriteErrorIsReported(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateBoardColumns(gomock.Any(), gomock.Any()).Return(nil, errors.New("TF400499: boom")).Times(1)
	stateModel := boardColumnsTestModel(boardColumnsTestPrior(t))
	stateModel.ID = types.StringValue("x")
	resp := &resource.UpdateResponse{State: boardColumnsTestState(t, stateModel)}
	boardColumnsTestResource(mock).Update(context.Background(), resource.UpdateRequest{
		Plan:  boardColumnsTestPlan(t, boardColumnsTestModel(boardColumnsTestPlanned(t))),
		State: boardColumnsTestState(t, stateModel),
	}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestBoardColumnsResource_Read(t *testing.T) {
	ctx := context.Background()
	stateModel := boardColumnsTestModel(boardColumnsTestPrior(t))
	stateModel.ID = types.StringValue("x")

	t.Run("refreshes state", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mock := azdosdkmocks.NewMockWorkClient(ctrl)
		mock.EXPECT().GetBoardColumns(gomock.Any(), gomock.Any()).Return(boardColumnsTestWritten("Backlog", "Done"), nil)
		resp := &resource.ReadResponse{State: boardColumnsTestState(t, stateModel)}
		boardColumnsTestResource(mock).Read(ctx, resource.ReadRequest{State: boardColumnsTestState(t, stateModel)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got boardColumnsModel
		require.False(t, resp.State.Get(ctx, &got).HasError())
		cols, _ := boardColumnsElements(ctx, got.Columns)
		assert.Equal(t, "Backlog", cols[0].Name.ValueString())
	})
	t.Run("404 removes the resource", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mock := azdosdkmocks.NewMockWorkClient(ctrl)
		mock.EXPECT().GetBoardColumns(gomock.Any(), gomock.Any()).Return(nil, boardColumnsTestNotFound())
		resp := &resource.ReadResponse{State: boardColumnsTestState(t, stateModel)}
		boardColumnsTestResource(mock).Read(ctx, resource.ReadRequest{State: boardColumnsTestState(t, stateModel)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("an empty answer removes the resource", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mock := azdosdkmocks.NewMockWorkClient(ctrl)
		mock.EXPECT().GetBoardColumns(gomock.Any(), gomock.Any()).Return(&[]azwork.BoardColumn{}, nil)
		resp := &resource.ReadResponse{State: boardColumnsTestState(t, stateModel)}
		boardColumnsTestResource(mock).Read(ctx, resource.ReadRequest{State: boardColumnsTestState(t, stateModel)}, resp)
		require.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("another error is returned, never read as gone", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mock := azdosdkmocks.NewMockWorkClient(ctrl)
		mock.EXPECT().GetBoardColumns(gomock.Any(), gomock.Any()).Return(nil, errors.New("server error"))
		resp := &resource.ReadResponse{State: boardColumnsTestState(t, stateModel)}
		boardColumnsTestResource(mock).Read(ctx, resource.ReadRequest{State: boardColumnsTestState(t, stateModel)}, resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
}

func TestBoardColumnsResource_ImportState(t *testing.T) {
	ctx := context.Background()
	s := boardColumnsTestSchema(t).Schema
	newResp := func() *resource.ImportStateResponse {
		return &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}}
	}
	resp := newResp()
	boardColumnsTestResource(nil).ImportState(ctx, resource.ImportStateRequest{ID: boardColumnsTestProject + "/" + boardColumnsTestTeam + "/" + boardColumnsTestBoard}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got boardColumnsModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, boardColumnsTestBoard, got.Board.ValueString())
	assert.Equal(t, boardColumnsTestTeam, got.TeamID.ValueString())

	bad := newResp()
	boardColumnsTestResource(nil).ImportState(ctx, resource.ImportStateRequest{ID: "nope"}, bad)
	assert.True(t, bad.Diagnostics.HasError())
}

func TestBoardColumnsDataSource_Read(t *testing.T) {
	ctx := context.Background()
	var sresp datasource.SchemaResponse
	NewBoardColumnsDataSource().Schema(ctx, datasource.SchemaRequest{}, &sresp)
	require.False(t, sresp.Diagnostics.HasError())
	s := sresp.Schema

	read := func(mock *azdosdkmocks.MockWorkClient) (*datasource.ReadResponse, error) {
		cfg := tfsdk.Config{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
		model := boardColumnsModel{
			ID: types.StringNull(), ProjectID: types.StringValue(boardColumnsTestProject), TeamID: types.StringValue(boardColumnsTestTeam),
			Board: types.StringValue(boardColumnsTestBoard), Columns: types.ListNull(types.ObjectType{AttrTypes: boardColumnAttrTypes}),
		}
		st := tfsdk.State{Schema: s, Raw: cfg.Raw}
		require.False(t, st.Set(ctx, &model).HasError())
		d := &BoardColumnsDataSource{client: &client.AggregatedClient{WorkClient: mock, Ctx: ctx}}
		resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: st.Raw}}
		d.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: st.Raw}}, resp)
		return resp, nil
	}

	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetBoardColumns(gomock.Any(), gomock.Any()).Return(boardColumnsTestWritten("New", "Closed"), nil)
	resp, _ := read(mock)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got boardColumnsModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, boardColumnsID(boardColumnsTestProject, boardColumnsTestTeam, boardColumnsTestBoard), got.ID.ValueString())
	cols, _ := boardColumnsElements(ctx, got.Columns)
	require.Len(t, cols, 2)
	assert.Equal(t, "outgoing", cols[1].ColumnType.ValueString())

	mock2 := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	mock2.EXPECT().GetBoardColumns(gomock.Any(), gomock.Any()).Return(nil, boardColumnsTestNotFound())
	resp, _ = read(mock2)
	assert.True(t, resp.Diagnostics.HasError(), "a missing board is an error for a data source")
}
