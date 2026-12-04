//go:build all || workitemtrackingprocess

package workitemtrackingprocess

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	witTypeBehaviorTestWIT      = "Custom.Widget"
	witTypeBehaviorTestBehavior = "System.RequirementBacklogBehavior"
	witTypeBehaviorTestID       = testProcessID + "/" + witTypeBehaviorTestWIT + "/" + witTypeBehaviorTestBehavior
)

func witTypeBehaviorTestAPI(isDefault bool) *workitemtrackingprocess.WorkItemTypeBehavior {
	return &workitemtrackingprocess.WorkItemTypeBehavior{
		Behavior:        &workitemtrackingprocess.WorkItemBehaviorReference{Id: strPtr(witTypeBehaviorTestBehavior)},
		IsDefault:       boolPtr(isDefault),
		IsLegacyDefault: boolPtr(false),
		Url:             strPtr("https://example.invalid/behavior"),
	}
}

func newWitTypeBehaviorTestResource(t *testing.T, mock *azdosdkmocks.MockWorkitemtrackingprocessClient) resource.Resource {
	t.Helper()
	r := NewWorkItemTypeBehaviorResource()
	var resp resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(),
		resource.ConfigureRequest{ProviderData: &client.AggregatedClient{WorkItemTrackingProcessClient: mock}}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	prev := witTypeBehaviorPollInterval
	witTypeBehaviorPollInterval = 0
	t.Cleanup(func() { witTypeBehaviorPollInterval = prev })
	return r
}

func witTypeBehaviorTestConfig(isDefault tftypes.Value) map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"process_id":        tftypes.NewValue(tftypes.String, testProcessID),
		"work_item_type_id": tftypes.NewValue(tftypes.String, witTypeBehaviorTestWIT),
		"behavior_ref_name": tftypes.NewValue(tftypes.String, witTypeBehaviorTestBehavior),
		"is_default":        isDefault,
	}
}

func witTypeBehaviorTestModel(t *testing.T, state tfsdk.State) workItemTypeBehaviorResourceModel {
	t.Helper()
	var m workItemTypeBehaviorResourceModel
	require.False(t, state.Get(context.Background(), &m).HasError())
	return m
}

func witTypeBehaviorTestCreate(t *testing.T, r resource.Resource, isDefault tftypes.Value) *resource.CreateResponse {
	t.Helper()
	schemaResp, objType := resourceSchemaType(t, r)
	plan := rawObject(t, objType, merge(witTypeBehaviorTestConfig(isDefault), map[string]tftypes.Value{
		"id":                tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"is_legacy_default": tftypes.NewValue(tftypes.Bool, tftypes.UnknownValue),
		"url":               tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
	}))
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: schemaResp.Schema, Raw: plan}}, resp)
	return resp
}

func TestUnitWitTypeBehaviorResource_CreateWaitsForReadsToAgree(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().AddBehaviorToWorkItemType(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.AddBehaviorToWorkItemTypeArgs) (*workitemtrackingprocess.WorkItemTypeBehavior, error) {
			assert.Equal(t, testProcessID, args.ProcessId.String())
			assert.Equal(t, witTypeBehaviorTestWIT, *args.WitRefNameForBehaviors)
			assert.Equal(t, witTypeBehaviorTestBehavior, *args.Behavior.Behavior.Id)
			require.NotNil(t, args.Behavior.IsDefault)
			assert.True(t, *args.Behavior.IsDefault)
			return witTypeBehaviorTestAPI(true), nil
		},
	)
	// The plan names is_default, so Create waits for reads to agree with the write.
	mock.EXPECT().GetBehaviorForWorkItemType(gomock.Any(), gomock.Any()).Return(witTypeBehaviorTestAPI(true), nil).Times(witTypeBehaviorConsecutiveReads)
	r := newWitTypeBehaviorTestResource(t, mock)

	resp := witTypeBehaviorTestCreate(t, r, tftypes.NewValue(tftypes.Bool, true))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	m := witTypeBehaviorTestModel(t, resp.State)
	assert.Equal(t, witTypeBehaviorTestID, m.ID.ValueString())
	assert.True(t, m.IsDefault.ValueBool())
	assert.False(t, m.IsLegacyDefault.ValueBool())
	assert.Equal(t, "https://example.invalid/behavior", m.URL.ValueString())
}

func TestUnitWitTypeBehaviorResource_CreateOmitsUnsetIsDefault(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().AddBehaviorToWorkItemType(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.AddBehaviorToWorkItemTypeArgs) (*workitemtrackingprocess.WorkItemTypeBehavior, error) {
			assert.Nil(t, args.Behavior.IsDefault, "an unset is_default must not be sent")
			return witTypeBehaviorTestAPI(false), nil
		},
	)
	// No Get: the plan does not name is_default, so the write response is the state.
	r := newWitTypeBehaviorTestResource(t, mock)

	resp := witTypeBehaviorTestCreate(t, r, tftypes.NewValue(tftypes.Bool, tftypes.UnknownValue))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, witTypeBehaviorTestModel(t, resp.State).IsDefault.ValueBool())
}

// A write that returns no body leaves the service to catch up: Create polls
// until the read serves the association, and never stores the stale answer.
func TestUnitWitTypeBehaviorResource_CreateSurvivesStaleRead(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().AddBehaviorToWorkItemType(gomock.Any(), gomock.Any()).Return(nil, nil)
	gomock.InOrder(
		mock.EXPECT().GetBehaviorForWorkItemType(gomock.Any(), gomock.Any()).Return(nil, notFoundErr()),
		mock.EXPECT().GetBehaviorForWorkItemType(gomock.Any(), gomock.Any()).Return(witTypeBehaviorTestAPI(false), nil),
		mock.EXPECT().GetBehaviorForWorkItemType(gomock.Any(), gomock.Any()).Return(witTypeBehaviorTestAPI(true), nil).Times(witTypeBehaviorConsecutiveReads),
	)
	r := newWitTypeBehaviorTestResource(t, mock)

	resp := witTypeBehaviorTestCreate(t, r, tftypes.NewValue(tftypes.Bool, true))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, witTypeBehaviorTestModel(t, resp.State).IsDefault.ValueBool(), "state must reflect the write, not the stale read")
}

// The write response can say true while the first reads still serve false; a
// single agreeing read followed by a stale one must not end the wait.
func TestUnitWitTypeBehaviorResource_CreateIgnoresStaleReadAfterWriteResponse(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().AddBehaviorToWorkItemType(gomock.Any(), gomock.Any()).Return(witTypeBehaviorTestAPI(true), nil)
	gomock.InOrder(
		mock.EXPECT().GetBehaviorForWorkItemType(gomock.Any(), gomock.Any()).Return(witTypeBehaviorTestAPI(false), nil),
		mock.EXPECT().GetBehaviorForWorkItemType(gomock.Any(), gomock.Any()).Return(witTypeBehaviorTestAPI(true), nil),
		mock.EXPECT().GetBehaviorForWorkItemType(gomock.Any(), gomock.Any()).Return(witTypeBehaviorTestAPI(false), nil),
		mock.EXPECT().GetBehaviorForWorkItemType(gomock.Any(), gomock.Any()).Return(witTypeBehaviorTestAPI(true), nil).Times(witTypeBehaviorConsecutiveReads),
	)
	r := newWitTypeBehaviorTestResource(t, mock)

	resp := witTypeBehaviorTestCreate(t, r, tftypes.NewValue(tftypes.Bool, true))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, witTypeBehaviorTestModel(t, resp.State).IsDefault.ValueBool())
}

// A read that never agrees is a clear error, and the association the write did
// create stays in state (tainted by Terraform) rather than being orphaned.
func TestUnitWitTypeBehaviorResource_CreatePollTimeoutKeepsAssociationInState(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().AddBehaviorToWorkItemType(gomock.Any(), gomock.Any()).Return(witTypeBehaviorTestAPI(true), nil)
	mock.EXPECT().GetBehaviorForWorkItemType(gomock.Any(), gomock.Any()).Return(witTypeBehaviorTestAPI(false), nil).AnyTimes()
	r := newWitTypeBehaviorTestResource(t, mock)
	prev := witTypeBehaviorPollTimeout
	witTypeBehaviorPollTimeout = 0
	t.Cleanup(func() { witTypeBehaviorPollTimeout = prev })

	resp := witTypeBehaviorTestCreate(t, r, tftypes.NewValue(tftypes.Bool, true))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
	assert.False(t, resp.State.Raw.IsNull(), "the created association must stay in state")
}

func TestUnitWitTypeBehaviorResource_CreateErrorIsReported(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().AddBehaviorToWorkItemType(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	r := newWitTypeBehaviorTestResource(t, mock)

	resp := witTypeBehaviorTestCreate(t, r, tftypes.NewValue(tftypes.Bool, tftypes.UnknownValue))
	assert.True(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())
}

func witTypeBehaviorTestPrior(t *testing.T, r resource.Resource, isDefault bool) tftypes.Value {
	t.Helper()
	_, objType := resourceSchemaType(t, r)
	return rawObject(t, objType, merge(witTypeBehaviorTestConfig(tftypes.NewValue(tftypes.Bool, isDefault)), map[string]tftypes.Value{
		"id":                tftypes.NewValue(tftypes.String, witTypeBehaviorTestID),
		"is_legacy_default": tftypes.NewValue(tftypes.Bool, false),
		"url":               tftypes.NewValue(tftypes.String, "https://example.invalid/behavior"),
	}))
}

func witTypeBehaviorTestRead(t *testing.T, r resource.Resource) *resource.ReadResponse {
	t.Helper()
	schemaResp, _ := resourceSchemaType(t, r)
	prior := witTypeBehaviorTestPrior(t, r, false)
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: prior}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: schemaResp.Schema, Raw: prior}}, resp)
	return resp
}

func TestUnitWitTypeBehaviorResource_ReadFlattensDrift(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().GetBehaviorForWorkItemType(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.GetBehaviorForWorkItemTypeArgs) (*workitemtrackingprocess.WorkItemTypeBehavior, error) {
			assert.Equal(t, witTypeBehaviorTestBehavior, *args.BehaviorRefName)
			assert.Equal(t, witTypeBehaviorTestWIT, *args.WitRefNameForBehaviors)
			got := witTypeBehaviorTestAPI(true)
			got.IsLegacyDefault = boolPtr(true)
			return got, nil
		},
	)
	r := newWitTypeBehaviorTestResource(t, mock)

	resp := witTypeBehaviorTestRead(t, r)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	m := witTypeBehaviorTestModel(t, resp.State)
	assert.True(t, m.IsDefault.ValueBool())
	assert.True(t, m.IsLegacyDefault.ValueBool())
}

func TestUnitWitTypeBehaviorResource_ReadNotFoundRemovesResource(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().GetBehaviorForWorkItemType(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
	r := newWitTypeBehaviorTestResource(t, mock)

	resp := witTypeBehaviorTestRead(t, r)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a 404 means deleted outside Terraform")
}

func TestUnitWitTypeBehaviorResource_ReadOtherErrorIsReported(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().GetBehaviorForWorkItemType(gomock.Any(), gomock.Any()).Return(nil, errors.New("throttled"))
	r := newWitTypeBehaviorTestResource(t, mock)

	resp := witTypeBehaviorTestRead(t, r)
	assert.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "a non-404 error must not drop the resource")
}

func witTypeBehaviorTestUpdate(t *testing.T, r resource.Resource, want bool) *resource.UpdateResponse {
	t.Helper()
	schemaResp, objType := resourceSchemaType(t, r)
	state := witTypeBehaviorTestPrior(t, r, !want)
	plan := rawObject(t, objType, merge(witTypeBehaviorTestConfig(tftypes.NewValue(tftypes.Bool, want)), map[string]tftypes.Value{
		"id":                tftypes.NewValue(tftypes.String, witTypeBehaviorTestID),
		"is_legacy_default": tftypes.NewValue(tftypes.Bool, tftypes.UnknownValue),
		"url":               tftypes.NewValue(tftypes.String, "https://example.invalid/behavior"),
	}))
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: state}}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: schemaResp.Schema, Raw: plan},
		State: tfsdk.State{Schema: schemaResp.Schema, Raw: state},
	}, resp)
	return resp
}

func TestUnitWitTypeBehaviorResource_UpdateSendsIsDefault(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().UpdateBehaviorToWorkItemType(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.UpdateBehaviorToWorkItemTypeArgs) (*workitemtrackingprocess.WorkItemTypeBehavior, error) {
			assert.Equal(t, witTypeBehaviorTestBehavior, *args.Behavior.Behavior.Id)
			require.NotNil(t, args.Behavior.IsDefault)
			assert.True(t, *args.Behavior.IsDefault)
			return witTypeBehaviorTestAPI(true), nil
		},
	)
	mock.EXPECT().GetBehaviorForWorkItemType(gomock.Any(), gomock.Any()).Return(witTypeBehaviorTestAPI(true), nil).Times(witTypeBehaviorConsecutiveReads)
	r := newWitTypeBehaviorTestResource(t, mock)

	resp := witTypeBehaviorTestUpdate(t, r, true)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, witTypeBehaviorTestModel(t, resp.State).IsDefault.ValueBool())
}

// The service can answer an update with, or read back, the pre-write flag.
func TestUnitWitTypeBehaviorResource_UpdateSurvivesStaleRead(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().UpdateBehaviorToWorkItemType(gomock.Any(), gomock.Any()).Return(witTypeBehaviorTestAPI(false), nil)
	gomock.InOrder(
		mock.EXPECT().GetBehaviorForWorkItemType(gomock.Any(), gomock.Any()).Return(witTypeBehaviorTestAPI(false), nil),
		mock.EXPECT().GetBehaviorForWorkItemType(gomock.Any(), gomock.Any()).Return(witTypeBehaviorTestAPI(true), nil).Times(witTypeBehaviorConsecutiveReads),
	)
	r := newWitTypeBehaviorTestResource(t, mock)

	resp := witTypeBehaviorTestUpdate(t, r, true)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, witTypeBehaviorTestModel(t, resp.State).IsDefault.ValueBool())
}

func TestUnitWitTypeBehaviorResource_UpdateErrorIsReported(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().UpdateBehaviorToWorkItemType(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	r := newWitTypeBehaviorTestResource(t, mock)

	assert.True(t, witTypeBehaviorTestUpdate(t, r, true).Diagnostics.HasError())
}

func witTypeBehaviorTestDelete(t *testing.T, r resource.Resource) *resource.DeleteResponse {
	t.Helper()
	schemaResp, _ := resourceSchemaType(t, r)
	prior := witTypeBehaviorTestPrior(t, r, false)
	resp := &resource.DeleteResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: prior}}
	r.Delete(context.Background(), resource.DeleteRequest{State: tfsdk.State{Schema: schemaResp.Schema, Raw: prior}}, resp)
	return resp
}

func TestUnitWitTypeBehaviorResource_Delete(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().RemoveBehaviorFromWorkItemType(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.RemoveBehaviorFromWorkItemTypeArgs) error {
			assert.Equal(t, testProcessID, args.ProcessId.String())
			assert.Equal(t, witTypeBehaviorTestWIT, *args.WitRefNameForBehaviors)
			assert.Equal(t, witTypeBehaviorTestBehavior, *args.BehaviorRefName)
			return nil
		},
	)
	r := newWitTypeBehaviorTestResource(t, mock)
	require.False(t, witTypeBehaviorTestDelete(t, r).Diagnostics.HasError())
}

func TestUnitWitTypeBehaviorResource_DeleteAlreadyGoneIsFine(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().RemoveBehaviorFromWorkItemType(gomock.Any(), gomock.Any()).Return(notFoundErr())
	r := newWitTypeBehaviorTestResource(t, mock)
	assert.False(t, witTypeBehaviorTestDelete(t, r).Diagnostics.HasError())
}

func TestUnitWitTypeBehaviorResource_DeleteErrorIsReported(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().RemoveBehaviorFromWorkItemType(gomock.Any(), gomock.Any()).Return(errors.New("boom"))
	r := newWitTypeBehaviorTestResource(t, mock)
	assert.True(t, witTypeBehaviorTestDelete(t, r).Diagnostics.HasError())
}

func TestUnitWitTypeBehaviorResource_ImportState(t *testing.T) {
	r := NewWorkItemTypeBehaviorResource()
	schemaResp, objType := resourceSchemaType(t, r)
	imp := func(id string) *resource.ImportStateResponse {
		resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
		r.(resource.ResourceWithImportState).ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
		return resp
	}

	ok := imp(witTypeBehaviorTestID)
	require.False(t, ok.Diagnostics.HasError(), "%v", ok.Diagnostics)
	m := witTypeBehaviorTestModel(t, ok.State)
	assert.Equal(t, testProcessID, m.ProcessID.ValueString())
	assert.Equal(t, witTypeBehaviorTestWIT, m.WorkItemTypeID.ValueString())
	assert.Equal(t, witTypeBehaviorTestBehavior, m.BehaviorRefName.ValueString())

	for _, bad := range []string{"", "only", "a/b", "not-a-uuid/Custom.Widget/System.RequirementBacklogBehavior", testProcessID + "//x", testProcessID + "/x/"} {
		assert.True(t, imp(bad).Diagnostics.HasError(), "import ID %q must be rejected", bad)
	}
}

func TestUnitWitTypeBehaviorResource_ForceNewAttributes(t *testing.T) {
	r := NewWorkItemTypeBehaviorResource()
	schemaResp, _ := resourceSchemaType(t, r)
	for _, name := range []string{"process_id", "work_item_type_id", "behavior_ref_name"} {
		attr, ok := schemaResp.Schema.Attributes[name]
		require.True(t, ok, name)
		assert.True(t, attr.IsRequired(), name)
	}
	assert.True(t, schemaResp.Schema.Attributes["is_default"].IsOptional())
	assert.True(t, schemaResp.Schema.Attributes["is_default"].IsComputed())
	assert.True(t, schemaResp.Schema.Attributes["is_legacy_default"].IsComputed())
	assert.False(t, schemaResp.Schema.Attributes["is_legacy_default"].IsOptional())
}

// ── data source ──────────────────────────────────────────────────────────────

func witTypeBehaviorTestDataSource(t *testing.T, mock *azdosdkmocks.MockWorkitemtrackingprocessClient) *workItemTypeBehaviorDataSource {
	t.Helper()
	return &workItemTypeBehaviorDataSource{client: &client.AggregatedClient{WorkItemTrackingProcessClient: mock}}
}

func witTypeBehaviorTestDataConfig() map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"process_id":        tftypes.NewValue(tftypes.String, testProcessID),
		"work_item_type_id": tftypes.NewValue(tftypes.String, witTypeBehaviorTestWIT),
		"behavior_ref_name": tftypes.NewValue(tftypes.String, witTypeBehaviorTestBehavior),
	}
}

func TestUnitWitTypeBehaviorDataSource_Read(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().GetBehaviorForWorkItemType(gomock.Any(), gomock.Any()).Return(witTypeBehaviorTestAPI(true), nil)

	resp := runDataSourceRead(t, witTypeBehaviorTestDataSource(t, mock), witTypeBehaviorTestDataConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var m workItemTypeBehaviorDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &m).HasError())
	assert.Equal(t, witTypeBehaviorTestID, m.ID.ValueString())
	assert.Equal(t, types.BoolValue(true), m.IsDefault)
	assert.Equal(t, types.BoolValue(false), m.IsLegacyDefault)
	assert.Equal(t, "https://example.invalid/behavior", m.URL.ValueString())
}

func TestUnitWitTypeBehaviorDataSource_NotFoundIsAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().GetBehaviorForWorkItemType(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())

	resp := runDataSourceRead(t, witTypeBehaviorTestDataSource(t, mock), witTypeBehaviorTestDataConfig())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Not found")
}

func TestUnitWitTypeBehaviorDataSource_OtherErrorIsReported(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().GetBehaviorForWorkItemType(gomock.Any(), gomock.Any()).Return(nil, errors.New("throttled"))

	resp := runDataSourceRead(t, witTypeBehaviorTestDataSource(t, mock), witTypeBehaviorTestDataConfig())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Read error")
}

func TestUnitWitTypeBehaviorDataSource_InvalidProcessIDRejectedWithoutCall(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	cfg := witTypeBehaviorTestDataConfig()
	cfg["process_id"] = tftypes.NewValue(tftypes.String, "nope")

	resp := runDataSourceRead(t, witTypeBehaviorTestDataSource(t, mock), cfg)
	assert.True(t, resp.Diagnostics.HasError())
}
