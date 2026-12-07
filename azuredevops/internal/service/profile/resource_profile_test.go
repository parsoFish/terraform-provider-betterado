//go:build all || profile

package profile

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/require"
)

const profileResTestID = "11111111-1111-1111-1111-111111111111"

// profileResFake is a fake Profiles service: it holds one profile, applies a
// PATCH to it (visible only after `stale` further reads) and records requests.
type profileResFake struct {
	mu          sync.Mutex
	exists      bool
	displayName string
	email       string
	unconfirmed string
	country     string
	offers      *bool
	state       *string
	revision    int64
	stale       int // reads that still answer with the previous values
	patchStatus int
	getStatus   int
	pending     func()
	requests    []profileResRequest
}

type profileResRequest struct {
	Method string
	Path   string
	Body   string
}

func newProfileResFake() *profileResFake {
	offers := false
	return &profileResFake{exists: true, displayName: "Fabrikam User", email: "user@fabrikam.example", country: "GB", offers: &offers, revision: 10}
}

func (f *profileResFake) lastRequest(method string) *profileResRequest {
	for i := len(f.requests) - 1; i >= 0; i-- {
		if f.requests[i].Method == method {
			return &f.requests[i]
		}
	}
	return nil
}

func (f *profileResFake) profileJSON() string {
	core := map[string]interface{}{
		"DisplayName": map[string]interface{}{"value": f.displayName},
		"CountryName": map[string]interface{}{"value": f.country},
	}
	if f.unconfirmed != "" {
		core["UnconfirmedEmailAddress"] = map[string]interface{}{"value": f.unconfirmed}
	}
	if f.offers != nil {
		core["ContactWithOffers"] = map[string]interface{}{"value": *f.offers}
	}
	body := map[string]interface{}{
		"id": profileResTestID, "displayName": f.displayName, "emailAddress": f.email, "publicAlias": "alias",
		"revision": f.revision, "timeStamp": "2024-01-01T00:00:00Z", "coreAttributes": core,
	}
	if f.state != nil {
		body["profileState"] = *f.state
	}
	b, _ := json.Marshal(body)
	return string(b)
}

// applyPatch applies a PATCH or POST body to the fake's values.
func (f *profileResFake) applyPatch(body string) {
	var in struct {
		Core        map[string]struct{ Value json.RawMessage } `json:"coreAttributes"`
		DisplayName *string                                    `json:"displayName"`
		Email       *string                                    `json:"emailAddress"`
		Country     *string                                    `json:"countryName"`
		State       *string                                    `json:"profileState"`
	}
	_ = json.Unmarshal([]byte(body), &in)
	apply := func() {
		f.exists = true
		f.revision++
		if in.DisplayName != nil {
			f.displayName = *in.DisplayName
		}
		if in.Email != nil {
			f.email = *in.Email
		}
		if in.Country != nil {
			f.country = *in.Country
		}
		if in.State != nil {
			f.state = in.State
		}
		for key, a := range in.Core {
			var s string
			var b bool
			switch key {
			case "DisplayName":
				_ = json.Unmarshal(a.Value, &s)
				f.displayName = s
			case "EmailAddress":
				_ = json.Unmarshal(a.Value, &s)
				if f.unconfirmedMode() {
					f.unconfirmed = s
				} else {
					f.email = s
				}
			case "CountryName":
				_ = json.Unmarshal(a.Value, &s)
				f.country = s
			case "ContactWithOffers":
				_ = json.Unmarshal(a.Value, &b)
				f.offers = &b
			}
		}
		if in.State != nil {
			f.state = in.State
		}
	}
	if f.stale > 0 {
		f.pending = apply
		return
	}
	apply()
}

// unconfirmedMode is true when the fake holds a changed e-mail as unconfirmed.
func (f *profileResFake) unconfirmedMode() bool { return f.patchStatus == -1 }

func (f *profileResFake) server(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		raw, _ := io.ReadAll(r.Body)
		f.requests = append(f.requests, profileResRequest{Method: r.Method, Path: r.URL.Path, Body: string(raw)})
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodGet:
			if f.getStatus != 0 {
				w.WriteHeader(f.getStatus)
				_, _ = w.Write([]byte(`{"message":"boom"}`))
				return
			}
			if !f.exists {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"message":"gone"}`))
				return
			}
			if f.pending != nil {
				if f.stale > 0 {
					f.stale--
				}
				if f.stale == 0 {
					f.pending()
					f.pending = nil
				}
			}
			_, _ = w.Write([]byte(f.profileJSON()))
		case http.MethodPatch, http.MethodPost:
			if f.patchStatus > 0 {
				w.WriteHeader(f.patchStatus)
				_, _ = w.Write([]byte(`{"message":"refused"}`))
				return
			}
			f.applyPatch(string(raw))
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func (f *profileResFake) resource(t *testing.T) *profileResource {
	srv := f.server(t)
	return &profileResource{
		client:          &client.AggregatedClient{OrganizationURL: "https://dev.azure.com/contoso", BasicAuth: profileTestAuthHeader},
		httpClient:      srv.Client(),
		baseURLOverride: srv.URL + "/contoso",
		pollInterval:    time.Millisecond,
		pollTimeout:     500 * time.Millisecond,
	}
}

func profileResSchema(t *testing.T, r *profileResource) (resource.SchemaResponse, tftypes.Object) {
	t.Helper()
	resp := resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	objType, ok := resp.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
	require.True(t, ok)
	return resp, objType
}

// profileResValues is an object value with every attribute null except vals.
func profileResValues(objType tftypes.Object, vals map[string]tftypes.Value) tftypes.Value {
	all := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		all[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range vals {
		all[name] = v
	}
	return tftypes.NewValue(objType, all)
}

func profileStr(s string) tftypes.Value { return tftypes.NewValue(tftypes.String, s) }

// profileResCreate runs Create with the given configured values; the computed
// attributes are unknown in the plan.
func profileResCreate(t *testing.T, r *profileResource, cfg map[string]tftypes.Value) (profileResourceModel, *resource.CreateResponse) {
	t.Helper()
	sch, objType := profileResSchema(t, r)
	vals := map[string]tftypes.Value{
		"id": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "public_alias": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"revision": tftypes.NewValue(tftypes.Number, tftypes.UnknownValue), "time_stamp": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
	}
	for _, name := range []string{"display_name", "email_address", "country_name", "profile_state"} {
		vals[name] = tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
	}
	vals["contact_with_offers"] = tftypes.NewValue(tftypes.Bool, tftypes.UnknownValue)
	for k, v := range cfg {
		vals[k] = v
	}
	req := resource.CreateRequest{Plan: tfsdk.Plan{Schema: sch.Schema, Raw: profileResValues(objType, vals)}}
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(objType, nil)}}
	r.Create(context.Background(), req, resp)
	var m profileResourceModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &m).HasError())
	}
	return m, resp
}

func TestProfileResourceSchema(t *testing.T) {
	r := NewProfileResource().(*profileResource)
	sch, _ := profileResSchema(t, r)
	attrs := sch.Schema.Attributes

	for _, name := range []string{"display_name", "email_address", "country_name", "contact_with_offers", "profile_state"} {
		require.True(t, attrs[name].IsOptional() && attrs[name].IsComputed(), name)
	}
	for _, name := range []string{"language", "phone_number"} {
		require.True(t, attrs[name].IsOptional() && !attrs[name].IsComputed(), name)
	}
	for _, name := range []string{"id", "public_alias", "revision", "time_stamp"} {
		require.True(t, attrs[name].IsComputed() && !attrs[name].IsOptional(), name)
	}

	stateAttr := attrs["profile_state"].(interface{ StringValidators() []validator.String })
	for value, valid := range map[string]bool{"custom": true, "customReadOnly": true, "readOnly": true, "other": false} {
		resp := &validator.StringResponse{}
		for _, v := range stateAttr.StringValidators() {
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
		}
		require.Equal(t, valid, !resp.Diagnostics.HasError(), value)
	}

	meta := resource.MetadataResponse{}
	r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	require.Equal(t, "betterado_profile", meta.TypeName)
}

func TestProfileResourceCreateWritesConfiguredSettings(t *testing.T) {
	f := newProfileResFake()
	r := f.resource(t)
	m, resp := profileResCreate(t, r, map[string]tftypes.Value{
		"display_name":        profileStr("Contoso Web"),
		"country_name":        profileStr("AU"),
		"contact_with_offers": tftypes.NewValue(tftypes.Bool, true),
		"language":            profileStr("en-US"),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	patch := f.lastRequest(http.MethodPatch)
	require.NotNil(t, patch)
	require.Equal(t, "/contoso/_apis/profile/profiles/me", patch.Path)
	var body struct {
		Core map[string]struct {
			Descriptor struct{ AttributeName, ContainerName string }
			Value      interface{}
		} `json:"coreAttributes"`
	}
	require.NoError(t, json.Unmarshal([]byte(patch.Body), &body))
	require.Equal(t, "Contoso Web", body.Core["DisplayName"].Value)
	require.Equal(t, "DisplayName", body.Core["DisplayName"].Descriptor.AttributeName)
	require.Equal(t, "AU", body.Core["CountryName"].Value)
	require.Equal(t, true, body.Core["ContactWithOffers"].Value)
	require.Equal(t, "en-US", body.Core["Language"].Value)
	// Only what is configured is sent.
	require.NotContains(t, body.Core, "EmailAddress")
	require.NotContains(t, patch.Body, "profileState")
	require.Nil(t, f.lastRequest(http.MethodPost))

	require.Equal(t, profileResTestID, m.ID.ValueString())
	require.Equal(t, "Contoso Web", m.DisplayName.ValueString())
	require.Equal(t, "AU", m.CountryName.ValueString())
	require.True(t, m.ContactWithOffers.ValueBool())
	require.Equal(t, "en-US", m.Language.ValueString())
	// Not configured: the server's value, or null where it has none.
	require.Equal(t, "user@fabrikam.example", m.EmailAddress.ValueString())
	require.True(t, m.ProfileState.IsNull())
	require.True(t, m.PhoneNumber.IsNull())
	require.Equal(t, int64(11), m.Revision.ValueInt64())
}

func TestProfileResourceCreateWithNothingConfiguredWritesNothing(t *testing.T) {
	f := newProfileResFake()
	m, resp := profileResCreate(t, f.resource(t), nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Nil(t, f.lastRequest(http.MethodPatch))
	require.Nil(t, f.lastRequest(http.MethodPost))
	require.Equal(t, "Fabrikam User", m.DisplayName.ValueString())
	require.Equal(t, "GB", m.CountryName.ValueString())
	require.False(t, m.ContactWithOffers.ValueBool())
	require.False(t, m.ContactWithOffers.IsNull())
}

func TestProfileResourceCreateWaitsForAStaleRead(t *testing.T) {
	f := newProfileResFake()
	f.stale = 3
	r := f.resource(t)
	m, resp := profileResCreate(t, r, map[string]tftypes.Value{"display_name": profileStr("Contoso Web")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, "Contoso Web", m.DisplayName.ValueString())
	gets := 0
	for _, req := range f.requests {
		if req.Method == http.MethodGet {
			gets++
		}
	}
	require.GreaterOrEqual(t, gets, 4, "a read that still showed the old name must be retried")
	// The revision is the one the confirming read returned, not the stale one.
	require.Equal(t, int64(11), m.Revision.ValueInt64())
}

func TestProfileResourceCreateTimesOutWhenTheWriteNeverShows(t *testing.T) {
	f := newProfileResFake()
	f.stale = 1 << 30
	_, resp := profileResCreate(t, f.resource(t), map[string]tftypes.Value{"display_name": profileStr("Contoso Web")})
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "display_name")
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
}

func TestProfileResourceCreateEmailAwaitingConfirmationIsAccepted(t *testing.T) {
	f := newProfileResFake()
	f.patchStatus = -1 // the fake holds a changed e-mail as unconfirmed
	m, resp := profileResCreate(t, f.resource(t), map[string]tftypes.Value{"email_address": profileStr("new@contoso.example")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, "new@contoso.example", m.EmailAddress.ValueString())
	require.Equal(t, "new@contoso.example", f.unconfirmed)
}

func TestProfileResourceCreateRefusedWriteIsAnError(t *testing.T) {
	f := newProfileResFake()
	f.patchStatus = http.StatusMethodNotAllowed
	_, resp := profileResCreate(t, f.resource(t), map[string]tftypes.Value{"display_name": profileStr("Contoso Web")})
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "405")
}

func TestProfileResourceCreateWithoutAProfilePostsACreateContext(t *testing.T) {
	f := newProfileResFake()
	f.exists = false
	m, resp := profileResCreate(t, f.resource(t), map[string]tftypes.Value{
		"display_name": profileStr("Contoso Web"),
		"country_name": profileStr("AU"),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	post := f.lastRequest(http.MethodPost)
	require.NotNil(t, post)
	require.Equal(t, "/contoso/_apis/profile/profiles", post.Path)
	require.JSONEq(t, `{"displayName":"Contoso Web","countryName":"AU"}`, post.Body)
	require.Equal(t, "Contoso Web", m.DisplayName.ValueString())
}

func TestProfileResourceCreateWithoutAProfileAndNoSettingsIsAnError(t *testing.T) {
	f := newProfileResFake()
	f.exists = false
	_, resp := profileResCreate(t, f.resource(t), nil)
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Profile not found")
}

func TestProfileResourceUpdateSendsOnlyChangedSettings(t *testing.T) {
	f := newProfileResFake()
	r := f.resource(t)
	sch, objType := profileResSchema(t, r)

	known := map[string]tftypes.Value{
		"id": profileStr(profileResTestID), "display_name": profileStr("Fabrikam User"), "email_address": profileStr("user@fabrikam.example"),
		"country_name": profileStr("GB"), "contact_with_offers": tftypes.NewValue(tftypes.Bool, false), "public_alias": profileStr("alias"),
		"revision": tftypes.NewValue(tftypes.Number, 10), "time_stamp": profileStr("2024-01-01T00:00:00Z"),
	}
	planVals := map[string]tftypes.Value{}
	for k, v := range known {
		planVals[k] = v
	}
	planVals["display_name"] = profileStr("Contoso Web")
	planVals["revision"] = tftypes.NewValue(tftypes.Number, tftypes.UnknownValue)
	planVals["time_stamp"] = tftypes.NewValue(tftypes.String, tftypes.UnknownValue)

	req := resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: sch.Schema, Raw: profileResValues(objType, planVals)},
		State: tfsdk.State{Schema: sch.Schema, Raw: profileResValues(objType, known)},
	}
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: sch.Schema, Raw: profileResValues(objType, known)}}
	r.Update(context.Background(), req, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	patch := f.lastRequest(http.MethodPatch)
	require.NotNil(t, patch)
	require.Contains(t, patch.Body, "Contoso Web")
	require.NotContains(t, patch.Body, "CountryName")
	require.NotContains(t, patch.Body, "EmailAddress")
	require.NotContains(t, patch.Body, "ContactWithOffers")

	var m profileResourceModel
	require.False(t, resp.State.Get(context.Background(), &m).HasError())
	require.Equal(t, "Contoso Web", m.DisplayName.ValueString())
	require.Equal(t, int64(11), m.Revision.ValueInt64())
}

func profileResRead(t *testing.T, r *profileResource, vals map[string]tftypes.Value) (profileResourceModel, *resource.ReadResponse) {
	t.Helper()
	sch, objType := profileResSchema(t, r)
	state := tfsdk.State{Schema: sch.Schema, Raw: profileResValues(objType, vals)}
	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	var m profileResourceModel
	if !resp.Diagnostics.HasError() && !resp.State.Raw.IsNull() {
		require.False(t, resp.State.Get(context.Background(), &m).HasError())
	}
	return m, resp
}

func TestProfileResourceReadReportsDrift(t *testing.T) {
	f := newProfileResFake()
	f.displayName = "Changed Elsewhere"
	m, resp := profileResRead(t, f.resource(t), map[string]tftypes.Value{
		"id": profileStr(profileResTestID), "display_name": profileStr("Fabrikam User"), "language": profileStr("en-US"),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, "Changed Elsewhere", m.DisplayName.ValueString())
	// Language is never returned: the stored value stays.
	require.Equal(t, "en-US", m.Language.ValueString())
	require.Equal(t, "/contoso/_apis/profile/profiles/"+profileResTestID, f.requests[0].Path)
}

func TestProfileResourceReadKeepsEmailAwaitingConfirmation(t *testing.T) {
	f := newProfileResFake()
	f.unconfirmed = "new@contoso.example"
	m, resp := profileResRead(t, f.resource(t), map[string]tftypes.Value{
		"id": profileStr(profileResTestID), "email_address": profileStr("new@contoso.example"),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, "new@contoso.example", m.EmailAddress.ValueString())

	// Once the server shows another address and none pending, that is drift.
	f.unconfirmed = ""
	m, resp = profileResRead(t, f.resource(t), map[string]tftypes.Value{
		"id": profileStr(profileResTestID), "email_address": profileStr("new@contoso.example"),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, "user@fabrikam.example", m.EmailAddress.ValueString())
}

func TestProfileResourceReadNotFoundRemovesTheResource(t *testing.T) {
	f := newProfileResFake()
	f.exists = false
	_, resp := profileResRead(t, f.resource(t), map[string]tftypes.Value{"id": profileStr(profileResTestID)})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.True(t, resp.State.Raw.IsNull())
}

func TestProfileResourceReadOtherErrorIsNotTreatedAsGone(t *testing.T) {
	f := newProfileResFake()
	f.getStatus = http.StatusInternalServerError
	_, resp := profileResRead(t, f.resource(t), map[string]tftypes.Value{"id": profileStr(profileResTestID)})
	require.True(t, resp.Diagnostics.HasError())
	require.False(t, resp.State.Raw.IsNull())
}

func TestProfileResourceDeleteSendsNothing(t *testing.T) {
	f := newProfileResFake()
	r := f.resource(t)
	r.Delete(context.Background(), resource.DeleteRequest{}, &resource.DeleteResponse{})
	require.Empty(t, f.requests)
}

func TestProfileResourceImportState(t *testing.T) {
	r := NewProfileResource().(*profileResource)
	sch, objType := profileResSchema(t, r)
	for id, valid := range map[string]bool{"me": true, profileResTestID: true, "someone": false, "": false} {
		resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: sch.Schema, Raw: profileResValues(objType, nil)}}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
		require.Equal(t, valid, !resp.Diagnostics.HasError(), "id %q", id)
		if valid {
			var got types.String
			require.False(t, resp.State.GetAttribute(context.Background(), profileResPathID(), &got).HasError())
			require.Equal(t, id, got.ValueString())
		}
	}
}

func TestProfileWritePayloads(t *testing.T) {
	display, offers, state := "Contoso Web", true, "custom"
	w := profileWrite{DisplayName: &display, ContactWithOffers: &offers, ProfileState: &state}
	patch, err := profilePatchBody(w)
	require.NoError(t, err)
	require.True(t, strings.Contains(string(patch), `"profileState":"custom"`))
	create, err := profileCreateBody(w)
	require.NoError(t, err)
	require.JSONEq(t, `{"displayName":"Contoso Web","contactWithOffers":true,"profileState":"custom"}`, string(create))
	require.True(t, profileWrite{}.empty())
	require.False(t, w.empty())
}

func profileResPathID() path.Path { return path.Root("id") }
