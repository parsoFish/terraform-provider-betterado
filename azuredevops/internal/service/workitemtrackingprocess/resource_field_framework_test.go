//go:build all || workitemtrackingprocess

package workitemtrackingprocess

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	fieldTestWitRefName   = "Custom.TestWit"
	fieldTestFieldRefName = "Custom.TestField"
)

func newFieldResourceForTest(t *testing.T, mock *azdosdkmocks.MockWorkitemtrackingprocessClient) resource.Resource {
	t.Helper()
	r := NewFieldResource()
	var resp resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(),
		resource.ConfigureRequest{ProviderData: &client.AggregatedClient{WorkItemTrackingProcessClient: mock}}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	prev := fieldMinPollInterval
	fieldMinPollInterval = 0
	t.Cleanup(func() { fieldMinPollInterval = prev })
	return r
}

func fieldTestID() tftypes.Value {
	return tftypes.NewValue(tftypes.String, testProcessID+"/"+fieldTestWitRefName+"/"+fieldTestFieldRefName)
}

// fieldTestConfig is what the practitioner wrote.
func fieldTestConfig(extra map[string]tftypes.Value) map[string]tftypes.Value {
	return merge(map[string]tftypes.Value{
		"process_id":        tftypes.NewValue(tftypes.String, testProcessID),
		"work_item_type_id": tftypes.NewValue(tftypes.String, fieldTestWitRefName),
		"field_id":          tftypes.NewValue(tftypes.String, fieldTestFieldRefName),
	}, extra)
}

// fieldTestCreatePlan is what the framework plans for a create: defaults for
// read_only and required, unknown for every computed attribute. A write-only
// attribute is always null in the plan.
func fieldTestCreatePlan(extra map[string]tftypes.Value) map[string]tftypes.Value {
	unknownString := tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
	return merge(fieldTestConfig(map[string]tftypes.Value{
		"id":            unknownString,
		"read_only":     tftypes.NewValue(tftypes.Bool, false),
		"required":      tftypes.NewValue(tftypes.Bool, false),
		"customization": unknownString,
		"is_locked":     tftypes.NewValue(tftypes.Bool, tftypes.UnknownValue),
		"url":           unknownString,
		"name":          unknownString,
		"description":   unknownString,
		"type":          unknownString,
	}), extra)
}

// fieldTestPriorState is a stored field assignment.
func fieldTestPriorState() map[string]tftypes.Value {
	return fieldTestConfig(map[string]tftypes.Value{
		"id":            fieldTestID(),
		"read_only":     tftypes.NewValue(tftypes.Bool, false),
		"required":      tftypes.NewValue(tftypes.Bool, false),
		"customization": tftypes.NewValue(tftypes.String, "custom"),
		"is_locked":     tftypes.NewValue(tftypes.Bool, false),
		"url":           tftypes.NewValue(tftypes.String, "https://example.invalid/field"),
		"name":          tftypes.NewValue(tftypes.String, "Test Field"),
		"description":   tftypes.NewValue(tftypes.String, "a description"),
		"type":          tftypes.NewValue(tftypes.String, "string"),
	})
}

func fieldAPIResult() *workitemtrackingprocess.ProcessWorkItemTypeField {
	custom := workitemtrackingprocess.CustomizationTypeValues.Custom
	fieldType := workitemtrackingprocess.FieldTypeValues.String
	return &workitemtrackingprocess.ProcessWorkItemTypeField{
		ReferenceName: strPtr(fieldTestFieldRefName),
		Name:          strPtr("Test Field"),
		Description:   strPtr("a description"),
		Type:          &fieldType,
		Customization: &custom,
		IsLocked:      boolPtr(false),
		ReadOnly:      boolPtr(false),
		Required:      boolPtr(false),
		Url:           strPtr("https://example.invalid/field"),
	}
}

func fieldTestCreate(t *testing.T, r resource.Resource, config, plan map[string]tftypes.Value) *resource.CreateResponse {
	t.Helper()
	schemaResp, objType := resourceSchemaType(t, r)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	r.Create(context.Background(), resource.CreateRequest{
		Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: rawObject(t, objType, config)},
		Plan:   tfsdk.Plan{Schema: schemaResp.Schema, Raw: rawObject(t, objType, plan)},
	}, resp)
	return resp
}

func fieldTestUpdate(t *testing.T, r resource.Resource, config, plan map[string]tftypes.Value) *resource.UpdateResponse {
	t.Helper()
	schemaResp, objType := resourceSchemaType(t, r)
	prior := rawObject(t, objType, fieldTestPriorState())
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: prior}}
	r.Update(context.Background(), resource.UpdateRequest{
		Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: rawObject(t, objType, config)},
		Plan:   tfsdk.Plan{Schema: schemaResp.Schema, Raw: rawObject(t, objType, plan)},
		State:  tfsdk.State{Schema: schemaResp.Schema, Raw: prior},
	}, resp)
	return resp
}

func fieldTestModel(t *testing.T, state tfsdk.State) fieldResourceModel {
	t.Helper()
	var model fieldResourceModel
	require.False(t, state.Get(context.Background(), &model).HasError())
	return model
}

func TestUnitFieldResource_SchemaShape(t *testing.T) {
	schemaResp, _ := resourceSchemaType(t, NewFieldResource())
	attrs := schemaResp.Schema.Attributes

	allowGroups, ok := attrs["allow_groups"]
	require.True(t, ok)
	assert.True(t, allowGroups.IsWriteOnly(), "the API never returns allowGroups, so it must be write-only")
	assert.False(t, allowGroups.IsComputed())

	for _, name := range []string{"name", "description", "type"} {
		a, ok := attrs[name]
		require.True(t, ok, "%s must be exported", name)
		assert.True(t, a.IsComputed(), name)
		assert.False(t, a.IsOptional(), name)
	}
}

// The defect: allow_groups was planned as a plain attribute and the API never
// returns it. As write-only it is null in the plan, so Create must send the
// value the practitioner wrote in the configuration.
func TestUnitFieldResource_CreateSendsWriteOnlyAllowGroupsFromConfig(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().AddFieldToWorkItemType(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.AddFieldToWorkItemTypeArgs) (*workitemtrackingprocess.ProcessWorkItemTypeField, error) {
			require.NotNil(t, args.Field.AllowGroups, "allow_groups = true in the configuration must reach the API")
			assert.True(t, *args.Field.AllowGroups)
			return fieldAPIResult(), nil
		},
	)
	r := newFieldResourceForTest(t, mock)

	cfg := fieldTestConfig(map[string]tftypes.Value{"allow_groups": tftypes.NewValue(tftypes.Bool, true)})
	resp := fieldTestCreate(t, r, cfg, fieldTestCreatePlan(nil))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.True(t, fieldTestModel(t, resp.State).AllowGroups.IsNull(), "write-only values are never stored in state")
}

func TestUnitFieldResource_CreateOmitsAllowGroupsWhenNotConfigured(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().AddFieldToWorkItemType(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.AddFieldToWorkItemTypeArgs) (*workitemtrackingprocess.ProcessWorkItemTypeField, error) {
			assert.Nil(t, args.Field.AllowGroups)
			return fieldAPIResult(), nil
		},
	)
	r := newFieldResourceForTest(t, mock)

	resp := fieldTestCreate(t, r, fieldTestConfig(nil), fieldTestCreatePlan(nil))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestUnitFieldResource_CreateFlattensComputedFields(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().AddFieldToWorkItemType(gomock.Any(), gomock.Any()).Return(fieldAPIResult(), nil)
	r := newFieldResourceForTest(t, mock)

	resp := fieldTestCreate(t, r, fieldTestConfig(nil), fieldTestCreatePlan(nil))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	model := fieldTestModel(t, resp.State)
	assert.Equal(t, "Test Field", model.Name.ValueString())
	assert.Equal(t, "a description", model.Description.ValueString())
	assert.Equal(t, "string", model.Type.ValueString())
}

// The service can answer a write with the object as it was before the write.
// State must reflect what was written, so Create polls until the read agrees.
func TestUnitFieldResource_CreateSurvivesStaleWriteResponse(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().AddFieldToWorkItemType(gomock.Any(), gomock.Any()).Return(fieldAPIResult(), nil)
	fresh := fieldAPIResult()
	fresh.Required = boolPtr(true)
	gomock.InOrder(
		mock.EXPECT().GetWorkItemTypeField(gomock.Any(), gomock.Any()).Return(fieldAPIResult(), nil),
		mock.EXPECT().GetWorkItemTypeField(gomock.Any(), gomock.Any()).Return(fresh, nil),
	)
	r := newFieldResourceForTest(t, mock)

	plan := fieldTestCreatePlan(map[string]tftypes.Value{"required": tftypes.NewValue(tftypes.Bool, true)})
	resp := fieldTestCreate(t, r, fieldTestConfig(map[string]tftypes.Value{"required": tftypes.NewValue(tftypes.Bool, true)}), plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, fieldTestModel(t, resp.State).Required.ValueBool())
}

func TestUnitFieldResource_CreateReportsPollFailure(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().AddFieldToWorkItemType(gomock.Any(), gomock.Any()).Return(fieldAPIResult(), nil)
	mock.EXPECT().GetWorkItemTypeField(gomock.Any(), gomock.Any()).Return(nil, errors.New("throttled"))
	r := newFieldResourceForTest(t, mock)

	plan := fieldTestCreatePlan(map[string]tftypes.Value{"required": tftypes.NewValue(tftypes.Bool, true)})
	resp := fieldTestCreate(t, r, fieldTestConfig(nil), plan)
	assert.True(t, resp.Diagnostics.HasError(), "a read that cannot confirm the write must not be trusted")
}

func TestUnitFieldResource_ReadFlattensComputedFields(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().GetWorkItemTypeField(gomock.Any(), gomock.Any()).Return(fieldAPIResult(), nil)
	r := newFieldResourceForTest(t, mock)
	schemaResp, objType := resourceSchemaType(t, r)

	prior := rawObject(t, objType, fieldTestConfig(map[string]tftypes.Value{"id": fieldTestID()}))
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: prior}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: schemaResp.Schema, Raw: prior}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	model := fieldTestModel(t, resp.State)
	assert.Equal(t, "Test Field", model.Name.ValueString())
	assert.Equal(t, "string", model.Type.ValueString())
	assert.Equal(t, "a description", model.Description.ValueString())
}

func TestUnitFieldResource_UpdateSendsAllowGroupsFromConfig(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().UpdateWorkItemTypeField(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.UpdateWorkItemTypeFieldArgs) (*workitemtrackingprocess.ProcessWorkItemTypeField, error) {
			require.NotNil(t, args.Field.AllowGroups)
			assert.True(t, *args.Field.AllowGroups)
			return fieldAPIResult(), nil
		},
	)
	r := newFieldResourceForTest(t, mock)

	resp := fieldTestUpdate(t, r,
		fieldTestConfig(map[string]tftypes.Value{"allow_groups": tftypes.NewValue(tftypes.Bool, true)}),
		fieldTestPriorState())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, fieldTestModel(t, resp.State).AllowGroups.IsNull())
}

func TestUnitFieldResource_UpdateSurvivesStaleWriteResponse(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().UpdateWorkItemTypeField(gomock.Any(), gomock.Any()).Return(fieldAPIResult(), nil)
	fresh := fieldAPIResult()
	fresh.ReadOnly = boolPtr(true)
	gomock.InOrder(
		mock.EXPECT().GetWorkItemTypeField(gomock.Any(), gomock.Any()).Return(fieldAPIResult(), nil),
		mock.EXPECT().GetWorkItemTypeField(gomock.Any(), gomock.Any()).Return(fresh, nil),
	)
	r := newFieldResourceForTest(t, mock)

	plan := merge(fieldTestPriorState(), map[string]tftypes.Value{"read_only": tftypes.NewValue(tftypes.Bool, true)})
	resp := fieldTestUpdate(t, r, fieldTestConfig(nil), plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, fieldTestModel(t, resp.State).ReadOnly.ValueBool(), "state must reflect the write, not the stale read")
}
