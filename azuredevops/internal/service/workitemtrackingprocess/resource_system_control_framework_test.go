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
	systemControlTestProcessID = "11111111-2222-3333-4444-555555555555"
	systemControlTestWitRef    = "Custom.Bug"
	systemControlTestControlID = "System.AreaPath"
)

func systemControlTestResource(t *testing.T, mock *azdosdkmocks.MockWorkitemtrackingprocessClient) resource.Resource {
	t.Helper()
	r := NewSystemControlResource()
	var resp resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(),
		resource.ConfigureRequest{ProviderData: &client.AggregatedClient{WorkItemTrackingProcessClient: mock}}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	return r
}

func systemControlTestMock(t *testing.T) *azdosdkmocks.MockWorkitemtrackingprocessClient {
	t.Helper()
	return azdosdkmocks.NewMockWorkitemtrackingprocessClient(gomock.NewController(t))
}

// systemControlTestAPIControl is what the service returns for an edited control.
func systemControlTestAPIControl(label, metadata, watermark string) *workitemtrackingprocess.Control {
	contributionInputs := map[string]interface{}{"Name": "value", "Count": 3}
	return &workitemtrackingprocess.Control{
		Id:             strPtr(systemControlTestControlID),
		Label:          strPtr(label),
		Visible:        boolPtr(false),
		ControlType:    strPtr("WorkItemClassificationControl"),
		ReadOnly:       boolPtr(false),
		Metadata:       strPtr(metadata),
		Watermark:      strPtr(watermark),
		Order:          intPtr(2),
		Height:         intPtr(40),
		Inherited:      boolPtr(true),
		Overridden:     boolPtr(true),
		IsContribution: boolPtr(true),
		Contribution: &workitemtrackingprocess.WitContribution{
			ContributionId:        strPtr("publisher.ext.control"),
			Height:                intPtr(120),
			Inputs:                &contributionInputs,
			ShowOnDeletedWorkItem: boolPtr(true),
		},
	}
}

func systemControlTestKey() map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"process_id":        tftypes.NewValue(tftypes.String, systemControlTestProcessID),
		"work_item_type_id": tftypes.NewValue(tftypes.String, systemControlTestWitRef),
		"control_id":        tftypes.NewValue(tftypes.String, systemControlTestControlID),
	}
}

// systemControlTestPlan is a plan with every computed attribute unknown.
func systemControlTestPlan(t *testing.T, objType tftypes.Object, configured map[string]tftypes.Value) tftypes.Value {
	t.Helper()
	unknown := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		unknown[name] = tftypes.NewValue(typ, tftypes.UnknownValue)
	}
	return rawObject(t, objType, merge(merge(unknown, systemControlTestKey()), configured))
}

func systemControlTestModel(t *testing.T, state tfsdk.State) systemControlResourceModel {
	t.Helper()
	var model systemControlResourceModel
	require.False(t, state.Get(context.Background(), &model).HasError())
	return model
}

func systemControlTestAssertFlattened(t *testing.T, model systemControlResourceModel, label, metadata, watermark string) {
	t.Helper()
	assert.Equal(t, systemControlTestControlID, model.ID.ValueString())
	assert.Equal(t, label, model.Label.ValueString())
	assert.Equal(t, metadata, model.Metadata.ValueString())
	assert.Equal(t, watermark, model.Watermark.ValueString())
	assert.False(t, model.Visible.ValueBool())
	assert.Equal(t, "WorkItemClassificationControl", model.ControlType.ValueString())
	assert.Equal(t, int64(2), model.Order.ValueInt64())
	assert.Equal(t, int64(40), model.Height.ValueInt64())
	assert.True(t, model.Inherited.ValueBool())
	assert.True(t, model.Overridden.ValueBool())
	assert.True(t, model.IsContribution.ValueBool())

	require.False(t, model.Contribution.IsNull())
	require.False(t, model.Contribution.IsUnknown())
	require.Len(t, model.Contribution.Elements(), 1)
	contribution := model.Contribution.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, "publisher.ext.control", contribution["contribution_id"].(types.String).ValueString())
	assert.Equal(t, int64(120), contribution["height"].(types.Int64).ValueInt64())
	assert.True(t, contribution["show_on_deleted_work_item"].(types.Bool).ValueBool())
	inputs := contribution["inputs"].(types.Map).Elements()
	assert.Equal(t, "value", inputs["Name"].(types.String).ValueString())
	assert.Equal(t, "3", inputs["Count"].(types.String).ValueString(), "a non-string input is kept, JSON-encoded")
}

// The service can return the pre-write control for a while after the PATCH, so
// Create builds state from the PATCH response and never issues a read.
func TestUnitSystemControl_CreateStateComesFromWriteResponse(t *testing.T) {
	mock := systemControlTestMock(t)
	mock.EXPECT().UpdateSystemControl(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.UpdateSystemControlArgs) (*workitemtrackingprocess.Control, error) {
			require.NotNil(t, args.Control)
			assert.Equal(t, "Custom area", *args.Control.Label)
			assert.Equal(t, "inner", *args.Control.Metadata)
			assert.Equal(t, "hint", *args.Control.Watermark)
			assert.False(t, *args.Control.Visible)
			return systemControlTestAPIControl("Custom area", "inner", "hint"), nil
		})
	// No GetSystemControls expectation: gomock fails the test on an unexpected read.
	r := systemControlTestResource(t, mock)
	schemaResp, objType := resourceSchemaType(t, r)

	plan := systemControlTestPlan(t, objType, map[string]tftypes.Value{
		"label":     tftypes.NewValue(tftypes.String, "Custom area"),
		"metadata":  tftypes.NewValue(tftypes.String, "inner"),
		"watermark": tftypes.NewValue(tftypes.String, "hint"),
		"visible":   tftypes.NewValue(tftypes.Bool, false),
	})
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: schemaResp.Schema, Raw: plan}}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	systemControlTestAssertFlattened(t, systemControlTestModel(t, resp.State), "Custom area", "inner", "hint")
}

func TestUnitSystemControl_CreateLeavesNoUnknownWhenResponseIsSparse(t *testing.T) {
	mock := systemControlTestMock(t)
	mock.EXPECT().UpdateSystemControl(gomock.Any(), gomock.Any()).Return(
		&workitemtrackingprocess.Control{Id: strPtr(systemControlTestControlID), Visible: boolPtr(true)}, nil)
	r := systemControlTestResource(t, mock)
	schemaResp, objType := resourceSchemaType(t, r)

	plan := systemControlTestPlan(t, objType, map[string]tftypes.Value{
		"visible": tftypes.NewValue(tftypes.Bool, true),
	})
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: schemaResp.Schema, Raw: plan}}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	model := systemControlTestModel(t, resp.State)
	assert.True(t, model.Order.IsNull())
	assert.True(t, model.Metadata.IsNull())
	assert.Empty(t, model.Contribution.Elements())
	assert.False(t, model.Contribution.IsNull())
}

func TestUnitSystemControl_CreateWriteErrorIsReported(t *testing.T) {
	mock := systemControlTestMock(t)
	mock.EXPECT().UpdateSystemControl(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	r := systemControlTestResource(t, mock)
	schemaResp, objType := resourceSchemaType(t, r)

	plan := systemControlTestPlan(t, objType, map[string]tftypes.Value{"visible": tftypes.NewValue(tftypes.Bool, true)})
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: schemaResp.Schema, Raw: plan}}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

// Update stores the PATCH response even when a read straight after would still
// show the old label.
func TestUnitSystemControl_UpdateStateComesFromWriteResponse(t *testing.T) {
	mock := systemControlTestMock(t)
	mock.EXPECT().UpdateSystemControl(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.UpdateSystemControlArgs) (*workitemtrackingprocess.Control, error) {
			assert.Equal(t, "New label", *args.Control.Label)
			assert.Equal(t, "new inner", *args.Control.Metadata)
			return systemControlTestAPIControl("New label", "new inner", "hint"), nil
		})
	r := systemControlTestResource(t, mock)
	schemaResp, objType := resourceSchemaType(t, r)

	prior := rawObject(t, objType, merge(systemControlTestKey(), map[string]tftypes.Value{
		"id":        tftypes.NewValue(tftypes.String, systemControlTestControlID),
		"label":     tftypes.NewValue(tftypes.String, "Old label"),
		"metadata":  tftypes.NewValue(tftypes.String, "old inner"),
		"watermark": tftypes.NewValue(tftypes.String, "hint"),
		"visible":   tftypes.NewValue(tftypes.Bool, false),
	}))
	plan := systemControlTestPlan(t, objType, map[string]tftypes.Value{
		"id":        tftypes.NewValue(tftypes.String, systemControlTestControlID),
		"label":     tftypes.NewValue(tftypes.String, "New label"),
		"metadata":  tftypes.NewValue(tftypes.String, "new inner"),
		"watermark": tftypes.NewValue(tftypes.String, "hint"),
		"visible":   tftypes.NewValue(tftypes.Bool, false),
	})
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: prior}}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: schemaResp.Schema, Raw: plan},
		State: tfsdk.State{Schema: schemaResp.Schema, Raw: prior},
	}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	systemControlTestAssertFlattened(t, systemControlTestModel(t, resp.State), "New label", "new inner", "hint")
}

func systemControlTestRead(t *testing.T, mock *azdosdkmocks.MockWorkitemtrackingprocessClient) *resource.ReadResponse {
	t.Helper()
	r := systemControlTestResource(t, mock)
	schemaResp, objType := resourceSchemaType(t, r)
	prior := rawObject(t, objType, merge(systemControlTestKey(), map[string]tftypes.Value{
		"id":      tftypes.NewValue(tftypes.String, systemControlTestControlID),
		"label":   tftypes.NewValue(tftypes.String, "Prior"),
		"visible": tftypes.NewValue(tftypes.Bool, true),
	}))
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: prior}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: schemaResp.Schema, Raw: prior}}, resp)
	return resp
}

func TestUnitSystemControl_ReadFlattensEveryAttribute(t *testing.T) {
	mock := systemControlTestMock(t)
	other := workitemtrackingprocess.Control{Id: strPtr("System.IterationPath")}
	mock.EXPECT().GetSystemControls(gomock.Any(), gomock.Any()).Return(
		&[]workitemtrackingprocess.Control{other, *systemControlTestAPIControl("Custom area", "inner", "hint")}, nil)

	resp := systemControlTestRead(t, mock)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	systemControlTestAssertFlattened(t, systemControlTestModel(t, resp.State), "Custom area", "inner", "hint")
}

func TestUnitSystemControl_ReadControlNotCustomisedRemovesResource(t *testing.T) {
	mock := systemControlTestMock(t)
	mock.EXPECT().GetSystemControls(gomock.Any(), gomock.Any()).Return(&[]workitemtrackingprocess.Control{}, nil)

	resp := systemControlTestRead(t, mock)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a reverted control is gone")
}

func TestUnitSystemControl_ReadNotFoundRemovesResource(t *testing.T) {
	mock := systemControlTestMock(t)
	mock.EXPECT().GetSystemControls(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())

	resp := systemControlTestRead(t, mock)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a 404 means deleted outside Terraform")
}

// Defect witprocess-096: a failed GetSystemControls used to drop the resource.
func TestUnitSystemControl_ReadOtherErrorIsReportedAndKeepsState(t *testing.T) {
	mock := systemControlTestMock(t)
	mock.EXPECT().GetSystemControls(gomock.Any(), gomock.Any()).Return(nil, errors.New("throttled"))

	resp := systemControlTestRead(t, mock)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "throttled")
	assert.False(t, resp.State.Raw.IsNull(), "a non-404 error must not drop the resource")
}
