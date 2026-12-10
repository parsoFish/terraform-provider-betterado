//go:build all || workitemtrackingprocess

package workitemtrackingprocess

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	testWitProcessID = "adcc42ab-9882-485e-a3ed-7678f01f66bc"
	testWitRefName   = "Custom.Widget"
)

func sPtr(s string) *string { return &s }
func bPtr(b bool) *bool     { return &b }
func iPtr(i int) *int       { return &i }

// layoutWorkItemType is what the service returns for expand=layout.
func layoutWorkItemType() *workitemtrackingprocess.ProcessWorkItemType {
	custom := workitemtrackingprocess.CustomizationTypeValues.Custom
	pageType := workitemtrackingprocess.PageTypeValues.Custom
	return &workitemtrackingprocess.ProcessWorkItemType{
		ReferenceName: sPtr(testWitRefName),
		Name:          sPtr("Widget"),
		Customization: &custom,
		Url:           sPtr("https://example.invalid/wit"),
		Layout: &workitemtrackingprocess.FormLayout{
			Extensions: &[]workitemtrackingprocess.Extension{{Id: sPtr("ext.one")}},
			SystemControls: &[]workitemtrackingprocess.Control{
				{Id: sPtr("System.Title"), Label: sPtr(""), ControlType: sPtr("FieldControl"), Watermark: sPtr("Enter title"), Visible: bPtr(true), ReadOnly: bPtr(false), IsContribution: bPtr(false)},
			},
			Pages: &[]workitemtrackingprocess.Page{{
				Id: sPtr("page1"), Label: sPtr("Details"), PageType: &pageType, Order: iPtr(2), Visible: bPtr(true),
				Locked: bPtr(true), Inherited: bPtr(true), Overridden: bPtr(false), IsContribution: bPtr(false),
				Sections: &[]workitemtrackingprocess.Section{{
					Id: sPtr("Section1"), Overridden: bPtr(true),
					Groups: &[]workitemtrackingprocess.Group{{
						Id: sPtr("group1"), Label: sPtr("Repro"), Order: iPtr(1), Visible: bPtr(true), Height: iPtr(40),
						Inherited: bPtr(true), Overridden: bPtr(true), IsContribution: bPtr(true),
						Contribution: &workitemtrackingprocess.WitContribution{
							ContributionId: sPtr("pub.ext.contrib"), Height: iPtr(120), ShowOnDeletedWorkItem: bPtr(true),
							Inputs: &map[string]interface{}{"b": 2, "a": "x"},
						},
						Controls: &[]workitemtrackingprocess.Control{{
							Id: sPtr("System.Description"), Label: sPtr("Description"), ControlType: sPtr("HtmlFieldControl"),
							Order: iPtr(0), Visible: bPtr(true), ReadOnly: bPtr(true), Metadata: sPtr("meta"), Watermark: sPtr("wm"),
							Height: iPtr(80), Inherited: bPtr(true), Overridden: bPtr(false), IsContribution: bPtr(false),
						}},
					}},
				}},
			}},
		},
	}
}

func statesWorkItemType() *workitemtrackingprocess.ProcessWorkItemType {
	id := uuid.MustParse("7b7e3e8c-e500-40b6-ad56-d59b8d64d757")
	system := workitemtrackingprocess.CustomizationTypeValues.System
	return &workitemtrackingprocess.ProcessWorkItemType{
		States: &[]workitemtrackingprocess.WorkItemStateResultModel{
			{Id: &id, Name: sPtr("New"), Color: sPtr("b2b2b2"), StateCategory: sPtr("Proposed"), Order: iPtr(1), Hidden: bPtr(false), CustomizationType: &system, Url: sPtr("https://example.invalid/state")},
		},
	}
}

func behaviorsWorkItemType() *workitemtrackingprocess.ProcessWorkItemType {
	return &workitemtrackingprocess.ProcessWorkItemType{
		Behaviors: &[]workitemtrackingprocess.WorkItemTypeBehavior{
			{Behavior: &workitemtrackingprocess.WorkItemBehaviorReference{Id: sPtr("System.RequirementBacklogBehavior"), Url: sPtr("https://example.invalid/behavior")}, IsDefault: bPtr(true), IsLegacyDefault: bPtr(false), Url: sPtr("https://example.invalid/wit-behavior")},
		},
	}
}

// expectGets answers the three GetProcessWorkItemType calls by the expand value asked for and
// fails the test if any other expand value is used.
func expectGets(t *testing.T, m *azdosdkmocks.MockWorkitemtrackingprocessClient, layout, states, behaviors *workitemtrackingprocess.ProcessWorkItemType) {
	t.Helper()
	seen := map[workitemtrackingprocess.GetWorkItemTypeExpand]int{}
	m.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.GetProcessWorkItemTypeArgs) (*workitemtrackingprocess.ProcessWorkItemType, error) {
			require.NotNil(t, args.Expand)
			seen[*args.Expand]++
			switch *args.Expand {
			case workitemtrackingprocess.GetWorkItemTypeExpandValues.Layout:
				return layout, nil
			case workitemtrackingprocess.GetWorkItemTypeExpandValues.States:
				return states, nil
			case workitemtrackingprocess.GetWorkItemTypeExpandValues.Behaviors:
				return behaviors, nil
			}
			t.Errorf("unexpected expand %q", *args.Expand)
			return nil, nil
		},
	).Times(3)
	t.Cleanup(func() {
		assert.Equal(t, 1, seen[workitemtrackingprocess.GetWorkItemTypeExpandValues.Layout])
		assert.Equal(t, 1, seen[workitemtrackingprocess.GetWorkItemTypeExpandValues.States])
		assert.Equal(t, 1, seen[workitemtrackingprocess.GetWorkItemTypeExpandValues.Behaviors])
	})
}

func newWitClient(t *testing.T) (*client.AggregatedClient, *azdosdkmocks.MockWorkitemtrackingprocessClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	m := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	return &client.AggregatedClient{WorkItemTrackingProcessClient: m}, m
}

// ── flatten ───────────────────────────────────────────────────────────────────

func TestUnitWorkItemTypeFlatten_layoutTree(t *testing.T) {
	var b witBuilder
	layout := layoutWorkItemType().Layout

	pages := b.pages(layout.Pages)
	require.False(t, b.diags.HasError(), "%v", b.diags)
	require.Len(t, pages.Elements(), 1)
	page := pages.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("page1"), page["id"])
	assert.Equal(t, types.StringValue("custom"), page["page_type"])
	assert.Equal(t, types.StringValue("Details"), page["label"])
	assert.Equal(t, types.Int64Value(2), page["order"])
	assert.Equal(t, types.BoolValue(true), page["visible"])
	assert.Equal(t, types.BoolValue(true), page["locked"])
	assert.Equal(t, types.BoolValue(true), page["inherited"])
	assert.Equal(t, types.BoolValue(false), page["overridden"])
	assert.Equal(t, types.BoolValue(false), page["is_contribution"])
	assert.True(t, page["contribution"].IsNull(), "no contribution on the page is null")

	section := page["sections"].(types.List).Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("Section1"), section["id"])
	assert.Equal(t, types.BoolValue(true), section["overridden"])

	group := section["groups"].(types.List).Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("Repro"), group["label"])
	assert.Equal(t, types.Int64Value(40), group["height"])
	assert.Equal(t, types.BoolValue(true), group["is_contribution"])
	contribution := group["contribution"].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("pub.ext.contrib"), contribution["contribution_id"])
	assert.Equal(t, types.Int64Value(120), contribution["height"])
	assert.Equal(t, types.BoolValue(true), contribution["show_on_deleted_work_item"])
	assert.Equal(t, types.StringValue(`{"a":"x","b":2}`), contribution["inputs_json"], "inputs are deterministic JSON")

	control := group["controls"].(types.List).Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("System.Description"), control["id"])
	assert.Equal(t, types.StringValue("HtmlFieldControl"), control["control_type"])
	assert.Equal(t, types.BoolValue(true), control["read_only"])
	assert.Equal(t, types.StringValue("meta"), control["metadata"])
	assert.Equal(t, types.StringValue("wm"), control["watermark"])
	assert.Equal(t, types.Int64Value(80), control["height"])
	assert.Equal(t, types.Int64Value(0), control["order"])
}

func TestUnitWorkItemTypeFlatten_nilsAreNullOrEmpty(t *testing.T) {
	var b witBuilder
	assert.Empty(t, b.pages(nil).Elements(), "nil pages -> empty list")
	assert.Empty(t, b.states(nil).Elements())
	assert.Empty(t, b.behaviors(nil).Elements())
	assert.True(t, witCustomization(nil).IsNull())
	assert.Empty(t, b.layoutExtras(nil).Attributes()["system_controls"].(types.List).Elements())
	assert.Empty(t, b.layoutFull(nil).Attributes()["pages"].(types.List).Elements())
	require.False(t, b.diags.HasError())

	// A control with only an id: every other field is null, none is a zero value.
	controls := b.controls(&[]workitemtrackingprocess.Control{{Id: sPtr("x")}})
	attrs := controls.Elements()[0].(types.Object).Attributes()
	assert.True(t, attrs["label"].IsNull())
	assert.True(t, attrs["order"].IsNull())
	assert.True(t, attrs["visible"].IsNull())
	assert.True(t, attrs["contribution"].IsNull())
}

func TestUnitWorkItemTypeFlatten_statesAndBehaviors(t *testing.T) {
	var b witBuilder
	states := b.states(statesWorkItemType().States)
	state := states.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("7b7e3e8c-e500-40b6-ad56-d59b8d64d757"), state["id"])
	assert.Equal(t, types.StringValue("New"), state["name"])
	assert.Equal(t, types.StringValue("b2b2b2"), state["color"])
	assert.Equal(t, types.StringValue("Proposed"), state["state_category"])
	assert.Equal(t, types.Int64Value(1), state["order"])
	assert.Equal(t, types.BoolValue(false), state["hidden"])
	assert.Equal(t, types.StringValue("system"), state["customization_type"])

	behaviors := b.behaviors(behaviorsWorkItemType().Behaviors)
	behavior := behaviors.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("System.RequirementBacklogBehavior"), behavior["behavior_id"])
	assert.Equal(t, types.BoolValue(true), behavior["is_default"])
	assert.Equal(t, types.BoolValue(false), behavior["is_legacy_default"])
	require.False(t, b.diags.HasError(), "%v", b.diags)
}

// The service omits hidden for a visible state: it reads as false, never as null.
func TestUnitWorkItemTypeFlatten_stateHiddenOmittedIsFalse(t *testing.T) {
	var b witBuilder
	states := b.states(&[]workitemtrackingprocess.WorkItemStateResultModel{
		{Name: sPtr("visible")},
		{Name: sPtr("hiddenState"), Hidden: bPtr(true)},
	})
	require.False(t, b.diags.HasError(), "%v", b.diags)
	assert.Equal(t, types.BoolValue(false), states.Elements()[0].(types.Object).Attributes()["hidden"])
	assert.Equal(t, types.BoolValue(true), states.Elements()[1].(types.Object).Attributes()["hidden"])
}

func TestUnitWorkItemTypeFlatten_layoutExtras(t *testing.T) {
	var b witBuilder
	extras := b.layoutExtras(layoutWorkItemType().Layout).Attributes()
	sys := extras["system_controls"].(types.List).Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("System.Title"), sys["id"])
	assert.Equal(t, types.StringValue("Enter title"), sys["watermark"])
	ext := extras["extensions"].(types.List).Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("ext.one"), ext["id"])

	full := b.layoutFull(layoutWorkItemType().Layout).Attributes()
	assert.Len(t, full["pages"].(types.List).Elements(), 1)
	require.False(t, b.diags.HasError(), "%v", b.diags)
}

// ── not found ─────────────────────────────────────────────────────────────────

func TestUnitWorkItemType_witNotFound(t *testing.T) {
	wrapped := func(status int, typeKey, msg string) error {
		return azuredevops.WrappedError{StatusCode: converter.Int(status), TypeKey: converter.String(typeKey), Message: converter.String(msg)}
	}
	// The live service answers HTTP 500 with this type key for a deleted work item type.
	assert.True(t, witNotFound(wrapped(http.StatusInternalServerError, "ProcessWorkItemTypeNotFoundException", "VS1640142: Work item type not found")))
	assert.True(t, witNotFound(wrapped(http.StatusNotFound, "", "gone")))
	// A 400 that carries VS1640142 is not "gone": the message also says "or you do not have
	// permission", and the service answers a missing type with the 500 above.
	assert.False(t, witNotFound(wrapped(http.StatusBadRequest, "", "VS1640142: Work item type not found")))
	assert.False(t, witNotFound(wrapped(http.StatusInternalServerError, "SomethingElseException", "boom")))
	assert.False(t, witNotFound(wrapped(http.StatusForbidden, "", "denied")))
	assert.False(t, witNotFound(nil))
}

// ── resource Read / data source Read through the framework ───────────────────

func resourceStateWithIDs(t *testing.T, r resource.Resource) tfsdk.State {
	t.Helper()
	ctx := context.Background()
	schemaResp := &resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
	require.False(t, schemaResp.Schema.ValidateImplementation(ctx).HasError())
	objType := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	state := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}
	require.False(t, state.SetAttribute(ctx, path.Root("id"), testWitRefName).HasError())
	require.False(t, state.SetAttribute(ctx, path.Root("process_id"), testWitProcessID).HasError())
	return state
}

func TestUnitWorkItemTypeResource_readExposesComputedAttributes(t *testing.T) {
	ctx := context.Background()
	c, m := newWitClient(t)
	expectGets(t, m, layoutWorkItemType(), statesWorkItemType(), behaviorsWorkItemType())

	r := &workItemTypeResource{client: c}
	resp := &resource.ReadResponse{State: resourceStateWithIDs(t, r)}
	r.Read(ctx, resource.ReadRequest{State: resourceStateWithIDs(t, r)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model workItemTypeResourceModel
	require.False(t, resp.State.Get(ctx, &model).HasError())
	assert.Equal(t, "custom", model.Customization.ValueString())
	assert.Len(t, model.Pages.Elements(), 1)
	assert.Len(t, model.States.Elements(), 1)
	assert.Len(t, model.Behaviors.Elements(), 1)
	assert.Len(t, model.Layout.Attributes()["system_controls"].(types.List).Elements(), 1)
	assert.Len(t, model.Layout.Attributes()["extensions"].(types.List).Elements(), 1)
}

func TestUnitWorkItemTypeResource_readRemovesWhenGone(t *testing.T) {
	for name, apiErr := range map[string]error{
		"404": azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)},
		"500 ProcessWorkItemTypeNotFoundException": azuredevops.WrappedError{
			StatusCode: converter.Int(http.StatusInternalServerError),
			TypeKey:    converter.String("ProcessWorkItemTypeNotFoundException"),
			Message:    converter.String("VS1640142: Work item type not found or you do not have permission in the process"),
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			c, m := newWitClient(t)
			m.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(nil, apiErr).Times(1)

			r := &workItemTypeResource{client: c}
			resp := &resource.ReadResponse{State: resourceStateWithIDs(t, r)}
			r.Read(ctx, resource.ReadRequest{State: resourceStateWithIDs(t, r)}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.True(t, resp.State.Raw.IsNull(), "a work item type gone from the service is removed from state")
		})
	}
}

func TestUnitWorkItemTypeResource_readSurfacesOtherErrors(t *testing.T) {
	ctx := context.Background()
	c, m := newWitClient(t)
	m.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{
		StatusCode: converter.Int(http.StatusInternalServerError),
		TypeKey:    converter.String("SomethingElseException"),
		Message:    converter.String("boom"),
	}).Times(1)

	r := &workItemTypeResource{client: c}
	resp := &resource.ReadResponse{State: resourceStateWithIDs(t, r)}
	r.Read(ctx, resource.ReadRequest{State: resourceStateWithIDs(t, r)}, resp)
	assert.True(t, resp.Diagnostics.HasError(), "an unrelated error is a diagnostic, not a removal")
	assert.False(t, resp.State.Raw.IsNull())
}

func TestUnitWorkItemTypeDataSource_readExposesLayoutStatesBehaviors(t *testing.T) {
	ctx := context.Background()
	c, m := newWitClient(t)
	expectGets(t, m, layoutWorkItemType(), statesWorkItemType(), behaviorsWorkItemType())

	d := &workItemTypeDataSource{client: c}
	schemaResp := &datasource.SchemaResponse{}
	d.Schema(ctx, datasource.SchemaRequest{}, schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
	require.False(t, schemaResp.Schema.ValidateImplementation(ctx).HasError())

	objType := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	vals := make(map[string]tftypes.Value, len(objType.AttributeTypes))
	for name, typ := range objType.AttributeTypes {
		vals[name] = tftypes.NewValue(typ, nil)
	}
	vals["process_id"] = tftypes.NewValue(tftypes.String, testWitProcessID)
	vals["reference_name"] = tftypes.NewValue(tftypes.String, testWitRefName)
	config := tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, vals)}

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	d.Read(ctx, datasource.ReadRequest{Config: config}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model workItemTypeDataSourceModel
	require.False(t, resp.State.Get(ctx, &model).HasError())
	assert.Equal(t, "custom", model.Customization.ValueString())
	assert.Len(t, model.States.Elements(), 1)
	assert.Len(t, model.Behaviors.Elements(), 1)
	assert.Len(t, model.Layout.Attributes()["pages"].(types.List).Elements(), 1)
	assert.Len(t, model.Layout.Attributes()["system_controls"].(types.List).Elements(), 1)
	assert.Len(t, model.Layout.Attributes()["extensions"].(types.List).Elements(), 1)
}
