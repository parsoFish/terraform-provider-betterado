//go:build all || workitemtrackingprocess

package workitemtrackingprocess

import (
	"context"
	"errors"
	"testing"
	"time"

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
	inheritedControlTestProcessID = "11111111-2222-3333-4444-555555555555"
	inheritedControlTestWit       = "Custom.Wit"
	inheritedControlTestGroup     = "group-1"
	inheritedControlTestControl   = "System.Title"
)

func newInheritedControlTestResource(t *testing.T, mock *azdosdkmocks.MockWorkitemtrackingprocessClient) resource.Resource {
	t.Helper()
	r := NewInheritedControlResource()
	var resp resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(),
		resource.ConfigureRequest{ProviderData: &client.AggregatedClient{WorkItemTrackingProcessClient: mock}}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	prevTimeout, prevInterval := inheritedControlSettleTimeout, inheritedControlSettleInterval
	inheritedControlSettleTimeout, inheritedControlSettleInterval = 2*time.Second, 0
	t.Cleanup(func() { inheritedControlSettleTimeout, inheritedControlSettleInterval = prevTimeout, prevInterval })
	return r
}

// inheritedControlLayout wraps one control in a work item type layout.
func inheritedControlLayout(controls ...workitemtrackingprocess.Control) *workitemtrackingprocess.ProcessWorkItemType {
	return &workitemtrackingprocess.ProcessWorkItemType{
		Layout: &workitemtrackingprocess.FormLayout{Pages: &[]workitemtrackingprocess.Page{{
			Sections: &[]workitemtrackingprocess.Section{{
				Groups: &[]workitemtrackingprocess.Group{{
					Id:       strPtr(inheritedControlTestGroup),
					Controls: &controls,
				}},
			}},
		}}},
	}
}

func inheritedControlFixture(label string, overridden bool) workitemtrackingprocess.Control {
	return workitemtrackingprocess.Control{
		Id:             strPtr(inheritedControlTestControl),
		Label:          strPtr(label),
		Visible:        boolPtr(true),
		ReadOnly:       boolPtr(false),
		Order:          intPtr(1),
		Metadata:       strPtr("meta"),
		Watermark:      strPtr("mark"),
		ControlType:    strPtr("FieldControl"),
		Inherited:      boolPtr(true),
		Overridden:     boolPtr(overridden),
		IsContribution: boolPtr(false),
		Height:         intPtr(7),
	}
}

func inheritedControlHidden(c workitemtrackingprocess.Control) workitemtrackingprocess.Control {
	c.Visible = boolPtr(false)
	return c
}

func inheritedControlKeyValues() map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"id":                tftypes.NewValue(tftypes.String, inheritedControlTestControl),
		"process_id":        tftypes.NewValue(tftypes.String, inheritedControlTestProcessID),
		"work_item_type_id": tftypes.NewValue(tftypes.String, inheritedControlTestWit),
		"group_id":          tftypes.NewValue(tftypes.String, inheritedControlTestGroup),
		"control_id":        tftypes.NewValue(tftypes.String, inheritedControlTestControl),
	}
}

func inheritedControlUnknownComputed(t *testing.T, objType tftypes.Object, names ...string) map[string]tftypes.Value {
	t.Helper()
	out := map[string]tftypes.Value{}
	for _, n := range names {
		typ, ok := objType.AttributeTypes[n]
		require.True(t, ok, "schema has no attribute %q", n)
		out[n] = tftypes.NewValue(typ, tftypes.UnknownValue)
	}
	return out
}

var inheritedControlServiceAttrs = []string{
	"label", "visible", "control_type",
	"inherited", "overridden", "is_contribution", "height", "contribution",
}

func readInheritedControl(t *testing.T, r resource.Resource) *resource.ReadResponse {
	t.Helper()
	schemaResp, objType := resourceSchemaType(t, r)
	prior := rawObject(t, objType, inheritedControlKeyValues())
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: prior}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: schemaResp.Schema, Raw: prior}}, resp)
	return resp
}

func TestUnitInheritedControl_SchemaShape(t *testing.T) {
	schemaResp, _ := resourceSchemaType(t, NewInheritedControlResource())
	attrs := schemaResp.Schema.Attributes
	for _, name := range []string{"label", "visible"} {
		a, ok := attrs[name]
		require.True(t, ok, "%s must exist", name)
		assert.True(t, a.IsOptional() && a.IsComputed(), "%s must be Optional+Computed", name)
	}
	// The service does not persist these for an inherited control (see
	// expandInheritedControl), so they must not be offered.
	for _, name := range []string{"order", "read_only", "metadata", "watermark"} {
		_, ok := attrs[name]
		assert.False(t, ok, "%s is not persisted by the service for an inherited control", name)
	}
	for _, name := range []string{"control_type", "inherited", "overridden", "is_contribution", "height", "contribution"} {
		a, ok := attrs[name]
		require.True(t, ok, "%s must exist", name)
		assert.True(t, a.IsComputed() && !a.IsOptional() && !a.IsRequired(), "%s must be Computed only", name)
	}
}

func TestUnitInheritedControl_ReadFlattensEveryAttribute(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	c := inheritedControlFixture("Title", true)
	c.IsContribution = boolPtr(true)
	c.Contribution = &workitemtrackingprocess.WitContribution{
		ContributionId:        strPtr("pub.ext.contrib"),
		Height:                intPtr(3),
		ShowOnDeletedWorkItem: boolPtr(true),
		Inputs:                &map[string]interface{}{"k": "v"},
	}
	mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(inheritedControlLayout(c), nil)
	r := newInheritedControlTestResource(t, mock)

	resp := readInheritedControl(t, r)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model inheritedControlResourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "Title", model.Label.ValueString())
	assert.True(t, model.Visible.ValueBool())
	assert.Equal(t, "FieldControl", model.ControlType.ValueString())
	assert.True(t, model.Inherited.ValueBool())
	assert.True(t, model.Overridden.ValueBool())
	assert.True(t, model.IsContribution.ValueBool())
	assert.Equal(t, int64(7), model.Height.ValueInt64())

	require.Len(t, model.Contribution.Elements(), 1)
	contribObj, ok := model.Contribution.Elements()[0].(types.Object)
	require.True(t, ok)
	contrib := contribObj.Attributes()
	assert.Equal(t, `"pub.ext.contrib"`, contrib["contribution_id"].String())
	assert.Equal(t, `{"k":"v"}`, contrib["inputs"].String())
}

func TestUnitInheritedControl_ReadFieldsMissingFromServiceAreNullNotUnknown(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(
		inheritedControlLayout(workitemtrackingprocess.Control{Id: strPtr(inheritedControlTestControl)}), nil,
	)
	r := newInheritedControlTestResource(t, mock)

	resp := readInheritedControl(t, r)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model inheritedControlResourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.True(t, model.Label.IsNull())
	assert.True(t, model.Height.IsNull())
	assert.True(t, model.ControlType.IsNull())
	assert.False(t, model.Contribution.IsNull(), "no contribution is an empty list")
	assert.Empty(t, model.Contribution.Elements())
}

func TestUnitInheritedControl_ReadNotFoundRemovesResource(t *testing.T) {
	cases := map[string]func(*azdosdkmocks.MockWorkitemtrackingprocessClient){
		"work item type 404": func(m *azdosdkmocks.MockWorkitemtrackingprocessClient) {
			m.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
		},
		"group gone from layout": func(m *azdosdkmocks.MockWorkitemtrackingprocessClient) {
			m.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(
				&workitemtrackingprocess.ProcessWorkItemType{Layout: &workitemtrackingprocess.FormLayout{}}, nil,
			)
		},
		"control gone from group": func(m *azdosdkmocks.MockWorkitemtrackingprocessClient) {
			m.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(inheritedControlLayout(), nil)
		},
	}
	for name, arrange := range cases {
		t.Run(name, func(t *testing.T) {
			mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(gomock.NewController(t))
			arrange(mock)
			resp := readInheritedControl(t, newInheritedControlTestResource(t, mock))
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.True(t, resp.State.Raw.IsNull(), "deleted outside Terraform removes the resource")
		})
	}
}

func TestUnitInheritedControl_ReadOtherErrorIsReportedAndKeepsState(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(gomock.NewController(t))
	mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(nil, errors.New("throttled"))
	resp := readInheritedControl(t, newInheritedControlTestResource(t, mock))
	assert.True(t, resp.Diagnostics.HasError(), "a non-404 error must be returned as a diagnostic")
	assert.False(t, resp.State.Raw.IsNull(), "a non-404 error must not drop the resource from state")
}

func inheritedControlPlan(t *testing.T, objType tftypes.Object, set map[string]tftypes.Value) tftypes.Value {
	t.Helper()
	vals := inheritedControlKeyValues()
	for k, v := range inheritedControlUnknownComputed(t, objType, inheritedControlServiceAttrs...) {
		vals[k] = v
	}
	for k, v := range set {
		vals[k] = v
	}
	return rawObject(t, objType, vals)
}

// The PATCH response is only an echo of the request body, and the layout read
// straight after it can still show the old control. Create must keep reading
// until the layout reflects the write and store that read, never the stale one.
func TestUnitInheritedControl_CreateSurvivesStaleRead(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)

	gomock.InOrder(
		// the inherited check, before the write
		mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(
			inheritedControlLayout(inheritedControlFixture("Title", false)), nil,
		),
		// stale read right after the write
		mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(
			inheritedControlLayout(inheritedControlFixture("Title", false)), nil,
		),
		// settled read
		mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(
			inheritedControlLayout(inheritedControlHidden(inheritedControlFixture("New label", true))), nil,
		),
	)
	echo := workitemtrackingprocess.Control{Id: strPtr(inheritedControlTestControl), Label: strPtr("New label"), Visible: boolPtr(false)}
	mock.EXPECT().UpdateControl(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.UpdateControlArgs) (*workitemtrackingprocess.Control, error) {
			require.NotNil(t, args.Control)
			assert.Equal(t, "New label", *args.Control.Label)
			require.NotNil(t, args.Control.Visible)
			assert.False(t, *args.Control.Visible)
			assert.Nil(t, args.Control.ReadOnly)
			assert.Nil(t, args.Control.Order)
			return &echo, nil
		},
	)
	r := newInheritedControlTestResource(t, mock)
	schemaResp, objType := resourceSchemaType(t, r)

	plan := inheritedControlPlan(t, objType, map[string]tftypes.Value{
		"id":      tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"label":   tftypes.NewValue(tftypes.String, "New label"),
		"visible": tftypes.NewValue(tftypes.Bool, false),
	})
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: schemaResp.Schema, Raw: plan}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model inheritedControlResourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "New label", model.Label.ValueString())
	assert.True(t, model.Overridden.ValueBool(), "overridden comes from the settled read")
	assert.Equal(t, inheritedControlTestControl, model.ID.ValueString())
	assert.False(t, model.Height.IsUnknown())
	assert.False(t, model.Contribution.IsUnknown())
}

// Update polls the layout until the read reflects the plan; the stale first
// read must not be stored. Attributes the plan leaves unknown are not sent.
func TestUnitInheritedControl_UpdatePollsPastStaleRead(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().UpdateControl(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.UpdateControlArgs) (*workitemtrackingprocess.Control, error) {
			assert.Equal(t, "Renamed", *args.Control.Label)
			assert.Nil(t, args.Control.Visible, "an unknown (unset) attribute is not sent")
			return &workitemtrackingprocess.Control{Id: strPtr(inheritedControlTestControl)}, nil
		},
	)
	gomock.InOrder(
		mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(
			inheritedControlLayout(inheritedControlFixture("Old", false)), nil,
		),
		mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(
			inheritedControlLayout(inheritedControlFixture("Renamed", true)), nil,
		),
	)
	r := newInheritedControlTestResource(t, mock)
	schemaResp, objType := resourceSchemaType(t, r)

	state := rawObject(t, objType, inheritedControlKeyValues())
	plan := inheritedControlPlan(t, objType, map[string]tftypes.Value{
		"label": tftypes.NewValue(tftypes.String, "Renamed"),
	})
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: state}}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: schemaResp.Schema, Raw: plan},
		State: tfsdk.State{Schema: schemaResp.Schema, Raw: state},
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model inheritedControlResourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "Renamed", model.Label.ValueString())
}

func TestUnitInheritedControl_UpdateTimesOutClearlyWhenTheReadNeverReflectsTheWrite(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().UpdateControl(gomock.Any(), gomock.Any()).Return(nil, nil)
	mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(
		inheritedControlLayout(inheritedControlFixture("Old", false)), nil,
	).AnyTimes()
	r := newInheritedControlTestResource(t, mock)
	inheritedControlSettleTimeout = 50 * time.Millisecond
	inheritedControlSettleInterval = 10 * time.Millisecond
	schemaResp, objType := resourceSchemaType(t, r)

	state := rawObject(t, objType, inheritedControlKeyValues())
	plan := inheritedControlPlan(t, objType, map[string]tftypes.Value{
		"label": tftypes.NewValue(tftypes.String, "Renamed"),
	})
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: state}}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: schemaResp.Schema, Raw: plan},
		State: tfsdk.State{Schema: schemaResp.Schema, Raw: state},
	}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
}
