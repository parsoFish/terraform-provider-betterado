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
	controlTestWit     = "Custom.Bug"
	controlTestGroupID = "group-1"
	controlTestID      = "System.Description"
)

func controlTestResource(t *testing.T, mock *azdosdkmocks.MockWorkitemtrackingprocessClient) resource.Resource {
	t.Helper()
	r := NewControlResource()
	var resp resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(),
		resource.ConfigureRequest{ProviderData: &client.AggregatedClient{WorkItemTrackingProcessClient: mock}}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	return r
}

// controlTestLayout wraps one control in a layout (page > section > group).
func controlTestLayout(c workitemtrackingprocess.Control) *workitemtrackingprocess.FormLayout {
	groupID := controlTestGroupID
	controls := []workitemtrackingprocess.Control{c}
	groups := []workitemtrackingprocess.Group{{Id: &groupID, Controls: &controls}}
	sections := []workitemtrackingprocess.Section{{Groups: &groups}}
	pages := []workitemtrackingprocess.Page{{Sections: &sections}}
	return &workitemtrackingprocess.FormLayout{Pages: &pages}
}

func controlTestWorkItemType(c workitemtrackingprocess.Control) *workitemtrackingprocess.ProcessWorkItemType {
	return &workitemtrackingprocess.ProcessWorkItemType{Layout: controlTestLayout(c)}
}

func controlTestIdentity() map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"id":                            tftypes.NewValue(tftypes.String, controlTestID),
		"process_id":                    tftypes.NewValue(tftypes.String, testProcessID),
		"work_item_type_reference_name": tftypes.NewValue(tftypes.String, controlTestWit),
		"group_id":                      tftypes.NewValue(tftypes.String, controlTestGroupID),
		"control_id":                    tftypes.NewValue(tftypes.String, controlTestID),
	}
}

func controlTestRead(t *testing.T, r resource.Resource) *resource.ReadResponse {
	t.Helper()
	schemaResp, objType := resourceSchemaType(t, r)
	prior := rawObject(t, objType, controlTestIdentity())
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: prior}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: schemaResp.Schema, Raw: prior}}, resp)
	return resp
}

func TestUnitControlResource_ReadRemovesOnlyOnNotFound(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(gomock.NewController(t))
	mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
	resp := controlTestRead(t, controlTestResource(t, mock))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a 404 means deleted outside Terraform: the resource leaves the state")
}

func TestUnitControlResource_ReadKeepsStateOnOtherErrors(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(gomock.NewController(t))
	mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp := controlTestRead(t, controlTestResource(t, mock))
	require.True(t, resp.Diagnostics.HasError(), "a non-404 error must surface as a diagnostic")
	assert.Equal(t, "Read error", resp.Diagnostics.Errors()[0].Summary())
	assert.False(t, resp.State.Raw.IsNull(), "a transient error must not drop the resource from state")
}

func TestUnitControlResource_ReadFlattensHeightAndNonStringInputs(t *testing.T) {
	inputs := map[string]interface{}{
		"FieldName": "System.Tags",
		"IsNumeric": true,
		"Limit":     float64(5),
		"Ratio":     1.5,
		"Nested":    map[string]interface{}{"a": "b"},
	}
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(gomock.NewController(t))
	mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(controlTestWorkItemType(workitemtrackingprocess.Control{
		Id: strPtr(controlTestID), Height: intPtr(120), Visible: boolPtr(true), IsContribution: boolPtr(true),
		Contribution: &workitemtrackingprocess.WitContribution{
			ContributionId: strPtr("pub.ext.control"), Height: intPtr(50), Inputs: &inputs,
		},
	}), nil)
	resp := controlTestRead(t, controlTestResource(t, mock))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model controlResourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.EqualValues(t, 120, model.Height.ValueInt64())

	var contribs []controlContributionModel
	require.False(t, model.Contribution.ElementsAs(context.Background(), &contribs, false).HasError())
	require.Len(t, contribs, 1)
	got := map[string]string{}
	for k, v := range contribs[0].Inputs.Elements() {
		got[k] = v.String()
	}
	assert.Equal(t, map[string]string{
		"FieldName": `"System.Tags"`,
		"IsNumeric": `"true"`,
		"Limit":     `"5"`,
		"Ratio":     `"1.5"`,
		"Nested":    `"{\"a\":\"b\"}"`,
	}, got, "no contribution input is dropped, whatever its JSON type")
}

func TestUnitControlResource_ReadLeavesNoUnknownWhenServiceOmitsProperties(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(gomock.NewController(t))
	mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(
		controlTestWorkItemType(workitemtrackingprocess.Control{Id: strPtr(controlTestID), Label: strPtr("Title")}), nil,
	)
	resp := controlTestRead(t, controlTestResource(t, mock))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model controlResourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	for name, v := range map[string]interface {
		IsNull() bool
		IsUnknown() bool
	}{
		"metadata": model.Metadata, "watermark": model.Watermark, "inherited": model.Inherited,
		"overridden": model.Overridden, "height": model.Height, "order": model.Order, "control_type": model.ControlType,
	} {
		assert.False(t, v.IsNull() || v.IsUnknown(), "%s must be a known value after read", name)
	}
	assert.EqualValues(t, 0, model.Height.ValueInt64())
	assert.False(t, model.Inherited.ValueBool())
}

func TestUnitControlResource_UpdateWaitsForTheLayoutToShowTheWrite(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(gomock.NewController(t))
	r := controlTestResource(t, mock)
	schemaResp, objType := resourceSchemaType(t, r)

	stale := controlTestWorkItemType(workitemtrackingprocess.Control{
		Id: strPtr(controlTestID), Label: strPtr("old"), Visible: boolPtr(true), ReadOnly: boolPtr(false), Height: intPtr(0),
	})
	fresh := controlTestWorkItemType(workitemtrackingprocess.Control{
		Id: strPtr(controlTestID), Label: strPtr("new"), Visible: boolPtr(true), ReadOnly: boolPtr(false), Height: intPtr(200),
	})
	mock.EXPECT().UpdateControl(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.UpdateControlArgs) (*workitemtrackingprocess.Control, error) {
			require.NotNil(t, args.Control.Height, "a configured height is sent")
			assert.Equal(t, 200, *args.Control.Height)
			return &workitemtrackingprocess.Control{Id: strPtr(controlTestID)}, nil
		},
	)
	gomock.InOrder(
		mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(stale, nil),
		mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(fresh, nil),
	)

	state := rawObject(t, objType, controlTestIdentity())
	plan := rawObject(t, objType, merge(controlTestIdentity(), map[string]tftypes.Value{
		"label":           tftypes.NewValue(tftypes.String, "new"),
		"visible":         tftypes.NewValue(tftypes.Bool, true),
		"read_only":       tftypes.NewValue(tftypes.Bool, false),
		"height":          tftypes.NewValue(tftypes.Number, 200),
		"is_contribution": tftypes.NewValue(tftypes.Bool, false),
	}))
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: state}}
	r.Update(context.Background(), resource.UpdateRequest{
		State: tfsdk.State{Schema: schemaResp.Schema, Raw: state},
		Plan:  tfsdk.Plan{Schema: schemaResp.Schema, Raw: plan},
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model controlResourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "new", model.Label.ValueString(), "state is built from the read that shows the write, not the stale one")
	assert.EqualValues(t, 200, model.Height.ValueInt64())
}

func TestUnitControlInputString(t *testing.T) {
	cases := map[string]struct {
		in   interface{}
		want string
	}{
		"string":  {"a;b", "a;b"},
		"true":    {true, "true"},
		"false":   {false, "false"},
		"integer": {float64(42), "42"},
		"decimal": {2.25, "2.25"},
		"null":    {nil, ""},
		"array":   {[]interface{}{"x", float64(1)}, `["x",1]`},
		"object":  {map[string]interface{}{"k": true}, `{"k":true}`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := controlInputString(tc.in)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}
