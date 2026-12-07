//go:build all || tfvc

package tfvc

import (
	"context"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/tfvc"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const tfvcFileTestPath = "$/Contoso Web/docs/readme.txt"

func tfvcFileTestModel() tfvcFileModel {
	return tfvcFileModel{
		ID: types.StringUnknown(), ProjectID: types.StringValue(tfvcTestProject), Path: types.StringValue(tfvcFileTestPath),
		Content: types.StringValue("hello"), Comment: types.StringNull(), Encoding: types.Int64Value(tfvcFileDefaultEncoding),
		OverwriteOnCreate: types.BoolValue(false), ChangesetID: types.Int64Unknown(),
	}
}

func tfvcFileTestNotFound() error {
	status := http.StatusNotFound
	return azuredevops.WrappedError{StatusCode: &status}
}

func tfvcFileTestResource(t *testing.T, tfvcMock *azdosdkmocks.MockTfvcClient) (resource.Resource, tfsdk.State) {
	t.Helper()
	r := NewTfvcFileResource()
	var cfgResp resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(), resource.ConfigureRequest{
		ProviderData: &client.AggregatedClient{TfvcClient: tfvcMock, Ctx: context.Background()},
	}, &cfgResp)
	require.False(t, cfgResp.Diagnostics.HasError(), "%v", cfgResp.Diagnostics)
	return r, tfvcTestResourceSchema(t, r)
}

func tfvcFileTestPlan(t *testing.T, empty tfsdk.State, model tfvcFileModel) tfsdk.Plan {
	t.Helper()
	plan := tfsdk.Plan{Schema: empty.Schema, Raw: empty.Raw}
	require.False(t, plan.Set(context.Background(), &model).HasError())
	return plan
}

func tfvcFileTestState(t *testing.T, empty tfsdk.State, model tfvcFileModel) tfsdk.State {
	t.Helper()
	state := tfsdk.State{Schema: empty.Schema, Raw: empty.Raw}
	require.False(t, state.Set(context.Background(), &model).HasError())
	return state
}

func tfvcFileTestStored() tfvcFileModel {
	m := tfvcFileTestModel()
	m.ID = types.StringValue(tfvcFileID(tfvcTestProject, tfvcFileTestPath))
	m.ChangesetID = types.Int64Value(11)
	return m
}

func TestTfvcFileResource_createChecksAnAddInAndTrustsTheWriteNotARead(t *testing.T) {
	tfvcMock := tfvcTestMock(t)
	// The only read is the existence check before the write. A read after it would hit no expectation and fail the
	// test: the service can still return the file as it was (or not at all) for a while after a write.
	tfvcMock.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(nil, tfvcFileTestNotFound()).Times(1)
	var sent tfvc.CreateChangesetArgs
	tfvcMock.EXPECT().CreateChangeset(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ interface{}, args tfvc.CreateChangesetArgs) (*git.TfvcChangesetRef, error) {
			sent = args
			return &git.TfvcChangesetRef{ChangesetId: converter.Int(42)}, nil
		},
	)
	r, empty := tfvcFileTestResource(t, tfvcMock)
	resp := &resource.CreateResponse{State: empty}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfvcFileTestPlan(t, empty, tfvcFileTestModel())}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, tfvcTestProject, *sent.Project)
	assert.Equal(t, "Add "+tfvcFileTestPath, *sent.Changeset.Comment)
	changes := *sent.Changeset.Changes
	require.Len(t, changes, 1)
	assert.Equal(t, git.VersionControlChangeTypeValues.Add, *changes[0].ChangeType)
	assert.Equal(t, "hello", *changes[0].NewContent.Content)
	assert.Equal(t, git.ItemContentTypeValues.RawText, *changes[0].NewContent.ContentType)
	item := changes[0].Item.(map[string]interface{})
	assert.Equal(t, tfvcFileTestPath, item["path"])
	assert.Equal(t, int64(65001), item["contentMetadata"].(map[string]interface{})["encoding"])

	var got tfvcFileModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, tfvcTestProject+"/"+tfvcFileTestPath, got.ID.ValueString())
	assert.Equal(t, int64(42), got.ChangesetID.ValueInt64())
	assert.Equal(t, "hello", got.Content.ValueString())
}

func TestTfvcFileResource_createRefusesAnExistingFileUnlessToldTo(t *testing.T) {
	existing := &git.TfvcItem{Path: converter.String(tfvcFileTestPath)}
	tfvcMock := tfvcTestMock(t)
	tfvcMock.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(existing, nil)
	r, empty := tfvcFileTestResource(t, tfvcMock)
	resp := &resource.CreateResponse{State: empty}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfvcFileTestPlan(t, empty, tfvcFileTestModel())}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "overwrite_on_create")

	tfvcMock = tfvcTestMock(t)
	tfvcMock.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(existing, nil)
	tfvcMock.EXPECT().CreateChangeset(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ interface{}, args tfvc.CreateChangesetArgs) (*git.TfvcChangesetRef, error) {
			assert.Equal(t, git.VersionControlChangeTypeValues.Edit, *(*args.Changeset.Changes)[0].ChangeType)
			assert.Equal(t, "my comment", *args.Changeset.Comment)
			return &git.TfvcChangesetRef{ChangesetId: converter.Int(43)}, nil
		},
	)
	r, empty = tfvcFileTestResource(t, tfvcMock)
	model := tfvcFileTestModel()
	model.OverwriteOnCreate = types.BoolValue(true)
	model.Comment = types.StringValue("my comment")
	resp = &resource.CreateResponse{State: empty}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfvcFileTestPlan(t, empty, model)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestTfvcFileResource_aDeletedItemCountsAsAbsentOnCreate(t *testing.T) {
	tfvcMock := tfvcTestMock(t)
	tfvcMock.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(&git.TfvcItem{DeletionId: converter.Int(5)}, nil)
	tfvcMock.EXPECT().CreateChangeset(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ interface{}, args tfvc.CreateChangesetArgs) (*git.TfvcChangesetRef, error) {
			assert.Equal(t, git.VersionControlChangeTypeValues.Add, *(*args.Changeset.Changes)[0].ChangeType)
			return &git.TfvcChangesetRef{ChangesetId: converter.Int(44)}, nil
		},
	)
	r, empty := tfvcFileTestResource(t, tfvcMock)
	resp := &resource.CreateResponse{State: empty}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfvcFileTestPlan(t, empty, tfvcFileTestModel())}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestTfvcFileResource_createErrors(t *testing.T) {
	tfvcMock := tfvcTestMock(t)
	tfvcMock.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(nil, tfvcFileTestNotFound())
	tfvcMock.EXPECT().CreateChangeset(gomock.Any(), gomock.Any()).Return(nil, assert.AnError)
	r, empty := tfvcFileTestResource(t, tfvcMock)
	resp := &resource.CreateResponse{State: empty}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfvcFileTestPlan(t, empty, tfvcFileTestModel())}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), assert.AnError.Error())

	// Any error but a 404 from the existence check is not "the file is absent".
	tfvcMock = tfvcTestMock(t)
	tfvcMock.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(nil, assert.AnError)
	r, empty = tfvcFileTestResource(t, tfvcMock)
	resp = &resource.CreateResponse{State: empty}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfvcFileTestPlan(t, empty, tfvcFileTestModel())}, resp)
	require.True(t, resp.Diagnostics.HasError())

	// A changeset the service accepts without saying which one it is cannot be put in the state.
	tfvcMock = tfvcTestMock(t)
	tfvcMock.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(nil, tfvcFileTestNotFound())
	tfvcMock.EXPECT().CreateChangeset(gomock.Any(), gomock.Any()).Return(&git.TfvcChangesetRef{}, nil)
	r, empty = tfvcFileTestResource(t, tfvcMock)
	resp = &resource.CreateResponse{State: empty}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfvcFileTestPlan(t, empty, tfvcFileTestModel())}, resp)
	require.True(t, resp.Diagnostics.HasError())
}

func TestTfvcFileResource_readFillsTheStateFromTheItem(t *testing.T) {
	tfvcMock := tfvcTestMock(t)
	tfvcMock.EXPECT().GetItem(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ interface{}, args tfvc.GetItemArgs) (*git.TfvcItem, error) {
			assert.True(t, *args.IncludeContent)
			assert.Equal(t, tfvcFileTestPath, *args.Path)
			return &git.TfvcItem{Content: converter.String("changed outside"), Version: converter.Int(15), Encoding: converter.Int(1252)}, nil
		},
	)
	r, empty := tfvcFileTestResource(t, tfvcMock)
	resp := &resource.ReadResponse{State: tfvcFileTestState(t, empty, tfvcFileTestStored())}
	r.Read(context.Background(), resource.ReadRequest{State: tfvcFileTestState(t, empty, tfvcFileTestStored())}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got tfvcFileModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "changed outside", got.Content.ValueString())
	assert.Equal(t, int64(15), got.ChangesetID.ValueInt64())
	assert.Equal(t, int64(65001), got.Encoding.ValueInt64(), "an encoding in the state is the configured one")
}

func TestTfvcFileResource_readRemovesAFileThatIsGone(t *testing.T) {
	for name, item := range map[string]struct {
		item *git.TfvcItem
		err  error
	}{
		"404":     {err: tfvcFileTestNotFound()},
		"deleted": {item: &git.TfvcItem{DeletionId: converter.Int(7)}},
	} {
		t.Run(name, func(t *testing.T) {
			tfvcMock := tfvcTestMock(t)
			tfvcMock.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(item.item, item.err)
			r, empty := tfvcFileTestResource(t, tfvcMock)
			resp := &resource.ReadResponse{State: tfvcFileTestState(t, empty, tfvcFileTestStored())}
			r.Read(context.Background(), resource.ReadRequest{State: tfvcFileTestState(t, empty, tfvcFileTestStored())}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.True(t, resp.State.Raw.IsNull(), "the resource is removed from the state")
		})
	}
}

func TestTfvcFileResource_readReturnsOtherErrorsAndRefusesAFolder(t *testing.T) {
	tfvcMock := tfvcTestMock(t)
	tfvcMock.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(nil, assert.AnError)
	r, empty := tfvcFileTestResource(t, tfvcMock)
	resp := &resource.ReadResponse{State: tfvcFileTestState(t, empty, tfvcFileTestStored())}
	r.Read(context.Background(), resource.ReadRequest{State: tfvcFileTestState(t, empty, tfvcFileTestStored())}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "an error is not a deletion")

	tfvcMock = tfvcTestMock(t)
	tfvcMock.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(&git.TfvcItem{IsFolder: converter.Bool(true)}, nil)
	r, empty = tfvcFileTestResource(t, tfvcMock)
	resp = &resource.ReadResponse{State: tfvcFileTestState(t, empty, tfvcFileTestStored())}
	r.Read(context.Background(), resource.ReadRequest{State: tfvcFileTestState(t, empty, tfvcFileTestStored())}, resp)
	require.True(t, resp.Diagnostics.HasError())
}

func TestTfvcFileResource_updateChecksAnEditInAndTrustsTheWrite(t *testing.T) {
	tfvcMock := tfvcTestMock(t)
	// No read expectation at all: a stale read after the write must not decide the state.
	var sent tfvc.CreateChangesetArgs
	tfvcMock.EXPECT().CreateChangeset(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ interface{}, args tfvc.CreateChangesetArgs) (*git.TfvcChangesetRef, error) {
			sent = args
			return &git.TfvcChangesetRef{ChangesetId: converter.Int(50)}, nil
		},
	)
	r, empty := tfvcFileTestResource(t, tfvcMock)
	plan := tfvcFileTestStored()
	plan.Content = types.StringValue("second")
	plan.ID = types.StringUnknown()
	plan.ChangesetID = types.Int64Unknown()
	resp := &resource.UpdateResponse{State: tfvcFileTestState(t, empty, tfvcFileTestStored())}
	r.Update(context.Background(), resource.UpdateRequest{Plan: tfvcFileTestPlan(t, empty, plan), State: tfvcFileTestState(t, empty, tfvcFileTestStored())}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	change := (*sent.Changeset.Changes)[0]
	assert.Equal(t, git.VersionControlChangeTypeValues.Edit, *change.ChangeType)
	assert.Equal(t, "second", *change.NewContent.Content)
	assert.Equal(t, "Update "+tfvcFileTestPath, *sent.Changeset.Comment)
	var got tfvcFileModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(50), got.ChangesetID.ValueInt64())
	assert.Equal(t, "second", got.Content.ValueString())
	assert.Equal(t, tfvcTestProject+"/"+tfvcFileTestPath, got.ID.ValueString())
}

func TestTfvcFileResource_aNewCommentAloneChecksNothingIn(t *testing.T) {
	tfvcMock := tfvcTestMock(t) // no expectation: any call fails the test
	r, empty := tfvcFileTestResource(t, tfvcMock)
	plan := tfvcFileTestStored()
	plan.Comment = types.StringValue("a better comment")
	plan.ChangesetID = types.Int64Unknown()
	resp := &resource.UpdateResponse{State: tfvcFileTestState(t, empty, tfvcFileTestStored())}
	r.Update(context.Background(), resource.UpdateRequest{Plan: tfvcFileTestPlan(t, empty, plan), State: tfvcFileTestState(t, empty, tfvcFileTestStored())}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got tfvcFileModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(11), got.ChangesetID.ValueInt64())
	assert.Equal(t, "a better comment", got.Comment.ValueString())
}

func TestTfvcFileResource_updateReturnsTheServiceError(t *testing.T) {
	tfvcMock := tfvcTestMock(t)
	tfvcMock.EXPECT().CreateChangeset(gomock.Any(), gomock.Any()).Return(nil, assert.AnError)
	r, empty := tfvcFileTestResource(t, tfvcMock)
	plan := tfvcFileTestStored()
	plan.Content = types.StringValue("second")
	resp := &resource.UpdateResponse{State: tfvcFileTestState(t, empty, tfvcFileTestStored())}
	r.Update(context.Background(), resource.UpdateRequest{Plan: tfvcFileTestPlan(t, empty, plan), State: tfvcFileTestState(t, empty, tfvcFileTestStored())}, resp)
	require.True(t, resp.Diagnostics.HasError())
}

func TestTfvcFileResource_deleteChecksADeleteIn(t *testing.T) {
	tfvcMock := tfvcTestMock(t)
	var sent tfvc.CreateChangesetArgs
	tfvcMock.EXPECT().CreateChangeset(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ interface{}, args tfvc.CreateChangesetArgs) (*git.TfvcChangesetRef, error) {
			sent = args
			return &git.TfvcChangesetRef{ChangesetId: converter.Int(60)}, nil
		},
	)
	r, empty := tfvcFileTestResource(t, tfvcMock)
	resp := &resource.DeleteResponse{State: tfvcFileTestState(t, empty, tfvcFileTestStored())}
	r.Delete(context.Background(), resource.DeleteRequest{State: tfvcFileTestState(t, empty, tfvcFileTestStored())}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	change := (*sent.Changeset.Changes)[0]
	assert.Equal(t, git.VersionControlChangeTypeValues.Delete, *change.ChangeType)
	assert.Nil(t, change.NewContent)
	assert.Equal(t, tfvcFileTestPath, change.Item.(map[string]interface{})["path"])
	assert.Equal(t, "Delete "+tfvcFileTestPath, *sent.Changeset.Comment)
}

func TestTfvcFileResource_deleteOfAFileAlreadyGoneSucceedsAndOtherErrorsDoNot(t *testing.T) {
	tfvcMock := tfvcTestMock(t)
	tfvcMock.EXPECT().CreateChangeset(gomock.Any(), gomock.Any()).Return(nil, tfvcFileTestNotFound())
	r, empty := tfvcFileTestResource(t, tfvcMock)
	resp := &resource.DeleteResponse{State: tfvcFileTestState(t, empty, tfvcFileTestStored())}
	r.Delete(context.Background(), resource.DeleteRequest{State: tfvcFileTestState(t, empty, tfvcFileTestStored())}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	tfvcMock = tfvcTestMock(t)
	tfvcMock.EXPECT().CreateChangeset(gomock.Any(), gomock.Any()).Return(nil, assert.AnError)
	r, empty = tfvcFileTestResource(t, tfvcMock)
	resp = &resource.DeleteResponse{State: tfvcFileTestState(t, empty, tfvcFileTestStored())}
	r.Delete(context.Background(), resource.DeleteRequest{State: tfvcFileTestState(t, empty, tfvcFileTestStored())}, resp)
	require.True(t, resp.Diagnostics.HasError())
}

func TestTfvcFileResource_importStateSplitsTheProjectFromThePath(t *testing.T) {
	r, empty := tfvcFileTestResource(t, tfvcTestMock(t))
	importer := r.(resource.ResourceWithImportState)
	resp := &resource.ImportStateResponse{State: empty}
	importer.ImportState(context.Background(), resource.ImportStateRequest{ID: tfvcTestProject + "/" + tfvcFileTestPath}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got tfvcFileModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, tfvcTestProject, got.ProjectID.ValueString())
	assert.Equal(t, tfvcFileTestPath, got.Path.ValueString())

	for _, bad := range []string{"", "nopath", tfvcTestProject + "/not-a-server-path", "/" + tfvcFileTestPath, tfvcTestProject + "/$/folder/"} {
		resp = &resource.ImportStateResponse{State: empty}
		importer.ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, resp)
		assert.True(t, resp.Diagnostics.HasError(), "%q must be refused", bad)
	}
}

func TestTfvcFilePathPattern(t *testing.T) {
	for p, want := range map[string]bool{
		"$/Contoso Web/readme.txt": true, "$/a": true, "$/a/b/c.txt": true,
		"$/": false, "$/folder/": false, "/a/b": false, "a/b": false, "": false, "$//x": false,
	} {
		assert.Equal(t, want, tfvcFilePathRE.MatchString(p), "path %q", p)
	}
}
