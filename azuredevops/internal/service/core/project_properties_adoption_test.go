//go:build all || core

package core

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
)

func projectPropertiesAdoptionFast(t *testing.T, stable int) {
	t.Helper()
	previous := defaultProjectPropertiesConverge
	defaultProjectPropertiesConverge = teamConvergeConfig{timeout: 50 * time.Millisecond, interval: time.Millisecond, stableReads: stable}
	t.Cleanup(func() { defaultProjectPropertiesConverge = previous })
}

func projectPropertiesAdoptionCreate(t *testing.T, r *ProjectPropertiesResource, props map[string]string) *resource.CreateResponse {
	t.Helper()
	plan := projectPropertiesTestRaw(t, projectPropertiesTestModel(props))
	resp := &resource.CreateResponse{State: projectPropertiesTestSchema(t)}
	projectFeaturesInitPrivate(resp)
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: plan.Schema, Raw: plan.Raw}}, resp)
	return resp
}

func projectPropertiesAdoptionRecorded(t *testing.T, store adoption.Store) (adoption.Bag, bool) {
	t.Helper()
	got, found, diags := adoption.Recorded[adoption.Bag](context.Background(), store, projectPropertiesPriorKey)
	require.False(t, diags.HasError(), "%v", diags)
	return got, found
}

// projectPropertiesAdoptionDelete runs Delete; a non-nil record is the bag
// recorded at adoption, nil is an imported resource.
func projectPropertiesAdoptionDelete(t *testing.T, r *ProjectPropertiesResource, props map[string]string, record adoption.Bag) *resource.DeleteResponse {
	t.Helper()
	state := projectPropertiesTestRaw(t, projectPropertiesTestModel(props))
	req := resource.DeleteRequest{State: state}
	projectFeaturesInitPrivate(&req)
	if record != nil {
		raw, err := json.Marshal(record)
		require.NoError(t, err)
		require.False(t, req.Private.SetKey(context.Background(), projectPropertiesPriorKey, raw).HasError())
	}
	resp := &resource.DeleteResponse{State: state}
	r.Delete(context.Background(), req, resp)
	return resp
}

func projectPropertiesAdoptionStr(v string) *string { return &v }

func TestProjectPropertiesResource_Create_RecordsWhatTheProjectHeldForTheManagedNames(t *testing.T) {
	projectPropertiesAdoptionFast(t, 1)
	r, mock := projectPropertiesTestResource(t)
	// "a" exists with the very value the configuration sets; "b" does not exist.
	held := projectPropertiesTestList(map[string]interface{}{"a": "1", "unmanaged": "x"})
	mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).Return(held, nil).Times(1)
	mock.EXPECT().SetProjectProperties(gomock.Any(), gomock.Any()).Return(nil)
	mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).Return(projectPropertiesTestList(map[string]interface{}{"a": "1", "b": "2"}), nil).AnyTimes()

	resp := projectPropertiesAdoptionCreate(t, r, map[string]string{"a": "1", "b": "2"})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	bag, found := projectPropertiesAdoptionRecorded(t, resp.Private)
	require.True(t, found)
	require.NotNil(t, bag["a"], "a name present with the planned value is still recorded as existing")
	assert.Equal(t, "1", *bag["a"])
	assert.Contains(t, bag, "b")
	assert.Nil(t, bag["b"])
	assert.NotContains(t, bag, "unmanaged")
}

func TestProjectPropertiesResource_Create_KeepsStateAndRecordWhenTheSettleFails(t *testing.T) {
	projectPropertiesAdoptionFast(t, 2)
	r, mock := projectPropertiesTestResource(t)
	mock.EXPECT().SetProjectProperties(gomock.Any(), gomock.Any()).Return(nil)
	// The service never shows the write.
	mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).Return(projectPropertiesTestList(map[string]interface{}{}), nil).AnyTimes()

	resp := projectPropertiesAdoptionCreate(t, r, map[string]string{"a": "1"})

	require.True(t, resp.Diagnostics.HasError())
	require.False(t, resp.State.Raw.IsNull(), "the state must be saved before the error")
	assert.True(t, resp.State.Raw.IsFullyKnown())
	_, found := projectPropertiesAdoptionRecorded(t, resp.Private)
	assert.True(t, found, "the record survives the error")
}

func TestProjectPropertiesResource_Create_ARefusedWriteTracksNothing(t *testing.T) {
	r, mock := projectPropertiesTestResource(t)
	mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).Return(projectPropertiesTestList(map[string]interface{}{}), nil)
	mock.EXPECT().SetProjectProperties(gomock.Any(), gomock.Any()).Return(errors.New("denied"))

	resp := projectPropertiesAdoptionCreate(t, r, map[string]string{"a": "1"})

	require.True(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())
}

func TestProjectPropertiesResource_Delete_RestoresWhatExistedRemovesWhatDidNotAndReadsBack(t *testing.T) {
	projectPropertiesAdoptionFast(t, 1)
	r, mock := projectPropertiesTestResource(t)
	var sent []webapi.JsonPatchOperation
	mock.EXPECT().SetProjectProperties(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a adocore.SetProjectPropertiesArgs) error {
		sent = *a.PatchDocument
		return nil
	})
	gomock.InOrder(
		// the first read-back is stale, the second shows the restore
		mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).Return(projectPropertiesTestList(map[string]interface{}{"a": "changed", "b": "2"}), nil),
		mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).Return(projectPropertiesTestList(map[string]interface{}{"a": "orig"}), nil),
	)

	resp := projectPropertiesAdoptionDelete(t, r, map[string]string{"a": "changed", "b": "2"},
		adoption.Bag{"a": projectPropertiesAdoptionStr("orig"), "b": nil})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, sent, 2)
	assert.Equal(t, webapi.OperationValues.Remove, *sent[0].Op)
	assert.Equal(t, "/b", *sent[0].Path)
	assert.Equal(t, webapi.OperationValues.Add, *sent[1].Op)
	assert.Equal(t, "/a", *sent[1].Path)
	assert.Equal(t, "orig", *sent[1].Value.(*string))
}

func TestProjectPropertiesResource_Delete_ReturnsTheAPIMessageWhenTheRestoreIsRefused(t *testing.T) {
	r, mock := projectPropertiesTestResource(t)
	mock.EXPECT().SetProjectProperties(gomock.Any(), gomock.Any()).Return(errors.New("VS403: not allowed"))

	resp := projectPropertiesAdoptionDelete(t, r, map[string]string{"a": "1"}, adoption.Bag{"a": projectPropertiesAdoptionStr("orig")})

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "VS403: not allowed")
}

func TestProjectPropertiesResource_Delete_AValueTheServiceDoesNotShowIsAnErrorNamingIt(t *testing.T) {
	projectPropertiesAdoptionFast(t, 1)
	r, mock := projectPropertiesTestResource(t)
	mock.EXPECT().SetProjectProperties(gomock.Any(), gomock.Any()).Return(nil)
	mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).Return(projectPropertiesTestList(map[string]interface{}{"a": "changed"}), nil).AnyTimes()

	resp := projectPropertiesAdoptionDelete(t, r, map[string]string{"a": "changed"}, adoption.Bag{"a": projectPropertiesAdoptionStr("orig")})

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "could not be put back")
}

func TestProjectPropertiesResource_Delete_ToleratesADeletedProject(t *testing.T) {
	r, mock := projectPropertiesTestResource(t)
	mock.EXPECT().SetProjectProperties(gomock.Any(), gomock.Any()).Return(notFoundErr())

	resp := projectPropertiesAdoptionDelete(t, r, map[string]string{"a": "1"}, adoption.Bag{"a": nil})

	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestProjectPropertiesResource_Delete_ImportedResourceLeavesTheProperties(t *testing.T) {
	r, _ := projectPropertiesTestResource(t) // no API call is expected

	resp := projectPropertiesAdoptionDelete(t, r, map[string]string{"a": "1"}, nil)

	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestProjectPropertiesResource_Update_RecordsNamesTheConfigurationAdds(t *testing.T) {
	projectPropertiesAdoptionFast(t, 1)
	r, mock := projectPropertiesTestResource(t)
	mock.EXPECT().SetProjectProperties(gomock.Any(), gomock.Any()).Return(nil)
	// "n" already exists when the update adds it to the managed names.
	mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).Return(projectPropertiesTestList(map[string]interface{}{"a": "1", "n": "theirs"}), nil).AnyTimes()

	state := projectPropertiesTestRaw(t, projectPropertiesTestModel(map[string]string{"a": "1"}))
	plan := projectPropertiesTestRaw(t, projectPropertiesTestModel(map[string]string{"a": "1", "n": "theirs"}))
	resp := &resource.UpdateResponse{State: state}
	req := resource.UpdateRequest{State: state, Plan: tfsdk.Plan{Schema: plan.Schema, Raw: plan.Raw}}
	projectFeaturesInitPrivate(resp)
	raw, err := json.Marshal(adoption.Bag{"a": projectPropertiesAdoptionStr("1")})
	require.NoError(t, err)
	require.False(t, resp.Private.SetKey(context.Background(), projectPropertiesPriorKey, raw).HasError())
	r.Update(context.Background(), req, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	bag, found := projectPropertiesAdoptionRecorded(t, resp.Private)
	require.True(t, found)
	require.NotNil(t, bag["n"])
	assert.Equal(t, "theirs", *bag["n"], "the value the project held before the update wrote it")
	assert.Equal(t, "1", *bag["a"])
}

// The service treats property names case-insensitively and keeps the casing it first stored: the
// record matches names without regard to case and restores the value under the stored spelling.
func TestProjectPropertiesResource_NamesAreMatchedWithoutRegardToCaseAndRestoredUnderTheirStoredSpelling(t *testing.T) {
	projectPropertiesAdoptionFast(t, 1)
	r, mock := projectPropertiesTestResource(t)
	gomock.InOrder(
		// before the write the bag holds "Owner"; the configuration says "owner"
		mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).Return(projectPropertiesTestList(map[string]interface{}{"Owner": "orig"}), nil),
		// after it the service still lists the stored spelling
		mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).Return(projectPropertiesTestList(map[string]interface{}{"Owner": "new"}), nil),
	)
	mock.EXPECT().SetProjectProperties(gomock.Any(), gomock.Any()).Return(nil)

	resp := projectPropertiesAdoptionCreate(t, r, map[string]string{"owner": "new"})
	require.False(t, resp.Diagnostics.HasError(), "the settle must see Owner as owner: %v", resp.Diagnostics)
	bag, found := projectPropertiesAdoptionRecorded(t, resp.Private)
	require.True(t, found)
	require.NotNil(t, bag["owner"], "recorded as existing under the lower-cased name")
	assert.Equal(t, "orig", *bag["owner"])

	// destroy: the bag was changed; the restore writes the stored spelling and the read-back folds case
	var sent []webapi.JsonPatchOperation
	mock.EXPECT().SetProjectProperties(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a adocore.SetProjectPropertiesArgs) error {
		sent = *a.PatchDocument
		return nil
	})
	mock.EXPECT().GetProjectProperties(gomock.Any(), gomock.Any()).Return(projectPropertiesTestList(map[string]interface{}{"Owner": "orig"}), nil)
	state := projectPropertiesTestRaw(t, projectPropertiesTestModel(map[string]string{"owner": "new"}))
	req := resource.DeleteRequest{State: state}
	projectFeaturesInitPrivate(&req)
	for _, key := range []string{projectPropertiesPriorKey, projectPropertiesSpellingKey} {
		raw, d := resp.Private.GetKey(context.Background(), key)
		require.False(t, d.HasError())
		require.NotEmpty(t, raw, key)
		require.False(t, req.Private.SetKey(context.Background(), key, raw).HasError())
	}
	del := &resource.DeleteResponse{State: state}
	r.Delete(context.Background(), req, del)
	require.False(t, del.Diagnostics.HasError(), "%v", del.Diagnostics)
	require.Len(t, sent, 1)
	assert.Equal(t, "/Owner", *sent[0].Path, "the stored spelling is written back")
}
