//go:build all || extensionmanagement

package extensionmanagement

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/extensionmanagement"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/extensionmgmtdata"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func extmgmtTestAttr(t *testing.T, resp *datasource.ReadResponse, name string, target interface{}) {
	t.Helper()
	diags := resp.State.GetAttribute(context.Background(), path.Root(name), target)
	require.False(t, diags.HasError(), "%s: %v", name, diags)
}

func extmgmtTestCollectionConfig() map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"publisher_name":  extmgmtTestStr("pub"),
		"extension_name":  extmgmtTestStr("ext"),
		"collection_name": extmgmtTestStr("col"),
	}
}

func TestExtensionDataDocumentDataSource_ReadDefaultsTheScope(t *testing.T) {
	ctrl := gomock.NewController(t)
	agg, mock := extmgmtTestAggregated(ctrl)
	mock.EXPECT().GetDocument(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args *extensionmgmtdata.DocumentArgs) (extensionmgmtdata.Document, error) {
			assert.Equal(t, "Default", *args.ScopeType)
			assert.Equal(t, "Current", *args.ScopeValue)
			assert.Equal(t, "d1", *args.DocumentID)
			return extensionmgmtdata.Document(`{"id":"d1","__etag":5,"b":2,"a":1}`), nil
		},
	)
	cfg := extmgmtTestCollectionConfig()
	cfg["document_id"] = extmgmtTestStr("d1")
	resp := extmgmtTestReadDataSource(t, NewExtensionDataDocumentDataSource(), agg, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var id, content, scopeType, scopeValue string
	var etag int64
	extmgmtTestAttr(t, resp, "id", &id)
	extmgmtTestAttr(t, resp, "content", &content)
	extmgmtTestAttr(t, resp, "etag", &etag)
	extmgmtTestAttr(t, resp, "scope_type", &scopeType)
	extmgmtTestAttr(t, resp, "scope_value", &scopeValue)
	assert.Equal(t, "pub/ext/Default/Current/col/d1", id)
	assert.Equal(t, `{"a":1,"b":2}`, content)
	assert.Equal(t, int64(5), etag)
	assert.Equal(t, "Default", scopeType)
	assert.Equal(t, "Current", scopeValue)
}

func TestExtensionDataDocumentDataSource_ReadErrors(t *testing.T) {
	ctrl := gomock.NewController(t)
	agg, mock := extmgmtTestAggregated(ctrl)
	mock.EXPECT().GetDocument(gomock.Any(), gomock.Any()).Return(nil, extmgmtTestStatusErr(http.StatusNotFound))
	cfg := extmgmtTestCollectionConfig()
	cfg["document_id"] = extmgmtTestStr("missing")
	resp := extmgmtTestReadDataSource(t, NewExtensionDataDocumentDataSource(), agg, cfg)
	assert.True(t, resp.Diagnostics.HasError(), "a missing document is an error for a data source")

	mock.EXPECT().GetDocument(gomock.Any(), gomock.Any()).Return(extensionmgmtdata.Document(`[1]`), nil)
	resp = extmgmtTestReadDataSource(t, NewExtensionDataDocumentDataSource(), agg, cfg)
	assert.True(t, resp.Diagnostics.HasError(), "a payload that is not an object is an error")

	resp = extmgmtTestReadDataSource(t, NewExtensionDataDocumentDataSource(), nil, cfg)
	assert.True(t, resp.Diagnostics.HasError(), "an unconfigured provider is reported")
}

func TestExtensionDataCollectionDataSource_ReadListsDocumentsSortedByID(t *testing.T) {
	ctrl := gomock.NewController(t)
	agg, mock := extmgmtTestAggregated(ctrl)
	mock.EXPECT().ListDocuments(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args *extensionmgmtdata.CollectionArgs) ([]extensionmgmtdata.Document, error) {
			assert.Equal(t, "col", *args.CollectionName)
			return []extensionmgmtdata.Document{
				extensionmgmtdata.Document(`{"id":"b","__etag":2,"v":"two"}`),
				extensionmgmtdata.Document(`{"id":"a","__etag":1,"v":"one"}`),
			}, nil
		},
	)
	resp := extmgmtTestReadDataSource(t, NewExtensionDataCollectionDataSource(), agg, extmgmtTestCollectionConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var id string
	extmgmtTestAttr(t, resp, "id", &id)
	assert.Equal(t, "pub/ext/Default/Current/col", id, "a collection id has no trailing document segment")
	var docs []struct {
		DocumentID string `tfsdk:"document_id"`
		Etag       int64  `tfsdk:"etag"`
		Content    string `tfsdk:"content"`
	}
	extmgmtTestAttr(t, resp, "documents", &docs)
	require.Len(t, docs, 2)
	assert.Equal(t, "a", docs[0].DocumentID)
	assert.Equal(t, `{"v":"one"}`, docs[0].Content)
	assert.Equal(t, int64(2), docs[1].Etag)
}

func TestExtensionDataCollectionDataSource_EmptyAndErrors(t *testing.T) {
	ctrl := gomock.NewController(t)
	agg, mock := extmgmtTestAggregated(ctrl)
	gomock.InOrder(
		mock.EXPECT().ListDocuments(gomock.Any(), gomock.Any()).Return([]extensionmgmtdata.Document{}, nil),
		mock.EXPECT().ListDocuments(gomock.Any(), gomock.Any()).Return(nil, extmgmtTestStatusErr(http.StatusNotFound)),
		mock.EXPECT().ListDocuments(gomock.Any(), gomock.Any()).Return([]extensionmgmtdata.Document{extensionmgmtdata.Document(`{"v":1}`)}, nil),
	)
	resp := extmgmtTestReadDataSource(t, NewExtensionDataCollectionDataSource(), agg, extmgmtTestCollectionConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var docs []map[string]interface{}
	extmgmtTestAttr(t, resp, "documents", &docs)
	assert.Empty(t, docs)

	resp = extmgmtTestReadDataSource(t, NewExtensionDataCollectionDataSource(), agg, extmgmtTestCollectionConfig())
	assert.True(t, resp.Diagnostics.HasError(), "a missing collection is an error")
	resp = extmgmtTestReadDataSource(t, NewExtensionDataCollectionDataSource(), agg, extmgmtTestCollectionConfig())
	assert.True(t, resp.Diagnostics.HasError(), "a document without an id is an error")
}

func TestExtensionAuditLogDataSource_Read(t *testing.T) {
	ctrl := gomock.NewController(t)
	agg, mock := extmgmtTestAggregated(ctrl)
	date := azuredevops.Time{Time: time.Date(2025, 6, 7, 3, 55, 51, 640000000, time.UTC)}
	action, by, name := "I", "u1", "Ursula"
	entries := []extensionmanagement.ExtensionAuditLogEntry{
		{AuditAction: &action, AuditDate: &date, UpdatedBy: &webapi.IdentityRef{Id: &by, DisplayName: &name}},
		{AuditAction: extmgmtTestPtr("U")},
	}
	gomock.InOrder(
		mock.EXPECT().GetAuditLog(gomock.Any(), gomock.Any()).Return(&extensionmanagement.ExtensionAuditLog{Entries: &entries}, nil),
		mock.EXPECT().GetAuditLog(gomock.Any(), gomock.Any()).Return(&extensionmanagement.ExtensionAuditLog{}, nil),
		mock.EXPECT().GetAuditLog(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom")),
	)
	cfg := map[string]tftypes.Value{"publisher_name": extmgmtTestStr("pub"), "extension_name": extmgmtTestStr("ext")}

	resp := extmgmtTestReadDataSource(t, NewExtensionAuditLogDataSource(), agg, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	type auditEntry struct {
		Action string `tfsdk:"audit_action"`
		Date   string `tfsdk:"audit_date"`
		Cmt    string `tfsdk:"comment"`
		ByID   string `tfsdk:"updated_by_id"`
		ByName string `tfsdk:"updated_by_display_name"`
	}
	var got []auditEntry
	extmgmtTestAttr(t, resp, "entries", &got)
	require.Len(t, got, 2)
	assert.Equal(t, "I", got[0].Action)
	assert.Equal(t, "2025-06-07T03:55:51.64Z", got[0].Date)
	assert.Equal(t, "u1", got[0].ByID)
	assert.Equal(t, "Ursula", got[0].ByName)
	assert.Equal(t, "", got[1].ByID, "a missing identity is empty, not a crash")
	var id string
	extmgmtTestAttr(t, resp, "id", &id)
	assert.Equal(t, "pub/ext", id)

	resp = extmgmtTestReadDataSource(t, NewExtensionAuditLogDataSource(), agg, cfg)
	require.False(t, resp.Diagnostics.HasError(), "a built-in extension has no entries: %v", resp.Diagnostics)
	extmgmtTestAttr(t, resp, "entries", &got)
	assert.Empty(t, got)

	resp = extmgmtTestReadDataSource(t, NewExtensionAuditLogDataSource(), agg, cfg)
	assert.True(t, resp.Diagnostics.HasError())
}

func extmgmtTestPtr(s string) *string { return &s }

func TestExtensionAuthorizationDataSource_Read(t *testing.T) {
	ctrl := gomock.NewController(t)
	agg, mock := extmgmtTestAggregated(ctrl)
	reg := uuid.MustParse("a71342af-7fec-439b-b797-b5fef5ffac25")
	scopes := []string{"vso.work", "vso.code"}
	gomock.InOrder(
		mock.EXPECT().GetAuthorization(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args *extensionmgmtdata.AuthorizationArgs) (*extensionmanagement.ExtensionAuthorization, error) {
				assert.Equal(t, reg.String(), *args.RegistrationID)
				return &extensionmanagement.ExtensionAuthorization{Id: &reg, Scopes: &scopes}, nil
			},
		),
		mock.EXPECT().GetAuthorization(gomock.Any(), gomock.Any()).Return(&extensionmanagement.ExtensionAuthorization{}, nil),
		mock.EXPECT().GetAuthorization(gomock.Any(), gomock.Any()).Return(nil, extmgmtTestStatusErr(http.StatusNotFound)),
	)
	cfg := map[string]tftypes.Value{
		"publisher_name":  extmgmtTestStr("pub"),
		"extension_name":  extmgmtTestStr("ext"),
		"registration_id": extmgmtTestStr(reg.String()),
	}
	resp := extmgmtTestReadDataSource(t, NewExtensionAuthorizationDataSource(), agg, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got []string
	var id string
	extmgmtTestAttr(t, resp, "scopes", &got)
	extmgmtTestAttr(t, resp, "id", &id)
	assert.Equal(t, scopes, got)
	assert.Equal(t, reg.String(), id)

	resp = extmgmtTestReadDataSource(t, NewExtensionAuthorizationDataSource(), agg, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	extmgmtTestAttr(t, resp, "scopes", &got)
	extmgmtTestAttr(t, resp, "id", &id)
	assert.Empty(t, got)
	assert.Equal(t, reg.String(), id, "the id falls back to the registration id")

	resp = extmgmtTestReadDataSource(t, NewExtensionAuthorizationDataSource(), agg, cfg)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestExtensionPolicyDataSource_Read(t *testing.T) {
	ctrl := gomock.NewController(t)
	agg, mock := extmgmtTestAggregated(ctrl)
	policy := &extmgmtPolicyFixture
	gomock.InOrder(
		mock.EXPECT().GetPolicy(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args *extensionmgmtdata.PolicyArgs) (*extensionmgmtdata.ExtensionPolicy, error) {
				assert.Equal(t, "me", *args.UserID, "the caller is the default")
				return policy, nil
			},
		),
		mock.EXPECT().GetPolicy(gomock.Any(), gomock.Any()).Return(&extensionmgmtdata.ExtensionPolicy{}, nil),
		mock.EXPECT().GetPolicy(gomock.Any(), gomock.Any()).Return(nil, extmgmtTestStatusErr(http.StatusUnauthorized)),
	)
	resp := extmgmtTestReadDataSource(t, NewExtensionPolicyDataSource(), agg, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var id, userID, name, install, request string
	extmgmtTestAttr(t, resp, "id", &id)
	extmgmtTestAttr(t, resp, "user_id", &userID)
	extmgmtTestAttr(t, resp, "display_name", &name)
	extmgmtTestAttr(t, resp, "install_permission", &install)
	extmgmtTestAttr(t, resp, "request_permission", &request)
	assert.Equal(t, "guid-1", id)
	assert.Equal(t, "me", userID, "the configured value is kept, the resolved id is in id")
	assert.Equal(t, "Dee", name)
	assert.Equal(t, "all", install)
	assert.Equal(t, "none", request)

	resp = extmgmtTestReadDataSource(t, NewExtensionPolicyDataSource(), agg, map[string]tftypes.Value{"user_id": extmgmtTestStr("someone")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	extmgmtTestAttr(t, resp, "id", &id)
	assert.Equal(t, "someone", id, "the id falls back to the requested user")

	resp = extmgmtTestReadDataSource(t, NewExtensionPolicyDataSource(), agg, nil)
	assert.True(t, resp.Diagnostics.HasError())
}

var extmgmtPolicyFixture = extensionmgmtdata.ExtensionPolicy{
	UserID:      extmgmtTestPtr("guid-1"),
	DisplayName: extmgmtTestPtr("Dee"),
	Permissions: &extensionmgmtdata.ExtensionPolicyPermissions{Install: extmgmtTestPtr("all"), Request: extmgmtTestPtr("none")},
}

func TestExtensionRequestsDataSource_Read(t *testing.T) {
	ctrl := gomock.NewController(t)
	agg, mock := extmgmtTestAggregated(ctrl)
	state := extensionmanagement.ExtensionRequestStateValues.Rejected
	requested := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	count := 1
	by, byName := "u1", "Una"
	list := []extensionmanagement.RequestedExtension{{
		PublisherName: extmgmtTestPtr("pub"), ExtensionName: extmgmtTestPtr("ext"), PublisherDisplayName: extmgmtTestPtr("Pub"), RequestCount: &count,
		ExtensionRequests: &[]extensionmanagement.ExtensionRequest{{
			RequestState: &state, RequestDate: &azuredevops.Time{Time: requested}, RequestMessage: extmgmtTestPtr("please"),
			RequestedBy: &webapi.IdentityRef{Id: &by, DisplayName: &byName}, RejectMessage: extmgmtTestPtr("no"),
		}},
	}}
	gomock.InOrder(
		mock.EXPECT().GetRequestedExtensions(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args *extensionmgmtdata.RequestedExtensionsArgs) ([]extensionmanagement.RequestedExtension, error) {
				assert.Nil(t, args.PublisherName)
				return list, nil
			},
		),
		mock.EXPECT().GetRequestedExtensions(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args *extensionmgmtdata.RequestedExtensionsArgs) ([]extensionmanagement.RequestedExtension, error) {
				assert.Equal(t, "pub", *args.PublisherName)
				assert.Equal(t, "ext", *args.ExtensionName)
				return []extensionmanagement.RequestedExtension{}, nil
			},
		),
		mock.EXPECT().GetRequestedExtensions(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom")),
	)

	resp := extmgmtTestReadDataSource(t, NewExtensionRequestsDataSource(), agg, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var id string
	extmgmtTestAttr(t, resp, "id", &id)
	assert.Equal(t, "all", id)
	var got []struct {
		PublisherName string `tfsdk:"publisher_name"`
		RequestCount  int64  `tfsdk:"request_count"`
		Requests      []struct {
			State       string `tfsdk:"request_state"`
			Date        string `tfsdk:"request_date"`
			ByID        string `tfsdk:"requested_by_id"`
			ByName      string `tfsdk:"requested_by_display_name"`
			Message     string `tfsdk:"request_message"`
			ResolveDate string `tfsdk:"resolve_date"`
			Reject      string `tfsdk:"reject_message"`
			ResolvedBy  string `tfsdk:"resolved_by_id"`
			ResolvedNm  string `tfsdk:"resolved_by_display_name"`
		} `tfsdk:"requests"`
		ExtensionName string `tfsdk:"extension_name"`
		PublisherDisp string `tfsdk:"publisher_display_name"`
	}
	extmgmtTestAttr(t, resp, "requested_extensions", &got)
	require.Len(t, got, 1)
	assert.Equal(t, int64(1), got[0].RequestCount)
	require.Len(t, got[0].Requests, 1)
	r := got[0].Requests[0]
	assert.Equal(t, "rejected", r.State)
	assert.Equal(t, "2026-01-02T03:04:05Z", r.Date)
	assert.Equal(t, "Una", r.ByName)
	assert.Equal(t, "no", r.Reject)
	assert.Equal(t, "", r.ResolveDate)

	resp = extmgmtTestReadDataSource(t, NewExtensionRequestsDataSource(), agg, map[string]tftypes.Value{
		"publisher_name": extmgmtTestStr("pub"), "extension_name": extmgmtTestStr("ext"),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	extmgmtTestAttr(t, resp, "id", &id)
	assert.Equal(t, "pub/ext", id)
	extmgmtTestAttr(t, resp, "requested_extensions", &got)
	assert.Empty(t, got)

	resp = extmgmtTestReadDataSource(t, NewExtensionRequestsDataSource(), agg, nil)
	assert.True(t, resp.Diagnostics.HasError())
}

// A filter names an extension by publisher and name together; one alone is refused at validation.
func TestExtensionRequestsDataSource_FilterNeedsBothNames(t *testing.T) {
	ctx := context.Background()
	ds := NewExtensionRequestsDataSource()
	var sr datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &sr)
	obj := sr.Schema.Type().TerraformType(ctx).(tftypes.Object)

	validators := ds.(datasource.DataSourceWithConfigValidators).ConfigValidators(ctx)
	require.Len(t, validators, 1)
	for name, tc := range map[string]struct {
		cfg map[string]tftypes.Value
		bad bool
	}{
		"none":      {nil, false},
		"both":      {map[string]tftypes.Value{"publisher_name": extmgmtTestStr("p"), "extension_name": extmgmtTestStr("e")}, false},
		"publisher": {map[string]tftypes.Value{"publisher_name": extmgmtTestStr("p")}, true},
		"extension": {map[string]tftypes.Value{"extension_name": extmgmtTestStr("e")}, true},
	} {
		var resp datasource.ValidateConfigResponse
		validators[0].ValidateDataSource(ctx, datasource.ValidateConfigRequest{
			Config: tfsdk.Config{Schema: sr.Schema, Raw: extmgmtTestObjectValue(obj, tc.cfg)},
		}, &resp)
		assert.Equal(t, tc.bad, resp.Diagnostics.HasError(), name)
	}
}
