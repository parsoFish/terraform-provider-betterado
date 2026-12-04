//go:build all || workitemtracking

package workitemtracking

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	iterationTestProjectID = "22222222-2222-2222-2222-222222222222"
	iterationTestNodeUUID  = "11111111-1111-1111-1111-111111111111"
)

func iterationTestSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewIterationResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "Schema() diagnostics: %v", resp.Diagnostics)
	return resp.Schema
}

func iterationTestNullModel() iterationModel {
	return iterationModel{
		ID: types.StringNull(), ProjectID: types.StringNull(), Name: types.StringNull(),
		Path: types.StringNull(), FullPath: types.StringNull(), NodeID: types.Int64Null(),
		StartDate: types.StringNull(), FinishDate: types.StringNull(),
	}
}

func iterationTestRaw(t *testing.T, m iterationModel) tftypes.Value {
	t.Helper()
	s := iterationTestSchema(t)
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan.Raw
}

func iterationTestNullRaw(t *testing.T) tftypes.Value {
	s := iterationTestSchema(t)
	return tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)
}

func iterationTestResource(t *testing.T) (*IterationResource, *azdosdkmocks.MockWorkitemtrackingClient) {
	t.Helper()
	fastInterval := iterationPollInterval
	iterationPollInterval = time.Millisecond
	t.Cleanup(func() { iterationPollInterval = fastInterval })
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
	return &IterationResource{client: &client.AggregatedClient{WorkItemTrackingClient: mock, Ctx: context.Background()}}, mock
}

// iterationTestNode builds the node the API answers with. apiPath is "\Project\Iteration\A\B".
func iterationTestNode(id int, name, apiPath string) *workitemtracking.WorkItemClassificationNode {
	ident := uuid.MustParse(iterationTestNodeUUID)
	structure := workitemtracking.TreeNodeStructureTypeValues.Iteration
	return &workitemtracking.WorkItemClassificationNode{
		Id: converter.Int(id), Identifier: &ident, Name: converter.String(name),
		Path: converter.String(apiPath), StructureType: &structure,
	}
}

func iterationTestStored(name, parent string, nodeID int64) iterationModel {
	return iterationModel{
		ID: types.StringValue(iterationTestNodeUUID), ProjectID: types.StringValue(iterationTestProjectID),
		Name: types.StringValue(name), Path: types.StringValue(parent),
		FullPath: types.StringValue(iterationJoinPath(parent, name)), NodeID: types.Int64Value(nodeID),
		StartDate: types.StringNull(), FinishDate: types.StringNull(),
	}
}

func iterationTestHTTPError(code int) error {
	return azuredevops.WrappedError{StatusCode: converter.Int(code), Message: converter.String("status")}
}

func TestIterationResource_Schema(t *testing.T) {
	s := iterationTestSchema(t)
	require.False(t, s.ValidateImplementation(context.Background()).HasError())
	for _, name := range []string{"id", "project_id", "name", "path", "full_path", "node_id", "start_date", "finish_date"} {
		assert.Contains(t, s.Attributes, name)
	}
	assert.True(t, s.Attributes["project_id"].IsRequired())
	assert.True(t, s.Attributes["name"].IsRequired())
	assert.True(t, s.Attributes["path"].IsOptional() && s.Attributes["path"].IsComputed(), "path is optional with a default")
	assert.True(t, s.Attributes["full_path"].IsComputed())
	assert.True(t, s.Attributes["node_id"].IsComputed())
	assert.True(t, s.Attributes["start_date"].IsOptional() && !s.Attributes["start_date"].IsComputed(), "a cleared date is null")
	assert.True(t, s.Attributes["finish_date"].IsOptional() && !s.Attributes["finish_date"].IsComputed(), "a cleared date is null")
}

func TestIterationValidateName(t *testing.T) {
	for _, ok := range []string{"Team", "Team A", "a.b", "Ünï", "x-1_2"} {
		assert.Empty(t, iterationValidateName(ok), "accepts %q", ok)
	}
	long := make([]byte, iterationNameMaxLength+1)
	for i := range long {
		long[i] = 'a'
	}
	for _, bad := range []string{"", "   ", ".", "..", "a/b", `a\b`, "a$", "a?", "a*", "a:b", `a"b`, "a&b", "a>b", "a<b", "a#b", "a%b", "a|b", "a+b", "a\tb", string(long)} {
		assert.NotEmpty(t, iterationValidateName(bad), "rejects %q", bad)
	}
}

func TestIterationValidateParentPath(t *testing.T) {
	for _, ok := range []string{"/", "/A", "/A/B", "/Team A/Sub"} {
		assert.Empty(t, iterationValidateParentPath(ok), "accepts %q", ok)
	}
	for _, bad := range []string{"", "A", "A/B", "/A/", "//A", "/A//B", "/A/a$b", `\A`, "/../A"} {
		assert.NotEmpty(t, iterationValidateParentPath(bad), "rejects %q", bad)
	}
}

func TestIterationPathHelpers(t *testing.T) {
	assert.Equal(t, "", iterationAPIPath("/"))
	assert.Equal(t, "A/B", iterationAPIPath("/A/B"))
	assert.Equal(t, "/x", iterationJoinPath("/", "x"))
	assert.Equal(t, "/A/x", iterationJoinPath("/A", "x"))
	assert.Equal(t, "/", iterationParentOf("/x"))
	assert.Equal(t, "/A", iterationParentOf("/A/x"))
	assert.Equal(t, "/", iterationParentOf("/"))
}

func TestIterationIdentityOf_RejectsIncompleteNodes(t *testing.T) {
	_, err := iterationIdentityOf(nil)
	assert.Error(t, err)
	n := iterationTestNode(5, "x", `\P\Iteration\x`)
	n.Id = nil
	_, err = iterationIdentityOf(n)
	assert.Error(t, err)
	n = iterationTestNode(5, "x", `\P\Iteration\x`)
	n.Identifier = nil
	_, err = iterationIdentityOf(n)
	assert.Error(t, err)
	n = iterationTestNode(5, "x", `\P\Iteration\x`)
	n.Path = nil
	_, err = iterationIdentityOf(n)
	assert.Error(t, err)

	id, err := iterationIdentityOf(iterationTestNode(5, "x", `\P\Iteration\A\x`))
	require.NoError(t, err)
	assert.Equal(t, iterationNodeIdentity{Identifier: iterationTestNodeUUID, NodeID: 5, Name: "x", FullPath: "/A/x"}, id)
}

func iterationTestCreate(t *testing.T, r *IterationResource, plan iterationModel) *resource.CreateResponse {
	s := iterationTestSchema(t)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: iterationTestNullRaw(t)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: iterationTestRaw(t, plan)}}, resp)
	return resp
}

func iterationTestCreatePlan(name, parent string) iterationModel {
	m := iterationTestNullModel()
	m.ProjectID = types.StringValue(iterationTestProjectID)
	m.Name = types.StringValue(name)
	m.Path = types.StringValue(parent)
	m.ID = types.StringUnknown()
	m.NodeID = types.Int64Unknown()
	m.FullPath = types.StringUnknown()
	return m
}

// The state of a created iteration comes from the create response. The mock has no
// expectation for any read, so a read after the write (which can still serve the
// tree as it was) would fail the test.
func TestIterationResource_Create_StateComesFromTheWriteResponse(t *testing.T) {
	r, mock := iterationTestResource(t)
	var got workitemtracking.CreateOrUpdateClassificationNodeArgs
	mock.EXPECT().CreateOrUpdateClassificationNode(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a workitemtracking.CreateOrUpdateClassificationNodeArgs) (*workitemtracking.WorkItemClassificationNode, error) {
			got = a
			return iterationTestNode(42, "child", `\P\Iteration\parent\child`), nil
		},
	).Times(1)

	resp := iterationTestCreate(t, r, iterationTestCreatePlan("child", "/parent"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, iterationTestProjectID, *got.Project)
	assert.Equal(t, workitemtracking.TreeStructureGroupValues.Iterations, *got.StructureGroup)
	assert.Equal(t, "parent", *got.Path)
	assert.Equal(t, "child", *got.PostedNode.Name)
	assert.Nil(t, got.PostedNode.Id)

	var state iterationModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, iterationTestNodeUUID, state.ID.ValueString())
	assert.Equal(t, int64(42), state.NodeID.ValueInt64())
	assert.Equal(t, "child", state.Name.ValueString())
	assert.Equal(t, "/parent", state.Path.ValueString())
	assert.Equal(t, "/parent/child", state.FullPath.ValueString())
	assert.Equal(t, iterationTestProjectID, state.ProjectID.ValueString())
}

func TestIterationResource_Create_UnderTheRootSendsNoPath(t *testing.T) {
	r, mock := iterationTestResource(t)
	mock.EXPECT().CreateOrUpdateClassificationNode(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a workitemtracking.CreateOrUpdateClassificationNodeArgs) (*workitemtracking.WorkItemClassificationNode, error) {
			assert.Nil(t, a.Path)
			return iterationTestNode(7, "top", `\P\Iteration\top`), nil
		},
	)
	resp := iterationTestCreate(t, r, iterationTestCreatePlan("top", "/"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state iterationModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "/", state.Path.ValueString())
	assert.Equal(t, "/top", state.FullPath.ValueString())
}

func TestIterationResource_Create_Errors(t *testing.T) {
	t.Run("API error leaves state empty", func(t *testing.T) {
		r, mock := iterationTestResource(t)
		mock.EXPECT().CreateOrUpdateClassificationNode(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		resp := iterationTestCreate(t, r, iterationTestCreatePlan("x", "/"))
		require.True(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("response without an identifier is an error", func(t *testing.T) {
		r, mock := iterationTestResource(t)
		n := iterationTestNode(1, "x", `\P\Iteration\x`)
		n.Identifier = nil
		mock.EXPECT().CreateOrUpdateClassificationNode(gomock.Any(), gomock.Any()).Return(n, nil)
		resp := iterationTestCreate(t, r, iterationTestCreatePlan("x", "/"))
		require.True(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})
}

func iterationTestRead(t *testing.T, r *IterationResource, stored iterationModel) *resource.ReadResponse {
	s := iterationTestSchema(t)
	state := tfsdk.State{Schema: s, Raw: iterationTestRaw(t, stored)}
	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	return resp
}

func TestIterationResource_Read(t *testing.T) {
	stored := iterationTestStored("old", "/", 42)

	t.Run("detects a rename and a move made outside Terraform", func(t *testing.T) {
		r, mock := iterationTestResource(t)
		mock.EXPECT().GetClassificationNodes(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, a workitemtracking.GetClassificationNodesArgs) (*[]workitemtracking.WorkItemClassificationNode, error) {
				assert.Equal(t, []int{42}, *a.Ids)
				assert.Equal(t, iterationTestProjectID, *a.Project)
				assert.Equal(t, workitemtracking.ClassificationNodesErrorPolicyValues.Omit, *a.ErrorPolicy)
				return &[]workitemtracking.WorkItemClassificationNode{*iterationTestNode(42, "new", `\P\Iteration\A\new`)}, nil
			},
		)
		resp := iterationTestRead(t, r, stored)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var state iterationModel
		require.False(t, resp.State.Get(context.Background(), &state).HasError())
		assert.Equal(t, "new", state.Name.ValueString())
		assert.Equal(t, "/A", state.Path.ValueString())
		assert.Equal(t, "/A/new", state.FullPath.ValueString())
	})

	t.Run("an omitted node is removed from state", func(t *testing.T) {
		r, mock := iterationTestResource(t)
		mock.EXPECT().GetClassificationNodes(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemClassificationNode{}, nil)
		resp := iterationTestRead(t, r, stored)
		require.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})

	t.Run("404 removes from state", func(t *testing.T) {
		r, mock := iterationTestResource(t)
		mock.EXPECT().GetClassificationNodes(gomock.Any(), gomock.Any()).Return(nil, iterationTestHTTPError(404))
		resp := iterationTestRead(t, r, stored)
		require.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})

	t.Run("any other error is returned, never treated as gone", func(t *testing.T) {
		for _, err := range []error{errors.New("boom"), iterationTestHTTPError(500), iterationTestHTTPError(403)} {
			r, mock := iterationTestResource(t)
			mock.EXPECT().GetClassificationNodes(gomock.Any(), gomock.Any()).Return(nil, err)
			resp := iterationTestRead(t, r, stored)
			require.True(t, resp.Diagnostics.HasError())
			assert.False(t, resp.State.Raw.IsNull(), "state must be kept")
		}
	})

	t.Run("an area node with that id is an error", func(t *testing.T) {
		r, mock := iterationTestResource(t)
		n := iterationTestNode(42, "x", `\P\Area\x`)
		it := workitemtracking.TreeNodeStructureTypeValues.Area
		n.StructureType = &it
		mock.EXPECT().GetClassificationNodes(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemClassificationNode{*n}, nil)
		resp := iterationTestRead(t, r, stored)
		require.True(t, resp.Diagnostics.HasError())
	})
}

func iterationTestUpdate(t *testing.T, r *IterationResource, state, plan iterationModel) *resource.UpdateResponse {
	s := iterationTestSchema(t)
	st := tfsdk.State{Schema: s, Raw: iterationTestRaw(t, state)}
	resp := &resource.UpdateResponse{State: st}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: s, Raw: iterationTestRaw(t, plan)},
		State: st,
	}, resp)
	return resp
}

func iterationTestUpdatePlan(name, parent string, stored iterationModel) iterationModel {
	m := stored
	m.Name = types.StringValue(name)
	m.Path = types.StringValue(parent)
	m.FullPath = types.StringUnknown()
	return m
}

// A rename is a PATCH at the node's current path and its state is the PATCH
// response: no read follows the write.
func TestIterationResource_Update_RenameIsInPlace(t *testing.T) {
	r, mock := iterationTestResource(t)
	stored := iterationTestStored("old", "/A", 42)
	mock.EXPECT().UpdateClassificationNode(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a workitemtracking.UpdateClassificationNodeArgs) (*workitemtracking.WorkItemClassificationNode, error) {
			assert.Equal(t, "A/old", *a.Path)
			assert.Equal(t, "new", *a.PostedNode.Name)
			return iterationTestNode(42, "new", `\P\Iteration\A\new`), nil
		},
	).Times(1)

	resp := iterationTestUpdate(t, r, stored, iterationTestUpdatePlan("new", "/A", stored))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state iterationModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "new", state.Name.ValueString())
	assert.Equal(t, "/A/new", state.FullPath.ValueString())
	assert.Equal(t, int64(42), state.NodeID.ValueInt64())
}

func TestIterationResource_Update_MoveSendsTheNodeIDToTheNewParent(t *testing.T) {
	r, mock := iterationTestResource(t)
	stored := iterationTestStored("x", "/A", 42)
	mock.EXPECT().CreateOrUpdateClassificationNode(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a workitemtracking.CreateOrUpdateClassificationNodeArgs) (*workitemtracking.WorkItemClassificationNode, error) {
			assert.Equal(t, "B/C", *a.Path)
			assert.Equal(t, 42, *a.PostedNode.Id)
			return iterationTestNode(42, "x", `\P\Iteration\B\C\x`), nil
		},
	).Times(1)

	resp := iterationTestUpdate(t, r, stored, iterationTestUpdatePlan("x", "/B/C", stored))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state iterationModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "/B/C", state.Path.ValueString())
	assert.Equal(t, "/B/C/x", state.FullPath.ValueString())
}

func TestIterationResource_Update_MoveToTheRootSendsNoPath(t *testing.T) {
	r, mock := iterationTestResource(t)
	stored := iterationTestStored("x", "/A", 42)
	mock.EXPECT().CreateOrUpdateClassificationNode(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a workitemtracking.CreateOrUpdateClassificationNodeArgs) (*workitemtracking.WorkItemClassificationNode, error) {
			assert.Nil(t, a.Path)
			return iterationTestNode(42, "x", `\P\Iteration\x`), nil
		},
	)
	resp := iterationTestUpdate(t, r, stored, iterationTestUpdatePlan("x", "/", stored))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestIterationResource_Update_RenameAndMoveInOneApply(t *testing.T) {
	r, mock := iterationTestResource(t)
	stored := iterationTestStored("old", "/A", 42)
	gomock.InOrder(
		mock.EXPECT().UpdateClassificationNode(gomock.Any(), gomock.Any()).Return(iterationTestNode(42, "new", `\P\Iteration\A\new`), nil),
		mock.EXPECT().CreateOrUpdateClassificationNode(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, a workitemtracking.CreateOrUpdateClassificationNodeArgs) (*workitemtracking.WorkItemClassificationNode, error) {
				assert.Equal(t, "B", *a.Path)
				return iterationTestNode(42, "new", `\P\Iteration\B\new`), nil
			},
		),
	)
	resp := iterationTestUpdate(t, r, stored, iterationTestUpdatePlan("new", "/B", stored))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state iterationModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "/B/new", state.FullPath.ValueString())
}

// When the move fails after the rename succeeded, state keeps the rename.
func TestIterationResource_Update_FailedMoveKeepsTheRename(t *testing.T) {
	r, mock := iterationTestResource(t)
	stored := iterationTestStored("old", "/A", 42)
	gomock.InOrder(
		mock.EXPECT().UpdateClassificationNode(gomock.Any(), gomock.Any()).Return(iterationTestNode(42, "new", `\P\Iteration\A\new`), nil),
		mock.EXPECT().CreateOrUpdateClassificationNode(gomock.Any(), gomock.Any()).Return(nil, errors.New("no such parent")),
	)
	resp := iterationTestUpdate(t, r, stored, iterationTestUpdatePlan("new", "/B", stored))
	require.True(t, resp.Diagnostics.HasError())
	var state iterationModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "new", state.Name.ValueString())
	assert.Equal(t, "/A", state.Path.ValueString())
}

func TestIterationResource_Update_FailedRenameKeepsState(t *testing.T) {
	r, mock := iterationTestResource(t)
	stored := iterationTestStored("old", "/A", 42)
	mock.EXPECT().UpdateClassificationNode(gomock.Any(), gomock.Any()).Return(nil, errors.New("conflict"))
	resp := iterationTestUpdate(t, r, stored, iterationTestUpdatePlan("new", "/A", stored))
	require.True(t, resp.Diagnostics.HasError())
	var state iterationModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "old", state.Name.ValueString())
}

func iterationTestDelete(t *testing.T, r *IterationResource, stored iterationModel) *resource.DeleteResponse {
	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: tfsdk.State{Schema: iterationTestSchema(t), Raw: iterationTestRaw(t, stored)}}, resp)
	return resp
}

func TestIterationResource_Delete_ReclassifiesToTheRootIteration(t *testing.T) {
	r, mock := iterationTestResource(t)
	stored := iterationTestStored("x", "/A", 42)
	mock.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).Return(iterationTestNode(1, "P", `\P\Iteration`), nil)
	mock.EXPECT().DeleteClassificationNode(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a workitemtracking.DeleteClassificationNodeArgs) error {
			assert.Equal(t, "A/x", *a.Path)
			assert.Equal(t, 1, *a.ReclassifyId)
			assert.Equal(t, iterationTestProjectID, *a.Project)
			return nil
		},
	)
	resp := iterationTestDelete(t, r, stored)
	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestIterationResource_Delete_Errors(t *testing.T) {
	stored := iterationTestStored("x", "/", 42)

	t.Run("already gone is fine", func(t *testing.T) {
		r, mock := iterationTestResource(t)
		mock.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).Return(iterationTestNode(1, "P", `\P\Iteration`), nil)
		mock.EXPECT().DeleteClassificationNode(gomock.Any(), gomock.Any()).Return(iterationTestHTTPError(404))
		assert.False(t, iterationTestDelete(t, r, stored).Diagnostics.HasError())
	})
	t.Run("a vanished project is fine", func(t *testing.T) {
		r, mock := iterationTestResource(t)
		mock.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).Return(nil, iterationTestHTTPError(404))
		assert.False(t, iterationTestDelete(t, r, stored).Diagnostics.HasError())
	})
	t.Run("other delete errors are returned", func(t *testing.T) {
		r, mock := iterationTestResource(t)
		mock.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).Return(iterationTestNode(1, "P", `\P\Iteration`), nil)
		mock.EXPECT().DeleteClassificationNode(gomock.Any(), gomock.Any()).Return(errors.New("403"))
		assert.True(t, iterationTestDelete(t, r, stored).Diagnostics.HasError())
	})
	t.Run("a root read failure is returned", func(t *testing.T) {
		r, mock := iterationTestResource(t)
		mock.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).Return(nil, errors.New("500"))
		assert.True(t, iterationTestDelete(t, r, stored).Diagnostics.HasError())
	})
}

func iterationTestImport(t *testing.T, r *IterationResource, id string) *resource.ImportStateResponse {
	s := iterationTestSchema(t)
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: iterationTestNullRaw(t)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
	return resp
}

func TestIterationResource_ImportState(t *testing.T) {
	t.Run("project id and iteration path", func(t *testing.T) {
		r, mock := iterationTestResource(t)
		mock.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, a workitemtracking.GetClassificationNodeArgs) (*workitemtracking.WorkItemClassificationNode, error) {
				assert.Equal(t, "Team/Sub", *a.Path)
				assert.Equal(t, iterationTestProjectID, *a.Project)
				return iterationTestNode(9, "Sub", `\P\Iteration\Team\Sub`), nil
			},
		)
		resp := iterationTestImport(t, r, iterationTestProjectID+"/Team/Sub")
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var state iterationModel
		require.False(t, resp.State.Get(context.Background(), &state).HasError())
		assert.Equal(t, iterationTestProjectID, state.ProjectID.ValueString())
		assert.Equal(t, int64(9), state.NodeID.ValueInt64())
		assert.Equal(t, "/Team", state.Path.ValueString())
		assert.Equal(t, "/Team/Sub", state.FullPath.ValueString())
	})

	t.Run("rejects malformed ids without calling the API", func(t *testing.T) {
		for _, bad := range []string{"", "Team", iterationTestProjectID, iterationTestProjectID + "/", "not-a-uuid/Team", "Project/Team"} {
			r, _ := iterationTestResource(t)
			resp := iterationTestImport(t, r, bad)
			require.True(t, resp.Diagnostics.HasError(), "id %q", bad)
			assert.Equal(t, "Invalid import ID", resp.Diagnostics.Errors()[0].Summary())
		}
	})

	t.Run("a missing iteration is a clear error", func(t *testing.T) {
		r, mock := iterationTestResource(t)
		mock.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).Return(nil, iterationTestHTTPError(404))
		resp := iterationTestImport(t, r, iterationTestProjectID+"/Nope")
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Iteration not found", resp.Diagnostics.Errors()[0].Summary())
	})
}

// A write whose response still shows the old name must not become state:
// Terraform would reject the result as inconsistent. The read is polled until it
// reflects the rename.
func TestIterationResource_Update_StaleRenameResponseIsPolledUntilItShowsTheName(t *testing.T) {
	r, mock := iterationTestResource(t)
	stored := iterationTestStored("old", "/A", 42)
	mock.EXPECT().UpdateClassificationNode(gomock.Any(), gomock.Any()).Return(iterationTestNode(42, "old", `\P\Iteration\A\old`), nil)
	gomock.InOrder(
		mock.EXPECT().GetClassificationNodes(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemClassificationNode{*iterationTestNode(42, "old", `\P\Iteration\A\old`)}, nil),
		mock.EXPECT().GetClassificationNodes(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemClassificationNode{}, nil),
		mock.EXPECT().GetClassificationNodes(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemClassificationNode{*iterationTestNode(42, "new", `\P\Iteration\A\new`)}, nil),
	)
	resp := iterationTestUpdate(t, r, stored, iterationTestUpdatePlan("new", "/A", stored))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state iterationModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "new", state.Name.ValueString())
	assert.Equal(t, "/A/new", state.FullPath.ValueString())
}

func TestIterationResource_Update_RenameThatNeverShowsIsAClearError(t *testing.T) {
	r, mock := iterationTestResource(t)
	stored := iterationTestStored("old", "/A", 42)
	stale := *iterationTestNode(42, "old", `\P\Iteration\A\old`)
	mock.EXPECT().UpdateClassificationNode(gomock.Any(), gomock.Any()).Return(&stale, nil)
	mock.EXPECT().GetClassificationNodes(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemClassificationNode{stale}, nil).Times(iterationPollAttempts)
	resp := iterationTestUpdate(t, r, stored, iterationTestUpdatePlan("new", "/A", stored))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not show the change")
}

func TestIterationResource_Create_StaleResponseIsPolled(t *testing.T) {
	r, mock := iterationTestResource(t)
	mock.EXPECT().CreateOrUpdateClassificationNode(gomock.Any(), gomock.Any()).Return(iterationTestNode(42, "child", `\P\Iteration\other\child`), nil)
	mock.EXPECT().GetClassificationNodes(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemClassificationNode{*iterationTestNode(42, "child", `\P\Iteration\parent\child`)}, nil)
	resp := iterationTestCreate(t, r, iterationTestCreatePlan("child", "/parent"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state iterationModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "/parent/child", state.FullPath.ValueString())
}

func TestIterationResource_Update_ContextCancelStopsThePoll(t *testing.T) {
	r, mock := iterationTestResource(t)
	stored := iterationTestStored("old", "/A", 42)
	mock.EXPECT().UpdateClassificationNode(gomock.Any(), gomock.Any()).Return(iterationTestNode(42, "old", `\P\Iteration\A\old`), nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s := iterationTestSchema(t)
	st := tfsdk.State{Schema: s, Raw: iterationTestRaw(t, stored)}
	resp := &resource.UpdateResponse{State: st}
	r.Update(ctx, resource.UpdateRequest{Plan: tfsdk.Plan{Schema: s, Raw: iterationTestRaw(t, iterationTestUpdatePlan("new", "/A", stored))}, State: st}, resp)
	require.True(t, resp.Diagnostics.HasError())
}
