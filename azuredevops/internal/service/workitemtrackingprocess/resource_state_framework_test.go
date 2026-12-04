//go:build all || workitemtrackingprocess

package workitemtrackingprocess

import (
	"context"
	"testing"

	"github.com/google/uuid"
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
	stateResTestProcessID = "adcc42ab-9882-485e-a3ed-7678f01f66bc"
	stateResTestWitRef    = "Custom.Widget"
	stateResTestStateID   = "7b7e3e8c-e500-40b6-ad56-d59b8d64d757"
)

func stateResTestResource(t *testing.T) (resource.Resource, *azdosdkmocks.MockWorkitemtrackingprocessClient) {
	t.Helper()
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(gomock.NewController(t))
	r := NewStateResource()
	var resp resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(),
		resource.ConfigureRequest{ProviderData: &client.AggregatedClient{WorkItemTrackingProcessClient: mock}}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	return r, mock
}

func stateResTestAPIState(hidden *bool, customization *workitemtrackingprocess.CustomizationType) *workitemtrackingprocess.WorkItemStateResultModel {
	id := uuid.MustParse(stateResTestStateID)
	return &workitemtrackingprocess.WorkItemStateResultModel{
		Id: &id, Name: strPtr("Ready"), Color: strPtr("b2b2b2"), StateCategory: strPtr("Proposed"), Order: intPtr(2),
		Url: strPtr("https://example.invalid/state"), Hidden: hidden, CustomizationType: customization,
	}
}

func stateResTestConfig() map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"process_id":        tftypes.NewValue(tftypes.String, stateResTestProcessID),
		"work_item_type_id": tftypes.NewValue(tftypes.String, stateResTestWitRef),
		"name":              tftypes.NewValue(tftypes.String, "Ready"),
		"color":             tftypes.NewValue(tftypes.String, "#b2b2b2"),
		"state_category":    tftypes.NewValue(tftypes.String, "Proposed"),
		"order":             tftypes.NewValue(tftypes.Number, 2),
	}
}

func stateResTestUnknownComputed() map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"id":                 tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"url":                tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"customization_type": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"hidden":             tftypes.NewValue(tftypes.Bool, tftypes.UnknownValue),
	}
}

func stateResTestModel(t *testing.T, state tfsdk.State) stateResourceModel {
	t.Helper()
	var model stateResourceModel
	require.False(t, state.Get(context.Background(), &model).HasError())
	return model
}

func TestUnitStateResource_SchemaExposesComputedCustomizationTypeAndHidden(t *testing.T) {
	r, _ := stateResTestResource(t)
	schemaResp, _ := resourceSchemaType(t, r)
	for _, name := range []string{"customization_type", "hidden"} {
		attribute, ok := schemaResp.Schema.Attributes[name]
		require.True(t, ok, "%s is in the schema", name)
		assert.True(t, attribute.IsComputed(), "%s is computed", name)
		assert.False(t, attribute.IsRequired() || attribute.IsOptional(), "%s is not configurable", name)
	}
}

func TestUnitStateResource_FlattenCustomizationTypeAndHidden(t *testing.T) {
	custom := workitemtrackingprocess.CustomizationTypeValues.Custom
	inherited := workitemtrackingprocess.CustomizationTypeValues.Inherited
	cases := map[string]struct {
		hidden        *bool
		customization *workitemtrackingprocess.CustomizationType
		wantHidden    bool
		wantType      string
	}{
		"custom, hidden omitted (visible)": {nil, &custom, false, "custom"},
		"inherited, explicitly hidden":     {boolPtr(true), &inherited, true, "inherited"},
		"explicitly visible":               {boolPtr(false), &custom, false, "custom"},
	}
	r := &stateResource{}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var model stateResourceModel
			r.flattenState(&model, stateResTestAPIState(tc.hidden, tc.customization))
			assert.Equal(t, tc.wantHidden, model.Hidden.ValueBool())
			assert.False(t, model.Hidden.IsNull(), "hidden is always known")
			assert.Equal(t, tc.wantType, model.CustomizationType.ValueString())
		})
	}
}

func TestUnitStateResource_FlattenWithoutCustomizationTypeIsKnownNull(t *testing.T) {
	r := &stateResource{}
	var model stateResourceModel
	r.flattenState(&model, stateResTestAPIState(nil, nil))
	assert.True(t, model.CustomizationType.IsNull())
	assert.False(t, model.CustomizationType.IsUnknown())
}

// Create builds state from the write's own response: no read is issued after the write, so a
// stale read cannot put the old values into state.
func TestUnitStateResource_CreateBuildsStateFromWriteResponse(t *testing.T) {
	r, mock := stateResTestResource(t)
	custom := workitemtrackingprocess.CustomizationTypeValues.Custom
	mock.EXPECT().CreateStateDefinition(gomock.Any(), gomock.Any()).Return(stateResTestAPIState(nil, &custom), nil)
	mock.EXPECT().GetStateDefinition(gomock.Any(), gomock.Any()).Times(0)

	schemaResp, objType := resourceSchemaType(t, r)
	plan := rawObject(t, objType, merge(stateResTestConfig(), stateResTestUnknownComputed()))
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: schemaResp.Schema, Raw: plan}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	model := stateResTestModel(t, resp.State)
	assert.Equal(t, stateResTestStateID, model.ID.ValueString())
	assert.Equal(t, "custom", model.CustomizationType.ValueString())
	assert.False(t, model.Hidden.ValueBool())
	assert.False(t, model.Hidden.IsUnknown())
}

func TestUnitStateResource_CreateLeavesNoComputedValueUnknown(t *testing.T) {
	r, mock := stateResTestResource(t)
	mock.EXPECT().CreateStateDefinition(gomock.Any(), gomock.Any()).Return(stateResTestAPIState(nil, nil), nil)

	schemaResp, objType := resourceSchemaType(t, r)
	plan := rawObject(t, objType, merge(stateResTestConfig(), stateResTestUnknownComputed()))
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: schemaResp.Schema, Raw: plan}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	model := stateResTestModel(t, resp.State)
	assert.False(t, model.CustomizationType.IsUnknown(), "an omitted customizationType must not stay unknown after apply")
	assert.False(t, model.Hidden.IsUnknown())
}

func TestUnitStateResource_ReadRefreshesComputedFields(t *testing.T) {
	r, mock := stateResTestResource(t)
	custom := workitemtrackingprocess.CustomizationTypeValues.Custom
	mock.EXPECT().GetStateDefinition(gomock.Any(), gomock.Any()).Return(stateResTestAPIState(boolPtr(true), &custom), nil)

	schemaResp, objType := resourceSchemaType(t, r)
	prior := rawObject(t, objType, merge(stateResTestConfig(), map[string]tftypes.Value{
		"id": tftypes.NewValue(tftypes.String, stateResTestStateID),
	}))
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: prior}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: schemaResp.Schema, Raw: prior}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	model := stateResTestModel(t, resp.State)
	assert.True(t, model.Hidden.ValueBool(), "the value the service reports wins over a prior state without hidden")
	assert.Equal(t, "custom", model.CustomizationType.ValueString())
}

func TestUnitStateResource_UpdateKeepsComputedFieldsWhenResponseOmitsThem(t *testing.T) {
	r, mock := stateResTestResource(t)
	mock.EXPECT().UpdateStateDefinition(gomock.Any(), gomock.Any()).Return(stateResTestAPIState(nil, nil), nil)

	schemaResp, objType := resourceSchemaType(t, r)
	known := map[string]tftypes.Value{
		"id":                 tftypes.NewValue(tftypes.String, stateResTestStateID),
		"url":                tftypes.NewValue(tftypes.String, "https://example.invalid/state"),
		"customization_type": tftypes.NewValue(tftypes.String, "custom"),
		"hidden":             tftypes.NewValue(tftypes.Bool, false),
	}
	state := rawObject(t, objType, merge(stateResTestConfig(), known))
	plan := rawObject(t, objType, merge(stateResTestConfig(), known))
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: state}}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: schemaResp.Schema, Raw: plan},
		State: tfsdk.State{Schema: schemaResp.Schema, Raw: state},
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	model := stateResTestModel(t, resp.State)
	assert.Equal(t, "custom", model.CustomizationType.ValueString(), "the planned (known) value is not replaced by null")
	assert.False(t, model.Hidden.ValueBool())
}
