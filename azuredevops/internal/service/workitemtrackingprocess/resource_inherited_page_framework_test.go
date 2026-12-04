//go:build all || workitemtrackingprocess

package workitemtrackingprocess

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const inheritedPageTestPageID = "page-details"

func newInheritedPageResource(t *testing.T) (resource.Resource, *azdosdkmocks.MockWorkitemtrackingprocessClient) {
	t.Helper()
	c, mock := newWitClient(t)
	r := NewInheritedPageResource()
	var resp resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(), resource.ConfigureRequest{ProviderData: c}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	prev := inheritedPageMinPollInterval
	inheritedPageMinPollInterval = 0
	t.Cleanup(func() { inheritedPageMinPollInterval = prev })
	return r, mock
}

// inheritedPageTypeKeyErr is the error the service returns with HTTP 500 and a type key.
func inheritedPageTypeKeyErr(typeKey string) error {
	status := http.StatusInternalServerError
	return azuredevops.WrappedError{StatusCode: &status, TypeKey: &typeKey}
}

// inheritedPageAPIPage is a page as the service returns it for an inherited page.
func inheritedPageAPIPage(label string, visible bool, order int, overridden bool) workitemtrackingprocess.Page {
	pageType := workitemtrackingprocess.PageTypeValues.Custom
	return workitemtrackingprocess.Page{
		Id: sPtr(inheritedPageTestPageID), Label: sPtr(label), Visible: bPtr(visible), Order: iPtr(order),
		PageType: &pageType, Locked: bPtr(false), Inherited: bPtr(true), Overridden: bPtr(overridden),
		IsContribution: bPtr(false),
		Sections: &[]workitemtrackingprocess.Section{{
			Id: sPtr("Section1"), Overridden: bPtr(false),
			Groups: &[]workitemtrackingprocess.Group{{Id: sPtr("group1"), Label: sPtr("Details"), Order: iPtr(0)}},
		}},
	}
}

func inheritedPageLayout(page workitemtrackingprocess.Page) *workitemtrackingprocess.ProcessWorkItemType {
	return &workitemtrackingprocess.ProcessWorkItemType{
		Layout: &workitemtrackingprocess.FormLayout{Pages: &[]workitemtrackingprocess.Page{page}},
	}
}

func inheritedPageIdentity(extra map[string]tftypes.Value) map[string]tftypes.Value {
	vals := map[string]tftypes.Value{
		"id":                tftypes.NewValue(tftypes.String, inheritedPageTestPageID),
		"process_id":        tftypes.NewValue(tftypes.String, testProcessID),
		"work_item_type_id": tftypes.NewValue(tftypes.String, testWitRefName),
		"page_id":           tftypes.NewValue(tftypes.String, inheritedPageTestPageID),
		"label":             tftypes.NewValue(tftypes.String, "Custom label"),
	}
	for k, v := range extra {
		vals[k] = v
	}
	return vals
}

func inheritedPageReadState(t *testing.T, r resource.Resource, prior tftypes.Value) *resource.ReadResponse {
	t.Helper()
	schemaResp, _ := resourceSchemaType(t, r)
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: prior}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: schemaResp.Schema, Raw: prior}}, resp)
	return resp
}

func inheritedPageGetState(t *testing.T, state tfsdk.State) inheritedPageResourceModel {
	t.Helper()
	var m inheritedPageResourceModel
	diags := state.Get(context.Background(), &m)
	require.False(t, diags.HasError(), "%v", diags)
	return m
}

func TestUnitInheritedPage_SchemaExposesPageAttributes(t *testing.T) {
	r := NewInheritedPageResource()
	schemaResp, _ := resourceSchemaType(t, r)
	attrs := schemaResp.Schema.Attributes

	for _, name := range []string{"page_type", "locked", "inherited", "overridden", "is_contribution", "contribution", "sections"} {
		a := attrs[name]
		require.NotNil(t, a, name)
		assert.True(t, a.IsComputed(), "%s is computed", name)
		assert.False(t, a.IsOptional(), "%s is not configurable", name)
		assert.False(t, a.IsRequired(), "%s is not required", name)
	}
}

func TestUnitInheritedPage_FlattenMapsEveryField(t *testing.T) {
	page := inheritedPageAPIPage("Custom label", false, 3, true)
	page.Contribution = &workitemtrackingprocess.WitContribution{ContributionId: sPtr("pub.ext.page"), Height: iPtr(10)}
	page.IsContribution = bPtr(true)
	page.Locked = bPtr(true)

	model := inheritedPageResourceModel{ID: types.StringValue(inheritedPageTestPageID)}
	diags := inheritedPageFlatten(&model, &page)
	require.False(t, diags.HasError(), "%v", diags)

	assert.Equal(t, types.StringValue("Custom label"), model.Label)
	assert.Equal(t, types.StringValue("custom"), model.PageType)
	assert.Equal(t, types.BoolValue(true), model.Locked)
	assert.Equal(t, types.BoolValue(true), model.Inherited)
	assert.Equal(t, types.BoolValue(true), model.Overridden)
	assert.Equal(t, types.BoolValue(true), model.IsContribution)
	assert.Equal(t, types.StringValue("pub.ext.page"), model.Contribution.Attributes()["contribution_id"])
	assert.Equal(t, types.StringValue(inheritedPageTestPageID), model.PageID)

	require.Len(t, model.Sections.Elements(), 1)
	section := model.Sections.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("Section1"), section["id"])
	groups := section["groups"].(types.List).Elements()
	require.Len(t, groups, 1)
	assert.Equal(t, types.StringValue("group1"), groups[0].(types.Object).Attributes()["id"])
}

func TestUnitInheritedPage_FlattenAbsentFlagsAreFalse(t *testing.T) {
	page := inheritedPageAPIPage("x", true, 0, false)
	page.Locked, page.Inherited, page.Overridden, page.IsContribution = nil, nil, nil, nil
	page.Contribution = nil
	page.Sections = nil

	var model inheritedPageResourceModel
	diags := inheritedPageFlatten(&model, &page)
	require.False(t, diags.HasError(), "%v", diags)
	for name, v := range map[string]types.Bool{
		"locked": model.Locked, "inherited": model.Inherited, "overridden": model.Overridden, "is_contribution": model.IsContribution,
	} {
		assert.Equal(t, types.BoolValue(false), v, "the service omits a false %s", name)
	}
	assert.True(t, model.Contribution.IsNull())
	assert.False(t, model.Sections.IsNull(), "no sections is a known empty list")
	assert.Empty(t, model.Sections.Elements())
}

func TestUnitInheritedPage_ReadNotFoundRemovesResource(t *testing.T) {
	for name, err := range map[string]error{
		"404":                 notFoundErr(),
		"wit not found (500)": inheritedPageTypeKeyErr(witProcessWorkItemTypeNotFoundKey),
	} {
		t.Run(name, func(t *testing.T) {
			r, m := newInheritedPageResource(t)
			m.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(nil, err)
			_, objType := resourceSchemaType(t, r)

			resp := inheritedPageReadState(t, r, rawObject(t, objType, inheritedPageIdentity(nil)))
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.True(t, resp.State.Raw.IsNull(), "a page deleted outside Terraform leaves state")
		})
	}
}

func TestUnitInheritedPage_ReadPageMissingFromLayoutRemovesResource(t *testing.T) {
	r, m := newInheritedPageResource(t)
	other := inheritedPageAPIPage("Other", true, 1, false)
	other.Id = sPtr("another-page")
	m.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(inheritedPageLayout(other), nil)
	_, objType := resourceSchemaType(t, r)

	resp := inheritedPageReadState(t, r, rawObject(t, objType, inheritedPageIdentity(nil)))
	require.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())
}

func TestUnitInheritedPage_ReadOtherErrorIsReportedAndStateKept(t *testing.T) {
	r, m := newInheritedPageResource(t)
	m.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(nil, errors.New("service unavailable"))
	_, objType := resourceSchemaType(t, r)
	prior := rawObject(t, objType, inheritedPageIdentity(nil))

	resp := inheritedPageReadState(t, r, prior)
	require.True(t, resp.Diagnostics.HasError(), "an error that is not a not-found must reach the operator")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "service unavailable")
	assert.False(t, resp.State.Raw.IsNull(), "the resource must stay in state")
}

func TestUnitInheritedPage_ReadFlattensComputedFields(t *testing.T) {
	r, m := newInheritedPageResource(t)
	m.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).
		Return(inheritedPageLayout(inheritedPageAPIPage("Custom label", true, 2, true)), nil)
	_, objType := resourceSchemaType(t, r)

	resp := inheritedPageReadState(t, r, rawObject(t, objType, inheritedPageIdentity(nil)))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := inheritedPageGetState(t, resp.State)
	assert.Equal(t, types.StringValue("custom"), got.PageType)
	assert.Equal(t, types.BoolValue(true), got.Overridden)
	assert.Len(t, got.Sections.Elements(), 1)
}

// inheritedPageUnknownComputed is a plan in which the computed attributes are not yet known.
func inheritedPageUnknownComputed(t *testing.T, objType tftypes.Object, known map[string]tftypes.Value) tftypes.Value {
	t.Helper()
	vals := inheritedPageIdentity(map[string]tftypes.Value{
		"id": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
	})
	for name, typ := range objType.AttributeTypes {
		switch name {
		case "page_type", "locked", "inherited", "overridden", "is_contribution", "contribution", "sections":
			vals[name] = tftypes.NewValue(typ, tftypes.UnknownValue)
		}
	}
	for k, v := range known {
		vals[k] = v
	}
	return rawObject(t, objType, vals)
}

func TestUnitInheritedPage_CreateSendsLabelAndReadsComputedFieldsBack(t *testing.T) {
	r, m := newInheritedPageResource(t)
	// The precondition read: the page is inherited and not yet customised; then the read after the write.
	gomock.InOrder(
		m.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).
			Return(inheritedPageLayout(inheritedPageAPIPage("Details", true, 1, false)), nil),
		m.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).
			Return(inheritedPageLayout(inheritedPageAPIPage("Custom label", true, 1, true)), nil),
	)
	var sent *workitemtrackingprocess.Page
	m.EXPECT().UpdatePage(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.UpdatePageArgs) (*workitemtrackingprocess.Page, error) {
			sent = args.Page
			// The real PATCH response is partial: no order, locked, inherited or overridden.
			return &workitemtrackingprocess.Page{Id: sPtr(inheritedPageTestPageID), Label: sPtr("Custom label")}, nil
		},
	)

	schemaResp, objType := resourceSchemaType(t, r)
	plan := inheritedPageUnknownComputed(t, objType, nil)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: schemaResp.Schema, Raw: plan}}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.NotNil(t, sent)
	assert.Equal(t, "Custom label", *sent.Label)

	got := inheritedPageGetState(t, resp.State)
	assert.Equal(t, types.BoolValue(true), got.Overridden, "computed flags come from the read, not the partial PATCH response")
	assert.Equal(t, types.BoolValue(true), got.Inherited)
	assert.Equal(t, types.StringValue("custom"), got.PageType)
	assert.Len(t, got.Sections.Elements(), 1)
}

func TestUnitInheritedPage_UpdateReadsBack(t *testing.T) {
	r, m := newInheritedPageResource(t)
	m.EXPECT().UpdatePage(gomock.Any(), gomock.Any()).
		Return(&workitemtrackingprocess.Page{Id: sPtr(inheritedPageTestPageID), Label: sPtr("New label")}, nil)
	m.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).
		Return(inheritedPageLayout(inheritedPageAPIPage("New label", true, 1, true)), nil)

	schemaResp, objType := resourceSchemaType(t, r)
	state := rawObject(t, objType, inheritedPageIdentity(nil))
	plan := inheritedPageUnknownComputed(t, objType, map[string]tftypes.Value{
		"id":    tftypes.NewValue(tftypes.String, inheritedPageTestPageID),
		"label": tftypes.NewValue(tftypes.String, "New label"),
	})
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: state}}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: schemaResp.Schema, Raw: plan},
		State: tfsdk.State{Schema: schemaResp.Schema, Raw: state},
	}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := inheritedPageGetState(t, resp.State)
	assert.Equal(t, types.StringValue("New label"), got.Label)
	assert.Equal(t, types.BoolValue(true), got.Overridden)
}

// The service can answer the PATCH, and the next read, with the previous values. State must be
// built from a read that reflects the write, not from a stale one.
func TestUnitInheritedPage_UpdateSurvivesStaleReads(t *testing.T) {
	r, m := newInheritedPageResource(t)
	// The PATCH response already carries the new label but is partial: it is never trusted.
	m.EXPECT().UpdatePage(gomock.Any(), gomock.Any()).Return(&workitemtrackingprocess.Page{Id: sPtr(inheritedPageTestPageID), Label: sPtr("New label")}, nil)
	gomock.InOrder(
		m.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(inheritedPageLayout(inheritedPageAPIPage("Old label", true, 1, true)), nil),
		m.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(inheritedPageLayout(inheritedPageAPIPage("Old label", true, 1, true)), nil),
		m.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(inheritedPageLayout(inheritedPageAPIPage("New label", true, 1, true)), nil),
	)

	schemaResp, objType := resourceSchemaType(t, r)
	state := rawObject(t, objType, inheritedPageIdentity(nil))
	plan := inheritedPageUnknownComputed(t, objType, map[string]tftypes.Value{
		"id":    tftypes.NewValue(tftypes.String, inheritedPageTestPageID),
		"label": tftypes.NewValue(tftypes.String, "New label"),
	})
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: state}}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: schemaResp.Schema, Raw: plan},
		State: tfsdk.State{Schema: schemaResp.Schema, Raw: state},
	}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := inheritedPageGetState(t, resp.State)
	assert.Equal(t, types.StringValue("New label"), got.Label, "state reflects the write, not the stale read")
	assert.Len(t, got.Sections.Elements(), 1)
}

func TestUnitInheritedPage_ImportOtherErrorIsReported(t *testing.T) {
	r, m := newInheritedPageResource(t)
	m.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	schemaResp, objType := resourceSchemaType(t, r)

	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	r.(resource.ResourceWithImportState).ImportState(context.Background(),
		resource.ImportStateRequest{ID: testProcessID + "/" + testWitRefName + "/" + inheritedPageTestPageID}, resp)
	require.True(t, resp.Diagnostics.HasError())
}
