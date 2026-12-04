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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	pageTestProcessID = "11111111-2222-3333-4444-555555555555"
	pageTestWitRef    = "Custom.Bug"
	pageTestPageID    = "page-1"
)

func newPageTestResource(t *testing.T) (*pageResource, *azdosdkmocks.MockWorkitemtrackingprocessClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	prevTimeout, prevInterval := pageSettleTimeout, pageSettleInterval
	pageSettleTimeout, pageSettleInterval = 200*time.Millisecond, time.Millisecond
	t.Cleanup(func() { pageSettleTimeout, pageSettleInterval = prevTimeout, prevInterval })
	return &pageResource{client: &client.AggregatedClient{WorkItemTrackingProcessClient: mock}}, mock
}

func pageTestStatusErr(code int) error {
	return azuredevops.WrappedError{StatusCode: &code}
}

func pageTestPage(label string) workitemtrackingprocess.Page {
	return workitemtrackingprocess.Page{
		Id:             strPtr(pageTestPageID),
		Label:          strPtr(label),
		Order:          intPtr(4),
		Visible:        boolPtr(true),
		PageType:       &workitemtrackingprocess.PageTypeValues.Custom,
		Locked:         boolPtr(false),
		Inherited:      boolPtr(false),
		Overridden:     boolPtr(true),
		IsContribution: boolPtr(false),
		Sections: &[]workitemtrackingprocess.Section{{
			Id:         strPtr("Section1"),
			Overridden: boolPtr(true),
			Groups: &[]workitemtrackingprocess.Group{{
				Id: strPtr("grp-1"), Label: strPtr("Details"), Order: intPtr(1), Visible: boolPtr(true),
				Height: intPtr(80), Inherited: boolPtr(false), Overridden: boolPtr(true), IsContribution: boolPtr(true),
			}},
		}},
	}
}

func pageTestLayout(pages ...workitemtrackingprocess.Page) *workitemtrackingprocess.ProcessWorkItemType {
	return &workitemtrackingprocess.ProcessWorkItemType{Layout: &workitemtrackingprocess.FormLayout{Pages: &pages}}
}

func pageTestPlan(t *testing.T, r *pageResource, vals map[string]tftypes.Value) (tfsdk.Plan, tfsdk.State, tftypes.Object) {
	t.Helper()
	schemaResp, objType := resourceSchemaType(t, r)
	unknown := func(name string) tftypes.Value {
		return tftypes.NewValue(objType.AttributeTypes[name], tftypes.UnknownValue)
	}
	base := map[string]tftypes.Value{
		"process_id":        tftypes.NewValue(tftypes.String, pageTestProcessID),
		"work_item_type_id": tftypes.NewValue(tftypes.String, pageTestWitRef),
		"label":             tftypes.NewValue(tftypes.String, "Page"),
		"visible":           tftypes.NewValue(tftypes.Bool, true),
		"is_contribution":   tftypes.NewValue(tftypes.Bool, false),
	}
	for _, name := range []string{"id", "order", "sections", "page_type", "locked", "inherited", "overridden", "contribution"} {
		base[name] = unknown(name)
	}
	for k, v := range vals {
		base[k] = v
	}
	return tfsdk.Plan{Schema: schemaResp.Schema, Raw: rawObject(t, objType, base)},
		tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}, objType
}

func pageTestPriorState(t *testing.T, r *pageResource, vals map[string]tftypes.Value) tfsdk.State {
	t.Helper()
	schemaResp, objType := resourceSchemaType(t, r)
	base := map[string]tftypes.Value{
		"id":                tftypes.NewValue(tftypes.String, pageTestPageID),
		"process_id":        tftypes.NewValue(tftypes.String, pageTestProcessID),
		"work_item_type_id": tftypes.NewValue(tftypes.String, pageTestWitRef),
		"label":             tftypes.NewValue(tftypes.String, "old"),
	}
	for k, v := range vals {
		base[k] = v
	}
	return tfsdk.State{Schema: schemaResp.Schema, Raw: rawObject(t, objType, base)}
}

func pageTestModel(t *testing.T, state tfsdk.State) pageResourceModel {
	t.Helper()
	var m pageResourceModel
	require.False(t, state.Get(context.Background(), &m).HasError())
	return m
}

func TestUnitPageResource_createStateComesFromTheWriteResponse(t *testing.T) {
	r, mock := newPageTestResource(t)
	created := pageTestPage("Page")
	mock.EXPECT().AddPage(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.AddPageArgs) (*workitemtrackingprocess.Page, error) {
			assert.Equal(t, workitemtrackingprocess.PageTypeValues.Custom, *args.Page.PageType)
			assert.Equal(t, "Page", *args.Page.Label)
			return &created, nil
		},
	)
	// No GetProcessWorkItemType expectation: a layout read straight after the
	// write can be stale, so Create must not need one.

	plan, state, _ := pageTestPlan(t, r, nil)
	resp := &resource.CreateResponse{State: state}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	m := pageTestModel(t, resp.State)
	assert.Equal(t, pageTestPageID, m.ID.ValueString())
	assert.Equal(t, "custom", m.PageType.ValueString())
	assert.False(t, m.Locked.ValueBool())
	assert.False(t, m.Inherited.ValueBool())
	assert.True(t, m.Overridden.ValueBool())
	assert.False(t, m.IsContribution.ValueBool())
	assert.Empty(t, m.Contribution.Elements())
	require.Len(t, m.Sections.Elements(), 1)
	section := m.Sections.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.BoolValue(true), section["overridden"])
	groups := section["groups"].(types.List).Elements()
	require.Len(t, groups, 1)
	g := groups[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("grp-1"), g["id"])
	assert.Equal(t, types.StringValue("Details"), g["label"])
	assert.Equal(t, types.Int64Value(80), g["height"])
	assert.Equal(t, types.BoolValue(true), g["is_contribution"])
}

func TestUnitPageResource_createSendsContribution(t *testing.T) {
	r, mock := newPageTestResource(t)
	created := pageTestPage("Page")
	created.IsContribution = boolPtr(true)
	created.Contribution = &workitemtrackingprocess.WitContribution{
		ContributionId:        strPtr("pub.ext.page"),
		Height:                intPtr(120),
		ShowOnDeletedWorkItem: boolPtr(true),
		Inputs:                &map[string]interface{}{"Mode": "wide", "Count": 3},
	}
	mock.EXPECT().AddPage(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.AddPageArgs) (*workitemtrackingprocess.Page, error) {
			require.NotNil(t, args.Page.IsContribution)
			assert.True(t, *args.Page.IsContribution)
			require.NotNil(t, args.Page.Contribution)
			assert.Equal(t, "pub.ext.page", *args.Page.Contribution.ContributionId)
			assert.Equal(t, 120, *args.Page.Contribution.Height)
			assert.Equal(t, "wide", (*args.Page.Contribution.Inputs)["Mode"])
			return &created, nil
		},
	)

	_, probeObj := resourceSchemaType(t, r)
	contribType := probeObj.AttributeTypes["contribution"].(tftypes.List).ElementType.(tftypes.Object)
	contribution := tftypes.NewValue(tftypes.List{ElementType: contribType}, []tftypes.Value{
		rawObject(t, contribType, map[string]tftypes.Value{
			"contribution_id":           tftypes.NewValue(tftypes.String, "pub.ext.page"),
			"height":                    tftypes.NewValue(tftypes.Number, 120),
			"show_on_deleted_work_item": tftypes.NewValue(tftypes.Bool, true),
			"inputs": tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, map[string]tftypes.Value{
				"Mode": tftypes.NewValue(tftypes.String, "wide"),
			}),
		}),
	})
	plan, state, _ := pageTestPlan(t, r, map[string]tftypes.Value{
		"is_contribution": tftypes.NewValue(tftypes.Bool, true),
		"contribution":    contribution,
	})
	resp := &resource.CreateResponse{State: state}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	m := pageTestModel(t, resp.State)
	assert.True(t, m.IsContribution.ValueBool())
	require.Len(t, m.Contribution.Elements(), 1)
	c := m.Contribution.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("pub.ext.page"), c["contribution_id"])
	assert.Equal(t, types.Int64Value(120), c["height"])
	assert.Equal(t, types.BoolValue(true), c["show_on_deleted_work_item"])
	inputs := c["inputs"].(types.Map).Elements()
	assert.Equal(t, types.StringValue("wide"), inputs["Mode"])
	assert.Equal(t, types.StringValue("3"), inputs["Count"], "a non-string input is kept as its text, not dropped")
}

func TestUnitPageResource_createPollsWhenTheResponseHasNoSections(t *testing.T) {
	r, mock := newPageTestResource(t)
	// The service leaves order and sections out of the create response.
	bare := workitemtrackingprocess.Page{Id: strPtr(pageTestPageID), Label: strPtr("Page")}
	mock.EXPECT().AddPage(gomock.Any(), gomock.Any()).Return(&bare, nil)
	gomock.InOrder(
		// Stale layout first: the page is not in it yet.
		mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(pageTestLayout(), nil),
		mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(pageTestLayout(pageTestPage("Page")), nil),
	)

	plan, state, _ := pageTestPlan(t, r, nil)
	resp := &resource.CreateResponse{State: state}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Len(t, pageTestModel(t, resp.State).Sections.Elements(), 1)
}

func TestUnitPageResource_updatePollsPastAStaleLayout(t *testing.T) {
	r, mock := newPageTestResource(t)
	// The update response carries no sections, so the layout is read; the first
	// read still serves the old label and must be rejected.
	mock.EXPECT().UpdatePage(gomock.Any(), gomock.Any()).Return(&workitemtrackingprocess.Page{Id: strPtr(pageTestPageID)}, nil)
	gomock.InOrder(
		mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(pageTestLayout(pageTestPage("old")), nil),
		mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(pageTestLayout(pageTestPage("renamed")), nil),
	)

	plan, _, _ := pageTestPlan(t, r, map[string]tftypes.Value{
		"id":    tftypes.NewValue(tftypes.String, pageTestPageID),
		"label": tftypes.NewValue(tftypes.String, "renamed"),
	})
	prior := pageTestPriorState(t, r, nil)
	resp := &resource.UpdateResponse{State: prior}
	r.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: prior}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "renamed", pageTestModel(t, resp.State).Label.ValueString())
}

func TestUnitPageResource_createTimesOutWhenThePageNeverAppears(t *testing.T) {
	r, mock := newPageTestResource(t)
	bare := workitemtrackingprocess.Page{Id: strPtr(pageTestPageID)}
	mock.EXPECT().AddPage(gomock.Any(), gomock.Any()).Return(&bare, nil)
	mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(pageTestLayout(), nil).AnyTimes()

	plan, state, _ := pageTestPlan(t, r, nil)
	resp := &resource.CreateResponse{State: state}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not reach the written state")
}

func TestUnitPageResource_updateStateComesFromTheWriteResponseNotAStaleRead(t *testing.T) {
	r, mock := newPageTestResource(t)
	updated := pageTestPage("renamed")
	mock.EXPECT().UpdatePage(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.UpdatePageArgs) (*workitemtrackingprocess.Page, error) {
			assert.Equal(t, pageTestPageID, *args.Page.Id)
			assert.Equal(t, "renamed", *args.Page.Label)
			assert.Nil(t, args.Page.PageType, "an update never resends the page type")
			return &updated, nil
		},
	)
	// A stale layout read would still say "old"; it must not be consulted.

	plan, _, _ := pageTestPlan(t, r, map[string]tftypes.Value{
		"id":    tftypes.NewValue(tftypes.String, pageTestPageID),
		"label": tftypes.NewValue(tftypes.String, "renamed"),
	})
	prior := pageTestPriorState(t, r, nil)
	resp := &resource.UpdateResponse{State: prior}
	r.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: prior}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "renamed", pageTestModel(t, resp.State).Label.ValueString())
}

func TestUnitPageResource_readRemovesWhenGone(t *testing.T) {
	cases := map[string]func(*azdosdkmocks.MockWorkitemtrackingprocessClient){
		"work item type 404": func(m *azdosdkmocks.MockWorkitemtrackingprocessClient) {
			m.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
		},
		"page missing from the layout": func(m *azdosdkmocks.MockWorkitemtrackingprocessClient) {
			m.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(pageTestLayout(), nil)
		},
	}
	for name, arrange := range cases {
		t.Run(name, func(t *testing.T) {
			r, mock := newPageTestResource(t)
			arrange(mock)
			prior := pageTestPriorState(t, r, nil)
			resp := &resource.ReadResponse{State: prior}
			r.Read(context.Background(), resource.ReadRequest{State: prior}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.True(t, resp.State.Raw.IsNull(), "deleted outside Terraform means removed from state")
		})
	}
}

func TestUnitPageResource_readKeepsTheResourceOnOtherErrors(t *testing.T) {
	for name, apiErr := range map[string]error{
		"plain error": errors.New("boom"),
		"401":         pageTestStatusErr(401),
		"429":         pageTestStatusErr(429),
		"500":         pageTestStatusErr(500),
	} {
		t.Run(name, func(t *testing.T) {
			r, mock := newPageTestResource(t)
			mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(nil, apiErr)
			prior := pageTestPriorState(t, r, nil)
			resp := &resource.ReadResponse{State: prior}
			r.Read(context.Background(), resource.ReadRequest{State: prior}, resp)
			assert.True(t, resp.Diagnostics.HasError(), "a transient or auth failure is a diagnostic")
			assert.False(t, resp.State.Raw.IsNull(), "and must never drop the resource from state")
		})
	}
}

func TestUnitPageResource_readExportsComputedFlags(t *testing.T) {
	r, mock := newPageTestResource(t)
	history := pageTestPage("History")
	history.PageType = &workitemtrackingprocess.PageTypeValues.History
	history.Locked = boolPtr(true)
	history.Inherited = boolPtr(true)
	mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(pageTestLayout(history), nil)

	prior := pageTestPriorState(t, r, nil)
	resp := &resource.ReadResponse{State: prior}
	r.Read(context.Background(), resource.ReadRequest{State: prior}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	m := pageTestModel(t, resp.State)
	assert.Equal(t, "history", m.PageType.ValueString())
	assert.True(t, m.Locked.ValueBool())
	assert.True(t, m.Inherited.ValueBool())
	assert.True(t, m.Overridden.ValueBool())
}

func TestUnitPageResource_flattenDefaultsForAnEmptyPage(t *testing.T) {
	m, err := flattenPageIntoModel(pageResourceModel{}, &workitemtrackingprocess.Page{Id: strPtr("p")})
	require.NoError(t, err)
	assert.Equal(t, "custom", m.PageType.ValueString())
	assert.False(t, m.Sections.IsNull())
	assert.Empty(t, m.Sections.Elements())
	assert.False(t, m.Contribution.IsNull())
	assert.Empty(t, m.Contribution.Elements())
	assert.True(t, m.Visible.ValueBool())
}
