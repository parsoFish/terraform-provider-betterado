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
	boardRowsTestProject = "6ddb680c-093d-4953-9561-2266eb7af800"
	boardRowsTestTeam    = "38554ab3-9894-475a-b85f-f4b5e3c6167b"
	boardRowsTestBoard   = "Features"
)

func boardRowsTestResource(mock *azdosdkmocks.MockWorkClient) *BoardRowsResource {
	return &BoardRowsResource{client: &client.AggregatedClient{WorkClient: mock, Ctx: context.Background()}}
}

func boardRowsTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewBoardRowsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func boardRowsTestModel(rows types.List) *boardRowsModel {
	return &boardRowsModel{
		ID:        types.StringUnknown(),
		ProjectID: types.StringValue(boardRowsTestProject),
		TeamID:    types.StringValue(boardRowsTestTeam),
		Board:     types.StringValue(boardRowsTestBoard),
		Rows:      rows,
	}
}

func boardRowsTestPlan(t *testing.T, m *boardRowsModel) tfsdk.Plan {
	t.Helper()
	s := boardRowsTestSchema(t).Schema
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), m).HasError())
	return plan
}

func boardRowsTestState(t *testing.T, m *boardRowsModel) tfsdk.State {
	t.Helper()
	s := boardRowsTestSchema(t).Schema
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), m).HasError())
	return st
}

// boardRowsTestPlanned is a two-lane plan: the default lane and "Expedite".
func boardRowsTestPlanned() types.List {
	return boardRowsTestList(boardRowsTestObject("?", "", "?"), boardRowsTestObject("?", "Expedite", "#ff0000"))
}

// boardRowsTestPrior is what state holds before an update.
func boardRowsTestPrior() types.List {
	return boardRowsTestList(
		boardRowsTestObject(uuid.UUID{}.String(), "", ""),
		boardRowsTestObject(boardRowsTestLaneA, "Old lane", "#00ff00"),
	)
}

func boardRowsTestWritten(laneName, color string) *[]azwork.BoardRow {
	return &[]azwork.BoardRow{
		boardRowsTestRow(uuid.UUID{}, "", ""),
		boardRowsTestRow(uuid.MustParse(boardRowsTestLaneA), laneName, color),
	}
}

func boardRowsTestSettleFast(t *testing.T) {
	t.Helper()
	oldInterval, oldTimeout := boardRowsPollInterval, boardRowsPollTimeout
	boardRowsPollInterval, boardRowsPollTimeout = time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { boardRowsPollInterval, boardRowsPollTimeout = oldInterval, oldTimeout })
}

func boardRowsTestNotFound() error {
	status := http.StatusNotFound
	return azuredevops.WrappedError{StatusCode: &status}
}

func boardRowsTestUpdateWith(t *testing.T, mock *azdosdkmocks.MockWorkClient) *resource.UpdateResponse {
	t.Helper()
	stateModel := boardRowsTestModel(boardRowsTestPrior())
	stateModel.ID = types.StringValue("x")
	resp := &resource.UpdateResponse{State: boardRowsTestState(t, stateModel)}
	boardRowsTestResource(mock).Update(context.Background(), resource.UpdateRequest{
		Plan:  boardRowsTestPlan(t, boardRowsTestModel(boardRowsTestPlanned())),
		State: boardRowsTestState(t, stateModel),
	}, resp)
	return resp
}

func TestBoardRowsResource_Create_BuildsStateFromTheWriteResponse(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	// The live board holds the default lane and one lane whose id the write continues.
	mock.EXPECT().GetBoardRows(gomock.Any(), gomock.Any()).Return(boardRowsTestWritten("Old lane", "#00ff00"), nil).Times(1)
	mock.EXPECT().UpdateBoardRows(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azwork.UpdateBoardRowsArgs) (*[]azwork.BoardRow, error) {
			assert.Equal(t, boardRowsTestProject, *args.Project)
			assert.Equal(t, boardRowsTestTeam, *args.Team)
			assert.Equal(t, boardRowsTestBoard, *args.Board)
			body := *args.BoardRows
			require.Len(t, body, 2)
			assert.Equal(t, uuid.UUID{}, *body[0].Id)
			require.NotNil(t, body[1].Id, "the live lane at the same position is continued")
			assert.Equal(t, boardRowsTestLaneA, body[1].Id.String())
			return boardRowsTestWritten("Expedite", "#ff0000"), nil
		},
	).Times(1)

	s := boardRowsTestSchema(t).Schema
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	boardRowsTestResource(mock).Create(context.Background(), resource.CreateRequest{Plan: boardRowsTestPlan(t, boardRowsTestModel(boardRowsTestPlanned()))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got boardRowsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, boardRowsID(boardRowsTestProject, boardRowsTestTeam, boardRowsTestBoard), got.ID.ValueString())
	rows, _ := boardRowsElements(context.Background(), got.Rows)
	require.Len(t, rows, 2)
	assert.True(t, rows[0].Name.IsNull())
	assert.Equal(t, "Expedite", rows[1].Name.ValueString())
	assert.Equal(t, "#ff0000", rows[1].Color.ValueString())
}

func TestBoardRowsResource_Create_ReadFailureBeforeTheWriteIsReported(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetBoardRows(gomock.Any(), gomock.Any()).Return(nil, errors.New("TF400497: no team field"))
	s := boardRowsTestSchema(t).Schema
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	boardRowsTestResource(mock).Create(context.Background(), resource.CreateRequest{Plan: boardRowsTestPlan(t, boardRowsTestModel(boardRowsTestPlanned()))}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "TF400497")
}

func TestBoardRowsResource_Update_PollsPastAStaleRead(t *testing.T) {
	boardRowsTestSettleFast(t)
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	// The write's response still shows the old lane, and so does the first read.
	mock.EXPECT().UpdateBoardRows(gomock.Any(), gomock.Any()).Return(boardRowsTestWritten("Old lane", "#00ff00"), nil).Times(1)
	gomock.InOrder(
		mock.EXPECT().GetBoardRows(gomock.Any(), gomock.Any()).Return(boardRowsTestWritten("Old lane", "#00ff00"), nil).Times(1),
		mock.EXPECT().GetBoardRows(gomock.Any(), gomock.Any()).Return(boardRowsTestWritten("Expedite", "#ff0000"), nil).Times(1),
	)
	resp := boardRowsTestUpdateWith(t, mock)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got boardRowsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	rows, _ := boardRowsElements(context.Background(), got.Rows)
	require.Len(t, rows, 2)
	assert.Equal(t, "Expedite", rows[1].Name.ValueString(), "state shows what was written, not the stale read")
}

func TestBoardRowsResource_Update_TimesOutWithAClearErrorAndKeepsTheWrite(t *testing.T) {
	boardRowsTestSettleFast(t)
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateBoardRows(gomock.Any(), gomock.Any()).Return(boardRowsTestWritten("Old lane", "#00ff00"), nil).Times(1)
	mock.EXPECT().GetBoardRows(gomock.Any(), gomock.Any()).Return(boardRowsTestWritten("Old lane", "#00ff00"), nil).AnyTimes()
	resp := boardRowsTestUpdateWith(t, mock)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not show the written values")
}

func TestBoardRowsResource_Update_WriteErrorIsReported(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateBoardRows(gomock.Any(), gomock.Any()).Return(nil, errors.New("TF400499: boom")).Times(1)
	resp := boardRowsTestUpdateWith(t, mock)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestBoardRowsResource_Read(t *testing.T) {
	ctx := context.Background()
	stateModel := boardRowsTestModel(boardRowsTestPrior())
	stateModel.ID = types.StringValue("x")
	read := func(mock *azdosdkmocks.MockWorkClient) *resource.ReadResponse {
		resp := &resource.ReadResponse{State: boardRowsTestState(t, stateModel)}
		boardRowsTestResource(mock).Read(ctx, resource.ReadRequest{State: boardRowsTestState(t, stateModel)}, resp)
		return resp
	}

	t.Run("refreshes state", func(t *testing.T) {
		mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
		mock.EXPECT().GetBoardRows(gomock.Any(), gomock.Any()).Return(boardRowsTestWritten("Expedite", "#ff0000"), nil)
		resp := read(mock)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got boardRowsModel
		require.False(t, resp.State.Get(ctx, &got).HasError())
		rows, _ := boardRowsElements(ctx, got.Rows)
		assert.Equal(t, "Expedite", rows[1].Name.ValueString())
	})
	t.Run("404 removes the resource", func(t *testing.T) {
		mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
		mock.EXPECT().GetBoardRows(gomock.Any(), gomock.Any()).Return(nil, boardRowsTestNotFound())
		resp := read(mock)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("an empty answer removes the resource", func(t *testing.T) {
		mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
		mock.EXPECT().GetBoardRows(gomock.Any(), gomock.Any()).Return(&[]azwork.BoardRow{}, nil)
		resp := read(mock)
		require.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("another error is returned, never read as gone", func(t *testing.T) {
		mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
		mock.EXPECT().GetBoardRows(gomock.Any(), gomock.Any()).Return(nil, errors.New("server error"))
		resp := read(mock)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
}

func TestBoardRowsResource_Delete(t *testing.T) {
	ctx := context.Background()
	stateModel := boardRowsTestModel(boardRowsTestPrior())
	stateModel.ID = types.StringValue("x")
	del := func(mock *azdosdkmocks.MockWorkClient) *resource.DeleteResponse {
		resp := &resource.DeleteResponse{State: boardRowsTestState(t, stateModel)}
		boardRowsTestResource(mock).Delete(ctx, resource.DeleteRequest{State: boardRowsTestState(t, stateModel)}, resp)
		return resp
	}

	t.Run("writes the default lane alone", func(t *testing.T) {
		mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
		mock.EXPECT().UpdateBoardRows(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args azwork.UpdateBoardRowsArgs) (*[]azwork.BoardRow, error) {
				body := *args.BoardRows
				require.Len(t, body, 1)
				assert.Equal(t, uuid.UUID{}, *body[0].Id)
				assert.Nil(t, body[0].Name)
				return &body, nil
			},
		)
		assert.False(t, del(mock).Diagnostics.HasError())
	})
	t.Run("a board that is already gone is not an error", func(t *testing.T) {
		mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
		mock.EXPECT().UpdateBoardRows(gomock.Any(), gomock.Any()).Return(nil, boardRowsTestNotFound())
		assert.False(t, del(mock).Diagnostics.HasError())
	})
	t.Run("another error is reported", func(t *testing.T) {
		mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
		mock.EXPECT().UpdateBoardRows(gomock.Any(), gomock.Any()).Return(nil, errors.New("server error"))
		resp := del(mock)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "server error")
	})
}

func TestBoardRowsResource_ImportState(t *testing.T) {
	ctx := context.Background()
	s := boardRowsTestSchema(t).Schema
	newResp := func() *resource.ImportStateResponse {
		return &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}}
	}
	resp := newResp()
	boardRowsTestResource(nil).ImportState(ctx, resource.ImportStateRequest{ID: boardRowsTestProject + "/" + boardRowsTestTeam + "/" + boardRowsTestBoard}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got boardRowsModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, boardRowsTestBoard, got.Board.ValueString())
	assert.Equal(t, boardRowsTestTeam, got.TeamID.ValueString())

	bad := newResp()
	boardRowsTestResource(nil).ImportState(ctx, resource.ImportStateRequest{ID: "nope"}, bad)
	assert.True(t, bad.Diagnostics.HasError())
}

func TestBoardRowsDataSource_Read(t *testing.T) {
	ctx := context.Background()
	var sresp datasource.SchemaResponse
	NewBoardRowsDataSource().Schema(ctx, datasource.SchemaRequest{}, &sresp)
	require.False(t, sresp.Diagnostics.HasError())
	s := sresp.Schema

	read := func(mock *azdosdkmocks.MockWorkClient) *datasource.ReadResponse {
		raw := tftypes.NewValue(s.Type().TerraformType(ctx), nil)
		model := boardRowsModel{
			ID: types.StringNull(), ProjectID: types.StringValue(boardRowsTestProject), TeamID: types.StringValue(boardRowsTestTeam),
			Board: types.StringValue(boardRowsTestBoard), Rows: boardRowsNullList(),
		}
		st := tfsdk.State{Schema: s, Raw: raw}
		require.False(t, st.Set(ctx, &model).HasError())
		d := &BoardRowsDataSource{client: &client.AggregatedClient{WorkClient: mock, Ctx: ctx}}
		resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: st.Raw}}
		d.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: st.Raw}}, resp)
		return resp
	}

	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	mock.EXPECT().GetBoardRows(gomock.Any(), gomock.Any()).Return(boardRowsTestWritten("Expedite", "#ff0000"), nil)
	resp := read(mock)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got boardRowsModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, boardRowsID(boardRowsTestProject, boardRowsTestTeam, boardRowsTestBoard), got.ID.ValueString())
	rows, _ := boardRowsElements(ctx, got.Rows)
	require.Len(t, rows, 2)
	assert.True(t, rows[0].Name.IsNull())
	assert.Equal(t, uuid.UUID{}.String(), rows[0].ID.ValueString())
	assert.Equal(t, "#ff0000", rows[1].Color.ValueString())

	failing := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	failing.EXPECT().GetBoardRows(gomock.Any(), gomock.Any()).Return(nil, errors.New("server error"))
	assert.True(t, read(failing).Diagnostics.HasError())

	empty := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	empty.EXPECT().GetBoardRows(gomock.Any(), gomock.Any()).Return(nil, nil)
	assert.True(t, read(empty).Diagnostics.HasError())
}
