//go:build all || extensionmanagement

package extensionmanagement

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/extensionmgmtdata"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func extmgmtTestDocAttrs(documentID tftypes.Value, content string) map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"publisher_name":  extmgmtTestStr("pub"),
		"extension_name":  extmgmtTestStr("ext"),
		"scope_type":      extmgmtTestStr("Default"),
		"scope_value":     extmgmtTestStr("Current"),
		"collection_name": extmgmtTestStr("col"),
		"document_id":     documentID,
		"content":         extmgmtTestStr(content),
	}
}

func extmgmtTestPlanUnknowns(attrs map[string]tftypes.Value) map[string]tftypes.Value {
	attrs["id"] = tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
	attrs["etag"] = tftypes.NewValue(tftypes.Number, tftypes.UnknownValue)
	return attrs
}

func extmgmtTestStateAttrs(content string, etag int64) map[string]tftypes.Value {
	attrs := extmgmtTestDocAttrs(extmgmtTestStr("d1"), content)
	attrs["id"] = extmgmtTestStr("pub/ext/Default/Current/col/d1")
	attrs["etag"] = tftypes.NewValue(tftypes.Number, etag)
	return attrs
}

func TestExtensionDataDocumentResource_Metadata(t *testing.T) {
	var resp resource.MetadataResponse
	NewExtensionDataDocumentResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_extension_data_document", resp.TypeName)
}

// The service is eventually consistent: Create and Update build state from the
// write's own response and never issue a read (the strict mock has no GetDocument
// expectation, so a read would fail the test).
func TestExtensionDataDocumentResource_CreateBuildsStateFromTheWriteResponse(t *testing.T) {
	ctrl := gomock.NewController(t)
	agg, mock := extmgmtTestAggregated(ctrl)
	var sent extensionmgmtdata.Document
	mock.EXPECT().CreateDocument(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args *extensionmgmtdata.WriteDocumentArgs) (extensionmgmtdata.Document, error) {
			sent = args.Document
			assert.Equal(t, "col", *args.CollectionName)
			assert.Equal(t, "Current", *args.ScopeValue)
			return extensionmgmtdata.Document(`{"id":"server-id","__etag":1,"note":"hi"}`), nil
		},
	)
	res := extmgmtTestNewResource(t, agg)

	resp := &resource.CreateResponse{State: res.emptyState()}
	res.r.Create(context.Background(), resource.CreateRequest{
		Plan: res.plan(extmgmtTestPlanUnknowns(extmgmtTestDocAttrs(tftypes.NewValue(tftypes.String, tftypes.UnknownValue), `{"note":"hi"}`))),
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.JSONEq(t, `{"note":"hi"}`, string(sent), "no id is sent when none is configured: the service assigns one")
	var model extensionDataDocumentModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "server-id", model.DocumentID.ValueString())
	assert.Equal(t, "pub/ext/Default/Current/col/server-id", model.ID.ValueString())
	assert.Equal(t, int64(1), model.Etag.ValueInt64())
	assert.Equal(t, `{"note":"hi"}`, model.Content.ValueString())
}

func TestExtensionDataDocumentResource_CreateSendsTheConfiguredDocumentID(t *testing.T) {
	ctrl := gomock.NewController(t)
	agg, mock := extmgmtTestAggregated(ctrl)
	mock.EXPECT().CreateDocument(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args *extensionmgmtdata.WriteDocumentArgs) (extensionmgmtdata.Document, error) {
			assert.JSONEq(t, `{"n":2,"id":"mine"}`, string(args.Document))
			return extensionmgmtdata.Document(`{"id":"mine","__etag":1,"n":2}`), nil
		},
	)
	res := extmgmtTestNewResource(t, agg)
	resp := &resource.CreateResponse{State: res.emptyState()}
	res.r.Create(context.Background(), resource.CreateRequest{
		Plan: res.plan(extmgmtTestPlanUnknowns(extmgmtTestDocAttrs(extmgmtTestStr("mine"), `{"n": 2}`))),
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model extensionDataDocumentModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, `{"n": 2}`, model.Content.ValueString(), "the planned content is kept verbatim")
}

func TestExtensionDataDocumentResource_CreateErrorsAreReported(t *testing.T) {
	ctrl := gomock.NewController(t)
	agg, mock := extmgmtTestAggregated(ctrl)
	mock.EXPECT().CreateDocument(gomock.Any(), gomock.Any()).Return(nil, extmgmtTestStatusErr(http.StatusConflict))
	res := extmgmtTestNewResource(t, agg)
	resp := &resource.CreateResponse{State: res.emptyState()}
	res.r.Create(context.Background(), resource.CreateRequest{
		Plan: res.plan(extmgmtTestPlanUnknowns(extmgmtTestDocAttrs(extmgmtTestStr("dup"), `{"n":2}`))),
	}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestExtensionDataDocumentResource_UpdateReplacesWithSetAndUsesTheResponse(t *testing.T) {
	ctrl := gomock.NewController(t)
	agg, mock := extmgmtTestAggregated(ctrl)
	mock.EXPECT().SetDocument(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args *extensionmgmtdata.WriteDocumentArgs) (extensionmgmtdata.Document, error) {
			assert.JSONEq(t, `{"id":"d1","note":"new"}`, string(args.Document), "the id travels in the body, the etag is not sent")
			return extensionmgmtdata.Document(`{"id":"d1","__etag":2,"note":"new"}`), nil
		},
	)
	res := extmgmtTestNewResource(t, agg)

	plan := extmgmtTestDocAttrs(extmgmtTestStr("d1"), `{"note":"new"}`)
	plan["id"] = extmgmtTestStr("pub/ext/Default/Current/col/d1")
	plan["etag"] = tftypes.NewValue(tftypes.Number, tftypes.UnknownValue)
	resp := &resource.UpdateResponse{State: res.state(extmgmtTestStateAttrs(`{"note":"old"}`, 1))}
	res.r.Update(context.Background(), resource.UpdateRequest{
		Plan:  res.plan(plan),
		State: res.state(extmgmtTestStateAttrs(`{"note":"old"}`, 1)),
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model extensionDataDocumentModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, int64(2), model.Etag.ValueInt64())
	assert.Equal(t, `{"note":"new"}`, model.Content.ValueString())
}

func extmgmtTestRead(t *testing.T, res extmgmtTestResource, stateContent string) *resource.ReadResponse {
	t.Helper()
	st := res.state(extmgmtTestStateAttrs(stateContent, 1))
	resp := &resource.ReadResponse{State: st}
	res.r.Read(context.Background(), resource.ReadRequest{State: st}, resp)
	return resp
}

func TestExtensionDataDocumentResource_ReadKeepsConfiguredSpellingAndShowsDrift(t *testing.T) {
	ctrl := gomock.NewController(t)
	agg, mock := extmgmtTestAggregated(ctrl)
	mock.EXPECT().GetDocument(gomock.Any(), gomock.Any()).Return(extensionmgmtdata.Document(`{"id":"d1","__etag":4,"b":2,"a":1}`), nil).Times(2)
	res := extmgmtTestNewResource(t, agg)

	same := extmgmtTestRead(t, res, `{ "a": 1, "b": 2 }`)
	require.False(t, same.Diagnostics.HasError(), "%v", same.Diagnostics)
	var model extensionDataDocumentModel
	require.False(t, same.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, `{ "a": 1, "b": 2 }`, model.Content.ValueString(), "equal data keeps the configured text")
	assert.Equal(t, int64(4), model.Etag.ValueInt64())

	drifted := extmgmtTestRead(t, res, `{"a":1}`)
	require.False(t, drifted.Diagnostics.HasError())
	require.False(t, drifted.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, `{"a":1,"b":2}`, model.Content.ValueString(), "different data is shown as the service has it")
}

func TestExtensionDataDocumentResource_ReadNotFoundRemovesAndOtherErrorsFail(t *testing.T) {
	ctrl := gomock.NewController(t)
	agg, mock := extmgmtTestAggregated(ctrl)
	gomock.InOrder(
		mock.EXPECT().GetDocument(gomock.Any(), gomock.Any()).Return(nil, extmgmtTestStatusErr(http.StatusNotFound)),
		mock.EXPECT().GetDocument(gomock.Any(), gomock.Any()).Return(nil, extmgmtTestStatusErr(http.StatusForbidden)),
		mock.EXPECT().GetDocument(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom")),
	)
	res := extmgmtTestNewResource(t, agg)

	gone := extmgmtTestRead(t, res, `{"a":1}`)
	assert.False(t, gone.Diagnostics.HasError())
	assert.True(t, gone.State.Raw.IsNull(), "a 404 removes the resource from state")

	for _, name := range []string{"forbidden", "transport"} {
		resp := extmgmtTestRead(t, res, `{"a":1}`)
		assert.True(t, resp.Diagnostics.HasError(), name)
		assert.False(t, resp.State.Raw.IsNull(), "%s: an error other than 404 never removes state", name)
	}
}

func TestExtensionDataDocumentResource_Delete(t *testing.T) {
	ctrl := gomock.NewController(t)
	agg, mock := extmgmtTestAggregated(ctrl)
	gomock.InOrder(
		mock.EXPECT().DeleteDocument(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args *extensionmgmtdata.DocumentArgs) error {
			assert.Equal(t, "d1", *args.DocumentID)
			return nil
		}),
		mock.EXPECT().DeleteDocument(gomock.Any(), gomock.Any()).Return(extmgmtTestStatusErr(http.StatusNotFound)),
		mock.EXPECT().DeleteDocument(gomock.Any(), gomock.Any()).Return(extmgmtTestStatusErr(http.StatusForbidden)),
	)
	res := extmgmtTestNewResource(t, agg)
	del := func() *resource.DeleteResponse {
		resp := &resource.DeleteResponse{State: res.state(extmgmtTestStateAttrs(`{"a":1}`, 1))}
		res.r.Delete(context.Background(), resource.DeleteRequest{State: res.state(extmgmtTestStateAttrs(`{"a":1}`, 1))}, resp)
		return resp
	}
	assert.False(t, del().Diagnostics.HasError())
	assert.False(t, del().Diagnostics.HasError(), "already gone is a successful delete")
	assert.True(t, del().Diagnostics.HasError(), "any other error is reported")
}

func TestExtensionDataDocumentResource_ImportState(t *testing.T) {
	res := extmgmtTestNewResource(t, nil)
	importer := res.r.(resource.ResourceWithImportState)

	resp := &resource.ImportStateResponse{State: res.emptyState()}
	importer.ImportState(context.Background(), resource.ImportStateRequest{ID: "pub/ext/User/Me/col/d1"}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model extensionDataDocumentModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "pub", model.PublisherName.ValueString())
	assert.Equal(t, "User", model.ScopeType.ValueString())
	assert.Equal(t, "Me", model.ScopeValue.ValueString())
	assert.Equal(t, "d1", model.DocumentID.ValueString())
	assert.Equal(t, "pub/ext/User/Me/col/d1", model.ID.ValueString())

	for _, bad := range []string{"", "pub/ext/Default/Current/col", "pub/ext/Default/Current/col/d1/extra", "pub//Default/Current/col/d1"} {
		resp := &resource.ImportStateResponse{State: res.emptyState()}
		importer.ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, resp)
		assert.True(t, resp.Diagnostics.HasError(), "id %q must be refused", bad)
	}
}

func TestExtensionDataDocumentResource_NeedsAProviderClient(t *testing.T) {
	res := extmgmtTestNewResource(t, nil)
	resp := &resource.ReadResponse{State: res.state(extmgmtTestStateAttrs(`{"a":1}`, 1))}
	res.r.Read(context.Background(), resource.ReadRequest{State: res.state(extmgmtTestStateAttrs(`{"a":1}`, 1))}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestExtensionDataContentValidator(t *testing.T) {
	cases := map[string]bool{
		`{"a":1}`:              true,
		`{}`:                   true,
		`{"nested":{"b":[1]}}`: true,
		`[1,2]`:                false,
		`"text"`:               false,
		`null`:                 false,
		`{nope`:                false,
		`{"id":"x"}`:           false,
		`{"__etag":3}`:         false,
		`{"a":1} {"b":2}`:      false,
	}
	for in, ok := range cases {
		var resp validator.StringResponse
		extensionDataContentValidator{}.ValidateString(context.Background(),
			validator.StringRequest{ConfigValue: types.StringValue(in)}, &resp)
		assert.Equal(t, ok, !resp.Diagnostics.HasError(), "content %s", in)
	}
	var resp validator.StringResponse
	extensionDataContentValidator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringUnknown()}, &resp)
	assert.False(t, resp.Diagnostics.HasError(), "unknown values are not judged")
}

func TestExtensionDataSegmentValidator(t *testing.T) {
	for in, ok := range map[string]bool{"abc": true, "a b": true, "": false, "  ": false, "a/b": false} {
		var resp validator.StringResponse
		extensionDataSegmentValidator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(in)}, &resp)
		assert.Equal(t, ok, !resp.Diagnostics.HasError(), "value %q", in)
	}
}

func TestExtensionDataDocumentSplitAndContentEquality(t *testing.T) {
	doc, err := splitExtensionDataDocument(extensionmgmtdata.Document(`{"id":"d","__etag":7,"big":12345678901234567890,"html":"<a&b>"}`))
	require.NoError(t, err)
	assert.Equal(t, "d", doc.ID)
	assert.Equal(t, int64(7), doc.Etag)
	assert.Equal(t, `{"big":12345678901234567890,"html":"<a&b>"}`, doc.Content, "numbers stay exact and HTML is not escaped")

	for name, raw := range map[string]string{
		"not an object": `[1]`,
		"no id":         `{"a":1}`,
		"string etag":   `{"id":"d","__etag":"x"}`,
		"float etag":    `{"id":"d","__etag":1.5}`,
	} {
		_, err := splitExtensionDataDocument(extensionmgmtdata.Document(raw))
		assert.Error(t, err, name)
	}

	assert.True(t, extensionDataContentEqual(`{"a":1,"b":[1,2]}`, `{ "b": [1, 2], "a": 1 }`))
	assert.False(t, extensionDataContentEqual(`{"a":1}`, `{"a":2}`))
	assert.False(t, extensionDataContentEqual(`{"a":1}`, `nope`))
}
