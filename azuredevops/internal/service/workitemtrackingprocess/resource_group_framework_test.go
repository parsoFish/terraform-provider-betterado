//go:build all || workitemtrackingprocess

package workitemtrackingprocess

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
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
	groupTestWitRef = "Custom.WIT"
	groupTestPage   = "page-1"
	groupTestSect   = "section-1"
	groupTestID     = "group-1"
)

func groupTestResource(t *testing.T, mock *azdosdkmocks.MockWorkitemtrackingprocessClient) resource.Resource {
	t.Helper()
	r := NewGroupResource()
	var resp resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(),
		resource.ConfigureRequest{ProviderData: &client.AggregatedClient{WorkItemTrackingProcessClient: mock}}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	// Polling must not sleep in unit tests.
	prevInterval, prevTimeout := groupPollInterval, groupPollTimeout
	groupPollInterval, groupPollTimeout = 0, 5*time.Second
	t.Cleanup(func() { groupPollInterval, groupPollTimeout = prevInterval, prevTimeout })
	return r
}

// groupTestLayout wraps a group in the work item type layout the API returns.
func groupTestLayout(g workitemtrackingprocess.Group) *workitemtrackingprocess.ProcessWorkItemType {
	groups := []workitemtrackingprocess.Group{g}
	sections := []workitemtrackingprocess.Section{{Id: strPtr(groupTestSect), Groups: &groups}}
	pages := []workitemtrackingprocess.Page{{Id: strPtr(groupTestPage), Sections: &sections}}
	return &workitemtrackingprocess.ProcessWorkItemType{Layout: &workitemtrackingprocess.FormLayout{Pages: &pages}}
}

func groupTestEmptyLayout() *workitemtrackingprocess.ProcessWorkItemType {
	pages := []workitemtrackingprocess.Page{}
	return &workitemtrackingprocess.ProcessWorkItemType{Layout: &workitemtrackingprocess.FormLayout{Pages: &pages}}
}

func groupTestAPIGroup(label string, visible bool) workitemtrackingprocess.Group {
	return workitemtrackingprocess.Group{
		Id: strPtr(groupTestID), Label: strPtr(label), Visible: boolPtr(visible), Order: intPtr(1),
	}
}

// groupTestState is a fully known stored model.
func groupTestState() groupResourceModel {
	return groupResourceModel{
		ID:             types.StringValue(groupTestID),
		ProcessID:      types.StringValue(testProcessID),
		WorkItemTypeID: types.StringValue(groupTestWitRef),
		PageID:         types.StringValue(groupTestPage),
		SectionID:      types.StringValue(groupTestSect),
		Label:          types.StringValue("old"),
		Order:          types.Int64Value(1),
		Visible:        types.BoolValue(true),
		Height:         types.Int64Value(0),
		IsContribution: types.BoolValue(false),
		Inherited:      types.BoolValue(false),
		Overridden:     types.BoolValue(false),
		Contribution:   types.ListNull(groupContributionObjectType),
		Controls:       types.ListValueMust(groupControlObjectType, []attr.Value{}),
	}
}

// groupTestPlanModel is a planned model as the framework hands it to Create:
// server-set values unknown.
func groupTestPlanModel(label string) groupResourceModel {
	m := groupTestState()
	m.ID = types.StringUnknown()
	m.Label = types.StringValue(label)
	m.Order = types.Int64Unknown()
	m.Height = types.Int64Unknown()
	m.Inherited = types.BoolUnknown()
	m.Overridden = types.BoolUnknown()
	m.Controls = types.ListUnknown(groupControlObjectType)
	return m
}

func groupTestSchema(t *testing.T, r resource.Resource) (resource.SchemaResponse, tftypes.Object) {
	t.Helper()
	return resourceSchemaType(t, r)
}

func groupTestRawState(t *testing.T, r resource.Resource, m groupResourceModel) tfsdk.State {
	t.Helper()
	schemaResp, objType := groupTestSchema(t, r)
	st := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func groupTestRawPlan(t *testing.T, r resource.Resource, m groupResourceModel) tfsdk.Plan {
	t.Helper()
	schemaResp, objType := groupTestSchema(t, r)
	pl := tfsdk.Plan{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}
	require.False(t, pl.Set(context.Background(), &m).HasError())
	return pl
}

func groupTestStateModel(t *testing.T, st tfsdk.State) groupResourceModel {
	t.Helper()
	var m groupResourceModel
	require.False(t, st.Get(context.Background(), &m).HasError())
	return m
}

func groupTestRead(t *testing.T, r resource.Resource, prior groupResourceModel) *resource.ReadResponse {
	t.Helper()
	st := groupTestRawState(t, r, prior)
	resp := &resource.ReadResponse{State: st}
	r.Read(context.Background(), resource.ReadRequest{State: st}, resp)
	return resp
}

// ── Read ───────────────────────────────────────────────────────────────────────

func TestUnitGroupResource_ReadNotFoundRemovesResource(t *testing.T) {
	cases := map[string]func(*azdosdkmocks.MockWorkitemtrackingprocessClient){
		"work item type 404": func(m *azdosdkmocks.MockWorkitemtrackingprocessClient) {
			m.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
		},
		"group absent from layout": func(m *azdosdkmocks.MockWorkitemtrackingprocessClient) {
			m.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(groupTestEmptyLayout(), nil)
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
			setup(mock)
			r := groupTestResource(t, mock)

			resp := groupTestRead(t, r, groupTestState())
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.True(t, resp.State.Raw.IsNull(), "deleted outside Terraform must leave state")
		})
	}
}

// Any other read failure must be reported, never treated as "gone".
func TestUnitGroupResource_ReadOtherErrorIsReported(t *testing.T) {
	for name, err := range map[string]error{
		"plain error": errors.New("boom"),
		"throttled":   errors.New("429 too many requests"),
	} {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
			mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(nil, err)
			r := groupTestResource(t, mock)

			resp := groupTestRead(t, r, groupTestState())
			assert.True(t, resp.Diagnostics.HasError())
			assert.False(t, resp.State.Raw.IsNull(), "a non-404 error must not drop the resource")
		})
	}
}

func TestUnitGroupResource_ReadFlattensNewAttributes(t *testing.T) {
	inputs := map[string]interface{}{"Text": "a", "Count": float64(3), "On": true, "Nested": map[string]interface{}{"k": "v"}}
	g := groupTestAPIGroup("Grp", true)
	g.Height = intPtr(120)
	g.IsContribution = boolPtr(true)
	g.Inherited = boolPtr(true)
	g.Overridden = boolPtr(true)
	g.Contribution = &workitemtrackingprocess.WitContribution{
		ContributionId: strPtr("pub.ext.group"), Height: intPtr(80), Inputs: &inputs,
	}
	controls := []workitemtrackingprocess.Control{{
		Id: strPtr("System.Description"), Label: strPtr("Description"), Order: intPtr(0), Height: intPtr(200),
		Contribution: &workitemtrackingprocess.WitContribution{ContributionId: strPtr("pub.ext.control"), Inputs: &inputs},
	}}
	g.Controls = &controls

	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(groupTestLayout(g), nil)
	r := groupTestResource(t, mock)

	resp := groupTestRead(t, r, groupTestState())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := groupTestStateModel(t, resp.State)

	assert.Equal(t, int64(120), got.Height.ValueInt64())
	assert.True(t, got.IsContribution.ValueBool())
	assert.True(t, got.Inherited.ValueBool())
	assert.True(t, got.Overridden.ValueBool())

	var groupContribs []groupContributionModel
	require.False(t, got.Contribution.ElementsAs(context.Background(), &groupContribs, false).HasError())
	require.Len(t, groupContribs, 1)
	assert.Equal(t, "pub.ext.group", groupContribs[0].ContributionID.ValueString())
	assert.Equal(t, int64(80), groupContribs[0].Height.ValueInt64())

	// Non-string inputs are kept as their JSON text instead of being dropped.
	gotInputs := map[string]string{}
	for k, v := range groupContribs[0].Inputs.Elements() {
		gotInputs[k] = v.(types.String).ValueString()
	}
	assert.Equal(t, map[string]string{"Text": "a", "Count": "3", "On": "true", "Nested": `{"k":"v"}`}, gotInputs)

	var controlModels []groupControlModel
	require.False(t, got.Controls.ElementsAs(context.Background(), &controlModels, false).HasError())
	require.Len(t, controlModels, 1)
	assert.Equal(t, int64(200), controlModels[0].Height.ValueInt64())
}

func TestUnitGroupResource_ReadWithoutContributionIsNull(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(groupTestLayout(groupTestAPIGroup("Grp", true)), nil)
	r := groupTestResource(t, mock)

	resp := groupTestRead(t, r, groupTestState())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := groupTestStateModel(t, resp.State)
	assert.True(t, got.Contribution.IsNull(), "an unset contribution must match an omitted block")
	assert.False(t, got.IsContribution.ValueBool())
	assert.False(t, got.Inherited.ValueBool())
	assert.False(t, got.Overridden.ValueBool())
}

// ── Create ─────────────────────────────────────────────────────────────────────

func TestUnitGroupResource_CreateSendsContributionFieldsAndSurvivesStaleRead(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)

	var sent *workitemtrackingprocess.Group
	mock.EXPECT().AddGroup(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.AddGroupArgs) (*workitemtrackingprocess.Group, error) {
			sent = args.Group
			return &workitemtrackingprocess.Group{Id: strPtr(groupTestID)}, nil
		},
	)

	written := groupTestAPIGroup("fresh", true)
	written.IsContribution = boolPtr(true)
	written.Height = intPtr(90)
	written.Contribution = &workitemtrackingprocess.WitContribution{ContributionId: strPtr("pub.ext.group"), Height: intPtr(90)}
	gomock.InOrder(
		// not visible yet, then a read from before the write, then the settled layout
		mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(groupTestEmptyLayout(), nil),
		mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(groupTestLayout(groupTestAPIGroup("stale", true)), nil),
		mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(groupTestLayout(written), nil).MinTimes(2),
	)
	r := groupTestResource(t, mock)

	plan := groupTestPlanModel("fresh")
	plan.IsContribution = types.BoolValue(true)
	plan.Height = types.Int64Value(90)
	contribObj := types.ObjectValueMust(groupContributionAttrTypes, map[string]attr.Value{
		"contribution_id":           types.StringValue("pub.ext.group"),
		"height":                    types.Int64Unknown(),
		"inputs":                    types.MapNull(types.StringType),
		"show_on_deleted_work_item": types.BoolValue(false),
	})
	plan.Contribution = types.ListValueMust(groupContributionObjectType, []attr.Value{contribObj})

	schemaResp, objType := groupTestSchema(t, r)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: groupTestRawPlan(t, r, plan)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent)
	require.NotNil(t, sent.IsContribution)
	assert.True(t, *sent.IsContribution)
	require.NotNil(t, sent.Height)
	assert.Equal(t, 90, *sent.Height)
	require.NotNil(t, sent.Contribution)
	assert.Equal(t, "pub.ext.group", *sent.Contribution.ContributionId)

	got := groupTestStateModel(t, resp.State)
	assert.Equal(t, "fresh", got.Label.ValueString(), "state must reflect the write, not the stale read")
	assert.Equal(t, groupTestID, got.ID.ValueString())
	assert.Equal(t, int64(90), got.Height.ValueInt64())
}

func TestUnitGroupResource_CreateSendsControlHeight(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)

	var sent *workitemtrackingprocess.Group
	mock.EXPECT().AddGroup(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.AddGroupArgs) (*workitemtrackingprocess.Group, error) {
			sent = args.Group
			return &workitemtrackingprocess.Group{Id: strPtr(groupTestID)}, nil
		},
	)
	written := groupTestAPIGroup("g", true)
	written.Controls = &[]workitemtrackingprocess.Control{{Id: strPtr("System.Description"), Order: intPtr(0), Height: intPtr(150)}}
	mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(groupTestLayout(written), nil).MinTimes(1)
	r := groupTestResource(t, mock)

	plan := groupTestPlanModel("g")
	plan.Controls = types.ListValueMust(groupControlObjectType, []attr.Value{
		groupTestControlObject("System.Description", types.Int64Value(150)),
	})

	schemaResp, objType := groupTestSchema(t, r)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: groupTestRawPlan(t, r, plan)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent.Controls)
	require.Len(t, *sent.Controls, 1)
	require.NotNil(t, (*sent.Controls)[0].Height)
	assert.Equal(t, 150, *(*sent.Controls)[0].Height)
}

func TestUnitGroupResource_CreateTimesOutWhenNeverVisible(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().AddGroup(gomock.Any(), gomock.Any()).Return(&workitemtrackingprocess.Group{Id: strPtr(groupTestID)}, nil)
	mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(groupTestEmptyLayout(), nil).AnyTimes()
	r := groupTestResource(t, mock)
	groupPollTimeout = 50 * time.Millisecond

	schemaResp, objType := groupTestSchema(t, r)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: groupTestRawPlan(t, r, groupTestPlanModel("g"))}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
}

// groupTestConfigControl is a control as written in configuration: only the id
// (and optionally a height) set, every computed field null.
func groupTestConfigControl(id string, height types.Int64) attr.Value {
	return types.ObjectValueMust(groupControlAttrTypes, map[string]attr.Value{
		"id":              types.StringValue(id),
		"label":           types.StringNull(),
		"control_type":    types.StringNull(),
		"visible":         types.BoolNull(),
		"read_only":       types.BoolNull(),
		"order":           types.Int64Null(),
		"height":          height,
		"metadata":        types.StringNull(),
		"watermark":       types.StringNull(),
		"inherited":       types.BoolNull(),
		"overridden":      types.BoolNull(),
		"is_contribution": types.BoolNull(),
		"contribution":    types.ListNull(groupContributionObjectType),
	})
}

func groupTestControlObject(id string, height types.Int64) attr.Value {
	return types.ObjectValueMust(groupControlAttrTypes, map[string]attr.Value{
		"id":              types.StringValue(id),
		"label":           types.StringUnknown(),
		"control_type":    types.StringUnknown(),
		"visible":         types.BoolValue(true),
		"read_only":       types.BoolValue(false),
		"order":           types.Int64Unknown(),
		"height":          height,
		"metadata":        types.StringUnknown(),
		"watermark":       types.StringUnknown(),
		"inherited":       types.BoolUnknown(),
		"overridden":      types.BoolUnknown(),
		"is_contribution": types.BoolValue(false),
		"contribution":    types.ListNull(groupContributionObjectType),
	})
}

// ── Update ─────────────────────────────────────────────────────────────────────

func TestUnitGroupResource_UpdateSendsFieldsAndSurvivesStaleRead(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)

	var sent *workitemtrackingprocess.Group
	mock.EXPECT().UpdateGroup(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.UpdateGroupArgs) (*workitemtrackingprocess.Group, error) {
			sent = args.Group
			return &workitemtrackingprocess.Group{}, nil
		},
	)
	updated := groupTestAPIGroup("new", false)
	updated.Height = intPtr(70)
	gomock.InOrder(
		mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(groupTestLayout(groupTestAPIGroup("old", true)), nil),
		mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(groupTestLayout(updated), nil).MinTimes(2),
	)
	r := groupTestResource(t, mock)

	plan := groupTestState()
	plan.Label = types.StringValue("new")
	plan.Visible = types.BoolValue(false)
	plan.Height = types.Int64Value(70)
	plan.Order = types.Int64Unknown()
	plan.Inherited = types.BoolUnknown()
	plan.Overridden = types.BoolUnknown()
	plan.Controls = types.ListUnknown(groupControlObjectType)

	state := groupTestRawState(t, r, groupTestState())
	resp := &resource.UpdateResponse{State: state}
	r.Update(context.Background(), resource.UpdateRequest{Plan: groupTestRawPlan(t, r, plan), State: state}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent)
	assert.Equal(t, "new", *sent.Label)
	assert.False(t, *sent.Visible)
	require.NotNil(t, sent.Height)
	assert.Equal(t, 70, *sent.Height)
	assert.Nil(t, sent.Controls, "the update endpoint carries no controls")

	got := groupTestStateModel(t, resp.State)
	assert.Equal(t, "new", got.Label.ValueString(), "state must reflect the write, not the stale read")
	assert.False(t, got.Visible.ValueBool())
	assert.False(t, got.Controls.IsUnknown(), "controls must be known after apply")
}

func TestUnitGroupResource_UpdateReadFailureIsReported(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	mock.EXPECT().UpdateGroup(gomock.Any(), gomock.Any()).Return(&workitemtrackingprocess.Group{}, nil)
	mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(nil, errors.New("throttled"))
	r := groupTestResource(t, mock)

	plan := groupTestState()
	plan.Label = types.StringValue("new")
	state := groupTestRawState(t, r, groupTestState())
	resp := &resource.UpdateResponse{State: state}
	r.Update(context.Background(), resource.UpdateRequest{Plan: groupTestRawPlan(t, r, plan), State: state}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "throttled")
}

// ── control list plan modifier ─────────────────────────────────────────────────

func groupTestControls(objs ...attr.Value) types.List {
	return types.ListValueMust(groupControlObjectType, objs)
}

// groupTestStoredControl is a control as read back from the service.
func groupTestStoredControl(id string, height int64) types.Object {
	return types.ObjectValueMust(groupControlAttrTypes, map[string]attr.Value{
		"id":              types.StringValue(id),
		"label":           types.StringValue(id),
		"control_type":    types.StringValue("FieldControl"),
		"visible":         types.BoolValue(true),
		"read_only":       types.BoolValue(false),
		"order":           types.Int64Value(0),
		"height":          types.Int64Value(height),
		"metadata":        types.StringValue(""),
		"watermark":       types.StringValue(""),
		"inherited":       types.BoolValue(false),
		"overridden":      types.BoolValue(false),
		"is_contribution": types.BoolValue(false),
		"contribution":    types.ListValueMust(groupContributionObjectType, []attr.Value{}),
	})
}

func groupTestRunControlsModifier(t *testing.T, plan, cfg, state types.List) bool {
	t.Helper()
	r := NewGroupResource()
	schemaResp, objType := groupTestSchema(t, r)
	existing := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}
	st := groupTestState()
	st.Controls = state
	require.False(t, existing.Set(context.Background(), &st).HasError())
	pl := groupTestRawPlan(t, r, groupTestState())

	req := planmodifier.ListRequest{
		Path: path.Root("control"), PlanValue: plan, ConfigValue: cfg, StateValue: state,
		State: existing, Plan: pl,
	}
	resp := &planmodifier.ListResponse{PlanValue: plan}
	groupControlsRequireReplace{}.PlanModifyList(context.Background(), req, resp)
	return resp.RequiresReplace
}

func TestUnitGroupControlsRequireReplace(t *testing.T) {
	stored := groupTestControls(groupTestStoredControl("System.Title", 0))
	unknownList := types.ListUnknown(groupControlObjectType)

	t.Run("computed list left unplanned does not replace", func(t *testing.T) {
		assert.False(t, groupTestRunControlsModifier(t, unknownList, types.ListNull(groupControlObjectType), stored))
	})
	t.Run("identical list with computed fields unknown does not replace", func(t *testing.T) {
		plan := groupTestControls(groupTestControlObject("System.Title", types.Int64Unknown()))
		cfg := groupTestControls(groupTestConfigControl("System.Title", types.Int64Null()))
		assert.False(t, groupTestRunControlsModifier(t, plan, cfg, stored))
	})
	t.Run("changed control id replaces", func(t *testing.T) {
		plan := groupTestControls(groupTestControlObject("System.Description", types.Int64Unknown()))
		cfg := groupTestControls(groupTestConfigControl("System.Description", types.Int64Null()))
		assert.True(t, groupTestRunControlsModifier(t, plan, cfg, stored))
	})
	t.Run("changed height replaces", func(t *testing.T) {
		plan := groupTestControls(groupTestControlObject("System.Title", types.Int64Value(300)))
		cfg := groupTestControls(groupTestConfigControl("System.Title", types.Int64Value(300)))
		assert.True(t, groupTestRunControlsModifier(t, plan, cfg, stored))
	})
	t.Run("added control replaces", func(t *testing.T) {
		plan := groupTestControls(
			groupTestControlObject("System.Title", types.Int64Unknown()),
			groupTestControlObject("System.Description", types.Int64Unknown()),
		)
		cfg := groupTestControls(groupTestConfigControl("System.Title", types.Int64Null()), groupTestConfigControl("System.Description", types.Int64Null()))
		assert.True(t, groupTestRunControlsModifier(t, plan, cfg, stored))
	})
	t.Run("removed control replaces", func(t *testing.T) {
		two := groupTestControls(groupTestStoredControl("System.Title", 0), groupTestStoredControl("System.Description", 0))
		plan := groupTestControls(groupTestControlObject("System.Title", types.Int64Unknown()))
		cfg := groupTestControls(groupTestConfigControl("System.Title", types.Int64Null()))
		assert.True(t, groupTestRunControlsModifier(t, plan, cfg, two))
	})
	t.Run("unknown configuration replaces", func(t *testing.T) {
		assert.True(t, groupTestRunControlsModifier(t, unknownList, unknownList, stored))
	})
	t.Run("create never replaces", func(t *testing.T) {
		r := NewGroupResource()
		schemaResp, objType := groupTestSchema(t, r)
		req := planmodifier.ListRequest{
			PlanValue: groupTestControls(groupTestControlObject("System.Title", types.Int64Unknown())),
			State:     tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)},
			Plan:      groupTestRawPlan(t, r, groupTestState()),
		}
		resp := &planmodifier.ListResponse{}
		groupControlsRequireReplace{}.PlanModifyList(context.Background(), req, resp)
		assert.False(t, resp.RequiresReplace)
	})
}

func TestUnitGroupResource_SchemaExposesNewAttributes(t *testing.T) {
	r := NewGroupResource()
	schemaResp, _ := groupTestSchema(t, r)
	for _, name := range []string{"contribution", "height", "is_contribution", "inherited", "overridden"} {
		_, ok := schemaResp.Schema.Attributes[name]
		assert.True(t, ok, "group attribute %q", name)
	}
	assert.True(t, schemaResp.Schema.Attributes["inherited"].IsComputed())
	assert.True(t, schemaResp.Schema.Attributes["overridden"].IsComputed())
	assert.False(t, schemaResp.Schema.Attributes["inherited"].IsOptional())
}
