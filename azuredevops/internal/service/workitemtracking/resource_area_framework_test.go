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
	areaTestProjectID = "22222222-2222-2222-2222-222222222222"
	areaTestNodeUUID  = "11111111-1111-1111-1111-111111111111"
)

func areaTestSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewAreaResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "Schema() diagnostics: %v", resp.Diagnostics)
	return resp.Schema
}

func areaTestNullModel() areaModel {
	return areaModel{
		ID: types.StringNull(), ProjectID: types.StringNull(), Name: types.StringNull(),
		Path: types.StringNull(), FullPath: types.StringNull(), NodeID: types.Int64Null(),
	}
}

func areaTestRaw(t *testing.T, m areaModel) tftypes.Value {
	t.Helper()
	s := areaTestSchema(t)
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan.Raw
}

func areaTestNullRaw(t *testing.T) tftypes.Value {
	s := areaTestSchema(t)
	return tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)
}

func areaTestResource(t *testing.T) (*AreaResource, *azdosdkmocks.MockWorkitemtrackingClient) {
	t.Helper()
	fastInterval := areaPollInterval
	areaPollInterval = time.Millisecond
	t.Cleanup(func() { areaPollInterval = fastInterval })
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
	return &AreaResource{client: &client.AggregatedClient{WorkItemTrackingClient: mock, Ctx: context.Background()}}, mock
}

// areaTestNode builds the node the API answers with. apiPath is "\Project\Area\A\B".
func areaTestNode(id int, name, apiPath string) *workitemtracking.WorkItemClassificationNode {
	ident := uuid.MustParse(areaTestNodeUUID)
	structure := workitemtracking.TreeNodeStructureTypeValues.Area
	return &workitemtracking.WorkItemClassificationNode{
		Id: converter.Int(id), Identifier: &ident, Name: converter.String(name),
		Path: converter.String(apiPath), StructureType: &structure,
	}
}

func areaTestStored(name, parent string, nodeID int64) areaModel {
	return areaModel{
		ID: types.StringValue(areaTestNodeUUID), ProjectID: types.StringValue(areaTestProjectID),
		Name: types.StringValue(name), Path: types.StringValue(parent),
		FullPath: types.StringValue(areaJoinPath(parent, name)), NodeID: types.Int64Value(nodeID),
	}
}

func areaTestHTTPError(code int) error {
	return azuredevops.WrappedError{StatusCode: converter.Int(code), Message: converter.String("status")}
}

func TestAreaResource_Schema(t *testing.T) {
	s := areaTestSchema(t)
	require.False(t, s.ValidateImplementation(context.Background()).HasError())
	for _, name := range []string{"id", "project_id", "name", "path", "full_path", "node_id"} {
		assert.Contains(t, s.Attributes, name)
	}
	assert.True(t, s.Attributes["project_id"].IsRequired())
	assert.True(t, s.Attributes["name"].IsRequired())
	assert.True(t, s.Attributes["path"].IsOptional() && s.Attributes["path"].IsComputed(), "path is optional with a default")
	assert.True(t, s.Attributes["full_path"].IsComputed())
	assert.True(t, s.Attributes["node_id"].IsComputed())
}

func TestAreaValidateName(t *testing.T) {
	for _, ok := range []string{"Team", "Team A", "a.b", "Ünï", "x-1_2"} {
		assert.Empty(t, areaValidateName(ok), "accepts %q", ok)
	}
	long := make([]byte, areaNameMaxLength+1)
	for i := range long {
		long[i] = 'a'
	}
	for _, bad := range []string{"", "   ", ".", "..", "a/b", `a\b`, "a$", "a?", "a*", "a:b", `a"b`, "a&b", "a>b", "a<b", "a#b", "a%b", "a|b", "a+b", "a\tb", string(long)} {
		assert.NotEmpty(t, areaValidateName(bad), "rejects %q", bad)
	}
}

func TestAreaValidateParentPath(t *testing.T) {
	for _, ok := range []string{"/", "/A", "/A/B", "/Team A/Sub"} {
		assert.Empty(t, areaValidateParentPath(ok), "accepts %q", ok)
	}
	for _, bad := range []string{"", "A", "A/B", "/A/", "//A", "/A//B", "/A/a$b", `\A`, "/../A"} {
		assert.NotEmpty(t, areaValidateParentPath(bad), "rejects %q", bad)
	}
}

func TestAreaPathHelpers(t *testing.T) {
	assert.Equal(t, "", areaAPIPath("/"))
	assert.Equal(t, "A/B", areaAPIPath("/A/B"))
	assert.Equal(t, "/x", areaJoinPath("/", "x"))
	assert.Equal(t, "/A/x", areaJoinPath("/A", "x"))
	assert.Equal(t, "/", areaParentOf("/x"))
	assert.Equal(t, "/A", areaParentOf("/A/x"))
	assert.Equal(t, "/", areaParentOf("/"))
}

func TestAreaIdentityOf_RejectsIncompleteNodes(t *testing.T) {
	_, err := areaIdentityOf(nil)
	assert.Error(t, err)
	n := areaTestNode(5, "x", `\P\Area\x`)
	n.Id = nil
	_, err = areaIdentityOf(n)
	assert.Error(t, err)
	n = areaTestNode(5, "x", `\P\Area\x`)
	n.Identifier = nil
	_, err = areaIdentityOf(n)
	assert.Error(t, err)
	n = areaTestNode(5, "x", `\P\Area\x`)
	n.Path = nil
	_, err = areaIdentityOf(n)
	assert.Error(t, err)

	id, err := areaIdentityOf(areaTestNode(5, "x", `\P\Area\A\x`))
	require.NoError(t, err)
	assert.Equal(t, areaNodeIdentity{Identifier: areaTestNodeUUID, NodeID: 5, Name: "x", FullPath: "/A/x"}, id)
}

func areaTestCreate(t *testing.T, r *AreaResource, plan areaModel) *resource.CreateResponse {
	s := areaTestSchema(t)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: areaTestNullRaw(t)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: areaTestRaw(t, plan)}}, resp)
	return resp
}

func areaTestCreatePlan(name, parent string) areaModel {
	m := areaTestNullModel()
	m.ProjectID = types.StringValue(areaTestProjectID)
	m.Name = types.StringValue(name)
	m.Path = types.StringValue(parent)
	m.ID = types.StringUnknown()
	m.NodeID = types.Int64Unknown()
	m.FullPath = types.StringUnknown()
	return m
}

// The state of a created area comes from the create response. The mock has no
// expectation for any read, so a read after the write (which can still serve the
// tree as it was) would fail the test.
func TestAreaResource_Create_StateComesFromTheWriteResponse(t *testing.T) {
	r, mock := areaTestResource(t)
	var got workitemtracking.CreateOrUpdateClassificationNodeArgs
	mock.EXPECT().CreateOrUpdateClassificationNode(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a workitemtracking.CreateOrUpdateClassificationNodeArgs) (*workitemtracking.WorkItemClassificationNode, error) {
			got = a
			return areaTestNode(42, "child", `\P\Area\parent\child`), nil
		},
	).Times(1)

	resp := areaTestCreate(t, r, areaTestCreatePlan("child", "/parent"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, areaTestProjectID, *got.Project)
	assert.Equal(t, workitemtracking.TreeStructureGroupValues.Areas, *got.StructureGroup)
	assert.Equal(t, "parent", *got.Path)
	assert.Equal(t, "child", *got.PostedNode.Name)
	assert.Nil(t, got.PostedNode.Id)

	var state areaModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, areaTestNodeUUID, state.ID.ValueString())
	assert.Equal(t, int64(42), state.NodeID.ValueInt64())
	assert.Equal(t, "child", state.Name.ValueString())
	assert.Equal(t, "/parent", state.Path.ValueString())
	assert.Equal(t, "/parent/child", state.FullPath.ValueString())
	assert.Equal(t, areaTestProjectID, state.ProjectID.ValueString())
}

func TestAreaResource_Create_UnderTheRootSendsNoPath(t *testing.T) {
	r, mock := areaTestResource(t)
	mock.EXPECT().CreateOrUpdateClassificationNode(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a workitemtracking.CreateOrUpdateClassificationNodeArgs) (*workitemtracking.WorkItemClassificationNode, error) {
			assert.Nil(t, a.Path)
			return areaTestNode(7, "top", `\P\Area\top`), nil
		},
	)
	resp := areaTestCreate(t, r, areaTestCreatePlan("top", "/"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state areaModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "/", state.Path.ValueString())
	assert.Equal(t, "/top", state.FullPath.ValueString())
}

func TestAreaResource_Create_Errors(t *testing.T) {
	t.Run("API error leaves state empty", func(t *testing.T) {
		r, mock := areaTestResource(t)
		mock.EXPECT().CreateOrUpdateClassificationNode(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		resp := areaTestCreate(t, r, areaTestCreatePlan("x", "/"))
		require.True(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("response without an identifier is an error", func(t *testing.T) {
		r, mock := areaTestResource(t)
		n := areaTestNode(1, "x", `\P\Area\x`)
		n.Identifier = nil
		mock.EXPECT().CreateOrUpdateClassificationNode(gomock.Any(), gomock.Any()).Return(n, nil)
		resp := areaTestCreate(t, r, areaTestCreatePlan("x", "/"))
		require.True(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})
}

func areaTestRead(t *testing.T, r *AreaResource, stored areaModel) *resource.ReadResponse {
	s := areaTestSchema(t)
	state := tfsdk.State{Schema: s, Raw: areaTestRaw(t, stored)}
	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	return resp
}

func TestAreaResource_Read(t *testing.T) {
	stored := areaTestStored("old", "/", 42)

	t.Run("detects a rename and a move made outside Terraform", func(t *testing.T) {
		r, mock := areaTestResource(t)
		mock.EXPECT().GetClassificationNodes(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, a workitemtracking.GetClassificationNodesArgs) (*[]workitemtracking.WorkItemClassificationNode, error) {
				assert.Equal(t, []int{42}, *a.Ids)
				assert.Equal(t, areaTestProjectID, *a.Project)
				assert.Equal(t, workitemtracking.ClassificationNodesErrorPolicyValues.Omit, *a.ErrorPolicy)
				return &[]workitemtracking.WorkItemClassificationNode{*areaTestNode(42, "new", `\P\Area\A\new`)}, nil
			},
		)
		resp := areaTestRead(t, r, stored)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var state areaModel
		require.False(t, resp.State.Get(context.Background(), &state).HasError())
		assert.Equal(t, "new", state.Name.ValueString())
		assert.Equal(t, "/A", state.Path.ValueString())
		assert.Equal(t, "/A/new", state.FullPath.ValueString())
	})

	t.Run("an omitted node is removed from state", func(t *testing.T) {
		r, mock := areaTestResource(t)
		mock.EXPECT().GetClassificationNodes(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemClassificationNode{}, nil)
		resp := areaTestRead(t, r, stored)
		require.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})

	t.Run("404 removes from state", func(t *testing.T) {
		r, mock := areaTestResource(t)
		mock.EXPECT().GetClassificationNodes(gomock.Any(), gomock.Any()).Return(nil, areaTestHTTPError(404))
		resp := areaTestRead(t, r, stored)
		require.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})

	t.Run("any other error is returned, never treated as gone", func(t *testing.T) {
		for _, err := range []error{errors.New("boom"), areaTestHTTPError(500), areaTestHTTPError(403)} {
			r, mock := areaTestResource(t)
			mock.EXPECT().GetClassificationNodes(gomock.Any(), gomock.Any()).Return(nil, err)
			resp := areaTestRead(t, r, stored)
			require.True(t, resp.Diagnostics.HasError())
			assert.False(t, resp.State.Raw.IsNull(), "state must be kept")
		}
	})

	t.Run("an iteration node with that id is an error", func(t *testing.T) {
		r, mock := areaTestResource(t)
		n := areaTestNode(42, "x", `\P\Iteration\x`)
		it := workitemtracking.TreeNodeStructureTypeValues.Iteration
		n.StructureType = &it
		mock.EXPECT().GetClassificationNodes(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemClassificationNode{*n}, nil)
		resp := areaTestRead(t, r, stored)
		require.True(t, resp.Diagnostics.HasError())
	})
}

func areaTestUpdate(t *testing.T, r *AreaResource, state, plan areaModel) *resource.UpdateResponse {
	s := areaTestSchema(t)
	st := tfsdk.State{Schema: s, Raw: areaTestRaw(t, state)}
	resp := &resource.UpdateResponse{State: st}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: s, Raw: areaTestRaw(t, plan)},
		State: st,
	}, resp)
	return resp
}

func areaTestUpdatePlan(name, parent string, stored areaModel) areaModel {
	m := stored
	m.Name = types.StringValue(name)
	m.Path = types.StringValue(parent)
	m.FullPath = types.StringUnknown()
	return m
}

// A rename is a PATCH at the node's current path and its state is the PATCH
// response: no read follows the write.
func TestAreaResource_Update_RenameIsInPlace(t *testing.T) {
	r, mock := areaTestResource(t)
	stored := areaTestStored("old", "/A", 42)
	mock.EXPECT().UpdateClassificationNode(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a workitemtracking.UpdateClassificationNodeArgs) (*workitemtracking.WorkItemClassificationNode, error) {
			assert.Equal(t, "A/old", *a.Path)
			assert.Equal(t, "new", *a.PostedNode.Name)
			return areaTestNode(42, "new", `\P\Area\A\new`), nil
		},
	).Times(1)

	resp := areaTestUpdate(t, r, stored, areaTestUpdatePlan("new", "/A", stored))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state areaModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "new", state.Name.ValueString())
	assert.Equal(t, "/A/new", state.FullPath.ValueString())
	assert.Equal(t, int64(42), state.NodeID.ValueInt64())
}

func TestAreaResource_Update_MoveSendsTheNodeIDToTheNewParent(t *testing.T) {
	r, mock := areaTestResource(t)
	stored := areaTestStored("x", "/A", 42)
	mock.EXPECT().CreateOrUpdateClassificationNode(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a workitemtracking.CreateOrUpdateClassificationNodeArgs) (*workitemtracking.WorkItemClassificationNode, error) {
			assert.Equal(t, "B/C", *a.Path)
			assert.Equal(t, 42, *a.PostedNode.Id)
			return areaTestNode(42, "x", `\P\Area\B\C\x`), nil
		},
	).Times(1)

	resp := areaTestUpdate(t, r, stored, areaTestUpdatePlan("x", "/B/C", stored))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state areaModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "/B/C", state.Path.ValueString())
	assert.Equal(t, "/B/C/x", state.FullPath.ValueString())
}

func TestAreaResource_Update_MoveToTheRootSendsNoPath(t *testing.T) {
	r, mock := areaTestResource(t)
	stored := areaTestStored("x", "/A", 42)
	mock.EXPECT().CreateOrUpdateClassificationNode(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a workitemtracking.CreateOrUpdateClassificationNodeArgs) (*workitemtracking.WorkItemClassificationNode, error) {
			assert.Nil(t, a.Path)
			return areaTestNode(42, "x", `\P\Area\x`), nil
		},
	)
	resp := areaTestUpdate(t, r, stored, areaTestUpdatePlan("x", "/", stored))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestAreaResource_Update_RenameAndMoveInOneApply(t *testing.T) {
	r, mock := areaTestResource(t)
	stored := areaTestStored("old", "/A", 42)
	gomock.InOrder(
		mock.EXPECT().UpdateClassificationNode(gomock.Any(), gomock.Any()).Return(areaTestNode(42, "new", `\P\Area\A\new`), nil),
		mock.EXPECT().CreateOrUpdateClassificationNode(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, a workitemtracking.CreateOrUpdateClassificationNodeArgs) (*workitemtracking.WorkItemClassificationNode, error) {
				assert.Equal(t, "B", *a.Path)
				return areaTestNode(42, "new", `\P\Area\B\new`), nil
			},
		),
	)
	resp := areaTestUpdate(t, r, stored, areaTestUpdatePlan("new", "/B", stored))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state areaModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "/B/new", state.FullPath.ValueString())
}

// When the move fails after the rename succeeded, state keeps the rename.
func TestAreaResource_Update_FailedMoveKeepsTheRename(t *testing.T) {
	r, mock := areaTestResource(t)
	stored := areaTestStored("old", "/A", 42)
	gomock.InOrder(
		mock.EXPECT().UpdateClassificationNode(gomock.Any(), gomock.Any()).Return(areaTestNode(42, "new", `\P\Area\A\new`), nil),
		mock.EXPECT().CreateOrUpdateClassificationNode(gomock.Any(), gomock.Any()).Return(nil, errors.New("no such parent")),
	)
	resp := areaTestUpdate(t, r, stored, areaTestUpdatePlan("new", "/B", stored))
	require.True(t, resp.Diagnostics.HasError())
	var state areaModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "new", state.Name.ValueString())
	assert.Equal(t, "/A", state.Path.ValueString())
}

func TestAreaResource_Update_FailedRenameKeepsState(t *testing.T) {
	r, mock := areaTestResource(t)
	stored := areaTestStored("old", "/A", 42)
	mock.EXPECT().UpdateClassificationNode(gomock.Any(), gomock.Any()).Return(nil, errors.New("conflict"))
	resp := areaTestUpdate(t, r, stored, areaTestUpdatePlan("new", "/A", stored))
	require.True(t, resp.Diagnostics.HasError())
	var state areaModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "old", state.Name.ValueString())
}

func areaTestDelete(t *testing.T, r *AreaResource, stored areaModel) *resource.DeleteResponse {
	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: tfsdk.State{Schema: areaTestSchema(t), Raw: areaTestRaw(t, stored)}}, resp)
	return resp
}

func TestAreaResource_Delete_ReclassifiesToTheRootArea(t *testing.T) {
	r, mock := areaTestResource(t)
	stored := areaTestStored("x", "/A", 42)
	mock.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).Return(areaTestNode(1, "P", `\P\Area`), nil)
	mock.EXPECT().DeleteClassificationNode(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a workitemtracking.DeleteClassificationNodeArgs) error {
			assert.Equal(t, "A/x", *a.Path)
			assert.Equal(t, 1, *a.ReclassifyId)
			assert.Equal(t, areaTestProjectID, *a.Project)
			return nil
		},
	)
	resp := areaTestDelete(t, r, stored)
	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestAreaResource_Delete_Errors(t *testing.T) {
	stored := areaTestStored("x", "/", 42)

	t.Run("already gone is fine", func(t *testing.T) {
		r, mock := areaTestResource(t)
		mock.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).Return(areaTestNode(1, "P", `\P\Area`), nil)
		mock.EXPECT().DeleteClassificationNode(gomock.Any(), gomock.Any()).Return(areaTestHTTPError(404))
		assert.False(t, areaTestDelete(t, r, stored).Diagnostics.HasError())
	})
	t.Run("a vanished project is fine", func(t *testing.T) {
		r, mock := areaTestResource(t)
		mock.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).Return(nil, areaTestHTTPError(404))
		assert.False(t, areaTestDelete(t, r, stored).Diagnostics.HasError())
	})
	t.Run("other delete errors are returned", func(t *testing.T) {
		r, mock := areaTestResource(t)
		mock.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).Return(areaTestNode(1, "P", `\P\Area`), nil)
		mock.EXPECT().DeleteClassificationNode(gomock.Any(), gomock.Any()).Return(errors.New("403"))
		assert.True(t, areaTestDelete(t, r, stored).Diagnostics.HasError())
	})
	t.Run("a root read failure is returned", func(t *testing.T) {
		r, mock := areaTestResource(t)
		mock.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).Return(nil, errors.New("500"))
		assert.True(t, areaTestDelete(t, r, stored).Diagnostics.HasError())
	})
}

func areaTestImport(t *testing.T, r *AreaResource, id string) *resource.ImportStateResponse {
	s := areaTestSchema(t)
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: areaTestNullRaw(t)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
	return resp
}

func TestAreaResource_ImportState(t *testing.T) {
	t.Run("project id and area path", func(t *testing.T) {
		r, mock := areaTestResource(t)
		mock.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, a workitemtracking.GetClassificationNodeArgs) (*workitemtracking.WorkItemClassificationNode, error) {
				assert.Equal(t, "Team/Sub", *a.Path)
				assert.Equal(t, areaTestProjectID, *a.Project)
				return areaTestNode(9, "Sub", `\P\Area\Team\Sub`), nil
			},
		)
		resp := areaTestImport(t, r, areaTestProjectID+"/Team/Sub")
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var state areaModel
		require.False(t, resp.State.Get(context.Background(), &state).HasError())
		assert.Equal(t, areaTestProjectID, state.ProjectID.ValueString())
		assert.Equal(t, int64(9), state.NodeID.ValueInt64())
		assert.Equal(t, "/Team", state.Path.ValueString())
		assert.Equal(t, "/Team/Sub", state.FullPath.ValueString())
	})

	t.Run("rejects malformed ids without calling the API", func(t *testing.T) {
		for _, bad := range []string{"", "Team", areaTestProjectID, areaTestProjectID + "/", "not-a-uuid/Team", "Project/Team"} {
			r, _ := areaTestResource(t)
			resp := areaTestImport(t, r, bad)
			require.True(t, resp.Diagnostics.HasError(), "id %q", bad)
			assert.Equal(t, "Invalid import ID", resp.Diagnostics.Errors()[0].Summary())
		}
	})

	t.Run("a missing area is a clear error", func(t *testing.T) {
		r, mock := areaTestResource(t)
		mock.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).Return(nil, areaTestHTTPError(404))
		resp := areaTestImport(t, r, areaTestProjectID+"/Nope")
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Area not found", resp.Diagnostics.Errors()[0].Summary())
	})
}

// A write whose response still shows the old name must not become state:
// Terraform would reject the result as inconsistent. The read is polled until it
// reflects the rename.
func TestAreaResource_Update_StaleRenameResponseIsPolledUntilItShowsTheName(t *testing.T) {
	r, mock := areaTestResource(t)
	stored := areaTestStored("old", "/A", 42)
	mock.EXPECT().UpdateClassificationNode(gomock.Any(), gomock.Any()).Return(areaTestNode(42, "old", `\P\Area\A\old`), nil)
	gomock.InOrder(
		mock.EXPECT().GetClassificationNodes(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemClassificationNode{*areaTestNode(42, "old", `\P\Area\A\old`)}, nil),
		mock.EXPECT().GetClassificationNodes(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemClassificationNode{}, nil),
		mock.EXPECT().GetClassificationNodes(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemClassificationNode{*areaTestNode(42, "new", `\P\Area\A\new`)}, nil),
	)
	resp := areaTestUpdate(t, r, stored, areaTestUpdatePlan("new", "/A", stored))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state areaModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "new", state.Name.ValueString())
	assert.Equal(t, "/A/new", state.FullPath.ValueString())
}

func TestAreaResource_Update_RenameThatNeverShowsIsAClearError(t *testing.T) {
	r, mock := areaTestResource(t)
	stored := areaTestStored("old", "/A", 42)
	stale := *areaTestNode(42, "old", `\P\Area\A\old`)
	mock.EXPECT().UpdateClassificationNode(gomock.Any(), gomock.Any()).Return(&stale, nil)
	mock.EXPECT().GetClassificationNodes(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemClassificationNode{stale}, nil).Times(areaPollAttempts)
	resp := areaTestUpdate(t, r, stored, areaTestUpdatePlan("new", "/A", stored))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not show the change")
}

func TestAreaResource_Create_StaleResponseIsPolled(t *testing.T) {
	r, mock := areaTestResource(t)
	mock.EXPECT().CreateOrUpdateClassificationNode(gomock.Any(), gomock.Any()).Return(areaTestNode(42, "child", `\P\Area\other\child`), nil)
	mock.EXPECT().GetClassificationNodes(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemClassificationNode{*areaTestNode(42, "child", `\P\Area\parent\child`)}, nil)
	resp := areaTestCreate(t, r, areaTestCreatePlan("child", "/parent"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state areaModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "/parent/child", state.FullPath.ValueString())
}

func TestAreaResource_Update_ContextCancelStopsThePoll(t *testing.T) {
	r, mock := areaTestResource(t)
	stored := areaTestStored("old", "/A", 42)
	mock.EXPECT().UpdateClassificationNode(gomock.Any(), gomock.Any()).Return(areaTestNode(42, "old", `\P\Area\A\old`), nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s := areaTestSchema(t)
	st := tfsdk.State{Schema: s, Raw: areaTestRaw(t, stored)}
	resp := &resource.UpdateResponse{State: st}
	r.Update(ctx, resource.UpdateRequest{Plan: tfsdk.Plan{Schema: s, Raw: areaTestRaw(t, areaTestUpdatePlan("new", "/A", stored))}, State: st}, resp)
	require.True(t, resp.Diagnostics.HasError())
}
