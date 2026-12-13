//go:build all || work

package work

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func boardOptionsTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewBoardOptionsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	return resp
}

func boardOptionsTestResource(mock *azdosdkmocks.MockWorkClient) *BoardOptionsResource {
	return &BoardOptionsResource{client: &client.AggregatedClient{WorkClient: mock}}
}

func boardOptionsTestModel(options map[string]string) boardOptionsModel {
	elems := map[string]attr.Value{}
	for k, v := range options {
		elems[k] = types.StringValue(v)
	}
	return boardOptionsModel{
		ID:        types.StringNull(),
		ProjectID: types.StringValue(boardListsTestProject),
		TeamID:    types.StringValue(boardListsTestTeam),
		Board:     types.StringValue("Stories"),
		Options:   types.MapValueMust(types.StringType, elems),
	}
}

func boardOptionsTestState(t *testing.T, model boardOptionsModel) tfsdk.State {
	t.Helper()
	s := boardOptionsTestSchema(t).Schema
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &model).HasError())
	return st
}

func boardOptionsTestPlan(t *testing.T, model boardOptionsModel) tfsdk.Plan {
	t.Helper()
	st := boardOptionsTestState(t, model)
	return tfsdk.Plan{Schema: st.Schema, Raw: st.Raw}
}

func boardOptionsTestEmptyState(t *testing.T) tfsdk.State {
	t.Helper()
	s := boardOptionsTestSchema(t).Schema
	return tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
}

func boardOptionsTestGet(t *testing.T, st tfsdk.State) boardOptionsModel {
	t.Helper()
	var got boardOptionsModel
	require.False(t, st.Get(context.Background(), &got).HasError())
	return got
}

func TestBoardOptionsResource_Schema(t *testing.T) {
	s := boardOptionsTestSchema(t).Schema
	for _, name := range []string{"project_id", "team_id", "board", "options"} {
		assert.True(t, s.Attributes[name].IsRequired(), name)
	}
	assert.True(t, s.Attributes["id"].IsComputed())
}

func TestBoardOptionsResource_Create_SendsTheOptionsAndKeepsThePlan(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	// No GetBoard is expected: the state is the plan, never a read issued after the write.
	mock.EXPECT().SetBoardOptions(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adowork.SetBoardOptionsArgs) (*map[string]string, error) {
			assert.Equal(t, boardListsTestProject, *args.Project)
			assert.Equal(t, boardListsTestTeam, *args.Team)
			assert.Equal(t, "Stories", *args.Id)
			assert.Equal(t, map[string]string{"alpha": "1", "beta": "two"}, *args.Options)
			// The service answers with more than was written and without one key.
			return &map[string]string{"alpha": "1", "other": "x"}, nil
		},
	)
	plan := boardOptionsTestModel(map[string]string{"alpha": "1", "beta": "two"})
	resp := &resource.CreateResponse{State: boardOptionsTestEmptyState(t)}
	boardOptionsTestResource(mock).Create(context.Background(), resource.CreateRequest{Plan: boardOptionsTestPlan(t, plan)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	got := boardOptionsTestGet(t, resp.State)
	assert.Equal(t, boardListsTestProject+"/"+boardListsTestTeam+"/Stories", got.ID.ValueString())
	assert.True(t, plan.Options.Equal(got.Options))
}

func TestBoardOptionsResource_Create_ServiceStoredAnotherValue(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	mock.EXPECT().SetBoardOptions(gomock.Any(), gomock.Any()).Return(&map[string]string{"alpha": "changed"}, nil)
	resp := &resource.CreateResponse{State: boardOptionsTestEmptyState(t)}
	boardOptionsTestResource(mock).Create(context.Background(), resource.CreateRequest{Plan: boardOptionsTestPlan(t, boardOptionsTestModel(map[string]string{"alpha": "1"}))}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), `"alpha" is "changed", wanted "1"`)
}

func TestBoardOptionsResource_Create_ErrorIsReturned(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	mock.EXPECT().SetBoardOptions(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp := &resource.CreateResponse{State: boardOptionsTestEmptyState(t)}
	boardOptionsTestResource(mock).Create(context.Background(), resource.CreateRequest{Plan: boardOptionsTestPlan(t, boardOptionsTestModel(map[string]string{"alpha": "1"}))}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

// The options were written, so the resource is tracked even when the answer does not show them.
func TestBoardOptionsResource_Create_KeepsStateWhenTheAnswerDiffers(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	mock.EXPECT().SetBoardOptions(gomock.Any(), gomock.Any()).Return(&map[string]string{"alpha": "changed"}, nil)
	resp := &resource.CreateResponse{State: boardOptionsTestEmptyState(t)}
	boardOptionsTestResource(mock).Create(context.Background(), resource.CreateRequest{Plan: boardOptionsTestPlan(t, boardOptionsTestModel(map[string]string{"alpha": "1"}))}, resp)
	require.True(t, resp.Diagnostics.HasError())
	require.False(t, resp.State.Raw.IsNull(), "the write happened: the state is saved before the error is returned")
	assert.True(t, resp.State.Raw.IsFullyKnown())
	assert.Equal(t, "alpha", func() string {
		for k := range boardOptionsTestGet(t, resp.State).Options.Elements() {
			return k
		}
		return ""
	}())
}

func TestBoardOptionsResource_Create_RefusedWriteKeepsNoState(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	mock.EXPECT().SetBoardOptions(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp := &resource.CreateResponse{State: boardOptionsTestEmptyState(t)}
	boardOptionsTestResource(mock).Create(context.Background(), resource.CreateRequest{Plan: boardOptionsTestPlan(t, boardOptionsTestModel(map[string]string{"alpha": "1"}))}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())
}

func TestBoardOptionsResource_Update_WritesTheNewOptions(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	mock.EXPECT().SetBoardOptions(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adowork.SetBoardOptionsArgs) (*map[string]string, error) {
			assert.Equal(t, map[string]string{"alpha": "2"}, *args.Options)
			return nil, nil
		},
	)
	plan := boardOptionsTestModel(map[string]string{"alpha": "2"})
	plan.ID = types.StringValue(boardOptionsResourceID(boardListsTestProject, boardListsTestTeam, "Stories"))
	st := boardOptionsTestState(t, boardOptionsTestModel(map[string]string{"alpha": "1"}))
	resp := &resource.UpdateResponse{State: st}
	boardOptionsTestResource(mock).Update(context.Background(), resource.UpdateRequest{Plan: boardOptionsTestPlan(t, plan)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, plan.Options.Equal(boardOptionsTestGet(t, resp.State).Options))
}

func TestBoardOptionsResource_Read(t *testing.T) {
	prior := boardOptionsTestModel(map[string]string{"alpha": "1"})
	prior.ID = types.StringValue(boardOptionsResourceID(boardListsTestProject, boardListsTestTeam, "Stories"))

	t.Run("board exists keeps the state", func(t *testing.T) {
		mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
		mock.EXPECT().GetBoard(gomock.Any(), gomock.Any()).Return(&adowork.Board{}, nil)
		resp := &resource.ReadResponse{State: boardOptionsTestState(t, prior)}
		boardOptionsTestResource(mock).Read(context.Background(), resource.ReadRequest{State: boardOptionsTestState(t, prior)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, prior.Options.Equal(boardOptionsTestGet(t, resp.State).Options))
	})

	t.Run("board gone removes the resource", func(t *testing.T) {
		mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
		status := http.StatusNotFound
		mock.EXPECT().GetBoard(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &status})
		resp := &resource.ReadResponse{State: boardOptionsTestState(t, prior)}
		boardOptionsTestResource(mock).Read(context.Background(), resource.ReadRequest{State: boardOptionsTestState(t, prior)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})

	t.Run("another error is returned", func(t *testing.T) {
		mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
		mock.EXPECT().GetBoard(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		resp := &resource.ReadResponse{State: boardOptionsTestState(t, prior)}
		boardOptionsTestResource(mock).Read(context.Background(), resource.ReadRequest{State: boardOptionsTestState(t, prior)}, resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull(), "an error that is not a 404 must not drop the resource")
	})
}

func TestBoardOptionsResource_Delete_MakesNoCall(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	resp := &resource.DeleteResponse{}
	boardOptionsTestResource(mock).Delete(context.Background(), resource.DeleteRequest{State: boardOptionsTestState(t, boardOptionsTestModel(map[string]string{"a": "b"}))}, resp)
	assert.False(t, resp.Diagnostics.HasError())
}

func TestBoardOptionsResource_ImportState(t *testing.T) {
	r := boardOptionsTestResource(azdosdkmocks.NewMockWorkClient(gomock.NewController(t)))

	resp := &resource.ImportStateResponse{State: boardOptionsTestEmptyState(t)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: boardListsTestProject + "/" + boardListsTestTeam + "/Stories"}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := boardOptionsTestGet(t, resp.State)
	assert.Equal(t, boardListsTestProject, got.ProjectID.ValueString())
	assert.Equal(t, boardListsTestTeam, got.TeamID.ValueString())
	assert.Equal(t, "Stories", got.Board.ValueString())
	assert.Equal(t, boardListsTestProject+"/"+boardListsTestTeam+"/Stories", got.ID.ValueString())
	assert.Empty(t, got.Options.Elements())

	for _, bad := range []string{"", "Stories", "x/y/Stories", boardListsTestProject + "/" + boardListsTestTeam, boardListsTestProject + "/" + boardListsTestTeam + "/", boardListsTestProject + "/" + boardListsTestTeam + "/a/b"} {
		bad := bad
		resp := &resource.ImportStateResponse{State: boardOptionsTestEmptyState(t)}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, resp)
		assert.True(t, resp.Diagnostics.HasError(), "import id %q must be rejected", bad)
	}
}

func TestBoardOptionsCheckEcho(t *testing.T) {
	want := map[string]string{"a": "1", "b": "2"}
	assert.NoError(t, boardOptionsCheckEcho(want, nil))
	assert.NoError(t, boardOptionsCheckEcho(want, &map[string]string{}))
	assert.NoError(t, boardOptionsCheckEcho(want, &map[string]string{"a": "1", "b": "2", "extra": "z"}))
	assert.Error(t, boardOptionsCheckEcho(want, &map[string]string{"b": "3"}))
}
