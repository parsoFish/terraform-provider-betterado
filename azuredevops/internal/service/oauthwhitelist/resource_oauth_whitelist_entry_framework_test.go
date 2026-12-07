//go:build all || oauthwhitelist

package oauthwhitelist

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/oauthwhitelist"
	"github.com/stretchr/testify/require"
)

const oauthWhitelistTestEntryJSON = `{"clientId":"11111111-2222-3333-4444-555555555555","note":"Contoso Web"}`

func oauthWhitelistTestPlan(entry string) oauthWhitelistEntryModel {
	return oauthWhitelistEntryModel{ID: types.StringUnknown(), Entry: types.StringValue(entry), ServerEntry: types.StringUnknown()}
}

func oauthWhitelistTestState(t *testing.T, entry string) oauthWhitelistEntryModel {
	t.Helper()
	want := oauthWhitelistTestEntry(t, entry)
	canonical, err := oauthWhitelistCanonical(want)
	require.NoError(t, err)
	state, err := oauthWhitelistStateFrom(entry, canonical, want)
	require.NoError(t, err)
	return state
}

func TestOAuthWhitelistEntryCreateWaitsOutStaleReads(t *testing.T) {
	f := &oauthWhitelistFake{staleReads: 3}
	resp, got := oauthWhitelistTestCreate(t, resource.Resource(oauthWhitelistTestResource(f)), oauthWhitelistTestPlan(oauthWhitelistTestEntryJSON))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, f.created, 1)
	require.Equal(t, "Contoso Web", f.created[0]["note"])
	require.Equal(t, oauthWhitelistTestEntryJSON, got.Entry.ValueString(), "the configured text is kept as written")
	require.Equal(t, oauthWhitelistEntryID(`{"clientId":"11111111-2222-3333-4444-555555555555","note":"Contoso Web"}`), got.ID.ValueString())
	require.JSONEq(t, oauthWhitelistTestEntryJSON, got.ServerEntry.ValueString())
}

func TestOAuthWhitelistEntryCreateStateFromTheWritesAnswer(t *testing.T) {
	f := &oauthWhitelistFake{}
	answer := oauthWhitelistTestEntry(t, `{"clientId":"11111111-2222-3333-4444-555555555555","note":"Contoso Web","id":"entry-7"}`)
	f.answer = &answer
	resp, got := oauthWhitelistTestCreate(t, resource.Resource(oauthWhitelistTestResource(f)), oauthWhitelistTestPlan(oauthWhitelistTestEntryJSON))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Contains(t, got.ServerEntry.ValueString(), `"id":"entry-7"`, "server_entry is the entry the write answered with")
}

func TestOAuthWhitelistEntryCreateTimesOutWhenNeverListed(t *testing.T) {
	f := &oauthWhitelistFake{staleReads: 1 << 20}
	r := oauthWhitelistTestResource(f)
	r.settle.timeout = 30 * time.Millisecond
	resp, _ := oauthWhitelistTestCreate(t, resource.Resource(r), oauthWhitelistTestPlan(oauthWhitelistTestEntryJSON))
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
}

func TestOAuthWhitelistEntryCreateRefusesAnEntryAlreadyListed(t *testing.T) {
	f := &oauthWhitelistFake{list: []oauthwhitelist.Entry{oauthWhitelistTestEntry(t, `{"clientId":"11111111-2222-3333-4444-555555555555","note":"x","added":true}`)}}
	resp, _ := oauthWhitelistTestCreate(t, resource.Resource(oauthWhitelistTestResource(f)), oauthWhitelistTestPlan(oauthWhitelistTestEntryJSON))
	require.False(t, resp.Diagnostics.HasError(), "a different note is another entry")

	f = &oauthWhitelistFake{list: []oauthwhitelist.Entry{oauthWhitelistTestEntry(t, `{"clientId":"11111111-2222-3333-4444-555555555555","note":"Contoso Web","added":true}`)}}
	resp, _ = oauthWhitelistTestCreate(t, resource.Resource(oauthWhitelistTestResource(f)), oauthWhitelistTestPlan(oauthWhitelistTestEntryJSON))
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "already whitelisted")
	require.Empty(t, f.created, "nothing is written when the entry is already listed")
}

func TestOAuthWhitelistEntryCreateSurfacesErrors(t *testing.T) {
	for name, f := range map[string]*oauthWhitelistFake{
		"write": {createErr: oauthWhitelistTestStatusError(http.StatusForbidden)},
		"list":  {listErr: oauthWhitelistTestStatusError(http.StatusInternalServerError)},
	} {
		t.Run(name, func(t *testing.T) {
			resp, _ := oauthWhitelistTestCreate(t, resource.Resource(oauthWhitelistTestResource(f)), oauthWhitelistTestPlan(oauthWhitelistTestEntryJSON))
			require.True(t, resp.Diagnostics.HasError())
		})
	}
}

func TestOAuthWhitelistEntryCreateRejectsAnEntryThatIsNotAnObject(t *testing.T) {
	f := &oauthWhitelistFake{}
	for _, bad := range []string{`[]`, `"x"`, `{}`, `not json`} {
		resp, _ := oauthWhitelistTestCreate(t, resource.Resource(oauthWhitelistTestResource(f)), oauthWhitelistTestPlan(bad))
		require.True(t, resp.Diagnostics.HasError(), bad)
	}
	require.Empty(t, f.created)
}

func TestOAuthWhitelistEntryReadKeepsTheConfiguredTextAndTakesTheServersEntry(t *testing.T) {
	f := &oauthWhitelistFake{list: []oauthwhitelist.Entry{
		oauthWhitelistTestEntry(t, `{"clientId":"other"}`),
		oauthWhitelistTestEntry(t, `{"ClientId":"11111111-2222-3333-4444-555555555555","note":"contoso web","id":"entry-7"}`),
	}}
	state := oauthWhitelistTestState(t, oauthWhitelistTestEntryJSON)
	resp, got := oauthWhitelistTestRead(t, resource.Resource(oauthWhitelistTestResource(f)), state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, state.Entry.ValueString(), got.Entry.ValueString())
	require.Equal(t, state.ID.ValueString(), got.ID.ValueString())
	require.Contains(t, got.ServerEntry.ValueString(), `"id":"entry-7"`)
}

func TestOAuthWhitelistEntryReadRemovesWhenNotListed(t *testing.T) {
	f := &oauthWhitelistFake{list: []oauthwhitelist.Entry{oauthWhitelistTestEntry(t, `{"clientId":"other"}`)}}
	resp, _ := oauthWhitelistTestRead(t, resource.Resource(oauthWhitelistTestResource(f)), oauthWhitelistTestState(t, oauthWhitelistTestEntryJSON))
	require.False(t, resp.Diagnostics.HasError())
	require.True(t, resp.State.Raw.IsNull(), "an entry removed outside Terraform leaves the state")
}

func TestOAuthWhitelistEntryReadRemovesWhenTheListRouteIsGone(t *testing.T) {
	f := &oauthWhitelistFake{listErr: oauthWhitelistTestStatusError(http.StatusNotFound)}
	resp, _ := oauthWhitelistTestRead(t, resource.Resource(oauthWhitelistTestResource(f)), oauthWhitelistTestState(t, oauthWhitelistTestEntryJSON))
	require.False(t, resp.Diagnostics.HasError())
	require.True(t, resp.State.Raw.IsNull())
}

func TestOAuthWhitelistEntryReadReturnsOtherErrors(t *testing.T) {
	f := &oauthWhitelistFake{listErr: oauthWhitelistTestStatusError(http.StatusInternalServerError)}
	resp, _ := oauthWhitelistTestRead(t, resource.Resource(oauthWhitelistTestResource(f)), oauthWhitelistTestState(t, oauthWhitelistTestEntryJSON))
	require.True(t, resp.Diagnostics.HasError(), "a server error is not a deletion")
	require.False(t, resp.State.Raw.IsNull())
}

func TestOAuthWhitelistEntryDeleteSendsTheListedEntryAndWaits(t *testing.T) {
	f := &oauthWhitelistFake{staleReads: 2, list: []oauthwhitelist.Entry{
		oauthWhitelistTestEntry(t, `{"clientId":"11111111-2222-3333-4444-555555555555","note":"Contoso Web","id":"entry-7"}`),
		oauthWhitelistTestEntry(t, `{"clientId":"keep"}`),
	}}
	resp := oauthWhitelistTestDelete(t, resource.Resource(oauthWhitelistTestResource(f)), oauthWhitelistTestState(t, oauthWhitelistTestEntryJSON))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, f.deleted, 1)
	require.Equal(t, "entry-7", f.deleted[0]["id"], "the entry is removed as the service lists it")
	require.Len(t, f.list, 1)
	require.Equal(t, "keep", f.list[0]["clientId"])
}

func TestOAuthWhitelistEntryDeleteToleratesGone(t *testing.T) {
	f := &oauthWhitelistFake{}
	resp := oauthWhitelistTestDelete(t, resource.Resource(oauthWhitelistTestResource(f)), oauthWhitelistTestState(t, oauthWhitelistTestEntryJSON))
	require.False(t, resp.Diagnostics.HasError())
	require.Empty(t, f.deleted)

	f = &oauthWhitelistFake{list: []oauthwhitelist.Entry{oauthWhitelistTestEntry(t, oauthWhitelistTestEntryJSON)}, deleteErr: oauthWhitelistTestStatusError(http.StatusNotFound)}
	resp = oauthWhitelistTestDelete(t, resource.Resource(oauthWhitelistTestResource(f)), oauthWhitelistTestState(t, oauthWhitelistTestEntryJSON))
	require.False(t, resp.Diagnostics.HasError(), "a 404 on the delete means it is already gone")
}

func TestOAuthWhitelistEntryDeleteSurfacesErrors(t *testing.T) {
	f := &oauthWhitelistFake{list: []oauthwhitelist.Entry{oauthWhitelistTestEntry(t, oauthWhitelistTestEntryJSON)}, deleteErr: oauthWhitelistTestStatusError(http.StatusForbidden)}
	resp := oauthWhitelistTestDelete(t, resource.Resource(oauthWhitelistTestResource(f)), oauthWhitelistTestState(t, oauthWhitelistTestEntryJSON))
	require.True(t, resp.Diagnostics.HasError())
}

func TestOAuthWhitelistEntryImportTakesTheEntryAsTheID(t *testing.T) {
	r := oauthWhitelistTestResource(&oauthWhitelistFake{})
	s := oauthWhitelistTestSchema(t, r)
	resp := &resource.ImportStateResponse{State: oauthWhitelistTestEmptyState(s)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: `{ "note": "Contoso Web", "clientId": "11111111-2222-3333-4444-555555555555" }`}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got oauthWhitelistEntryModel
	_ = resp.State.GetAttribute(context.Background(), oauthWhitelistTestPath("entry"), &got.Entry)
	require.Equal(t, `{"clientId":"11111111-2222-3333-4444-555555555555","note":"Contoso Web"}`, got.Entry.ValueString(), "the imported entry is in canonical form, as jsonencode writes it")
}

func TestOAuthWhitelistEntryImportRejectsANonObject(t *testing.T) {
	r := oauthWhitelistTestResource(&oauthWhitelistFake{})
	s := oauthWhitelistTestSchema(t, r)
	for _, id := range []string{"", "entry-7", "[]", "{}"} {
		resp := &resource.ImportStateResponse{State: oauthWhitelistTestEmptyState(s)}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
		require.True(t, resp.Diagnostics.HasError(), id)
	}
}

func TestOAuthWhitelistEntryValidator(t *testing.T) {
	for value, valid := range map[string]bool{
		`{"a":1}`: true, `{"a":{"b":[1,2]}}`: true,
		`{}`: false, `[]`: false, `"x"`: false, `null`: false, ``: false, `{"a":`: false,
	} {
		resp := &validator.StringResponse{}
		oauthWhitelistEntryValidator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
		require.Equal(t, valid, !resp.Diagnostics.HasError(), "value %q", value)
	}
	resp := &validator.StringResponse{}
	oauthWhitelistEntryValidator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringUnknown()}, resp)
	require.False(t, resp.Diagnostics.HasError(), "an unknown value is validated at apply")
}

func TestOAuthWhitelistMatching(t *testing.T) {
	want := oauthWhitelistTestEntry(t, `{"clientId":"AAAA","scopes":["a","b"],"nested":{"k":"V"},"count":2}`)
	listed := oauthWhitelistTestEntry(t, `{"ClientID":"aaaa","scopes":["A","b"],"nested":{"k":"v","extra":1},"count":2,"added":"by the service"}`)
	require.True(t, oauthWhitelistMatches(want, listed), "keys and text compare without case, extra fields are ignored")
	for name, other := range map[string]string{
		"missing field":     `{"clientId":"aaaa","scopes":["a","b"],"count":2}`,
		"different scopes":  `{"clientId":"aaaa","scopes":["a"],"nested":{"k":"v"},"count":2}`,
		"different number":  `{"clientId":"aaaa","scopes":["a","b"],"nested":{"k":"v"},"count":3}`,
		"different type":    `{"clientId":1,"scopes":["a","b"],"nested":{"k":"v"},"count":2}`,
		"nested mismatched": `{"clientId":"aaaa","scopes":["a","b"],"nested":{"k":"w"},"count":2}`,
	} {
		require.False(t, oauthWhitelistMatches(want, oauthWhitelistTestEntry(t, other)), name)
	}
}

func TestOAuthWhitelistEntryIDIsStableAcrossKeyOrderAndSpacing(t *testing.T) {
	a, err := oauthWhitelistCanonical(oauthWhitelistTestEntry(t, `{"b":1, "a":"x"}`))
	require.NoError(t, err)
	b, err := oauthWhitelistCanonical(oauthWhitelistTestEntry(t, `{"a":"x","b":1}`))
	require.NoError(t, err)
	require.Equal(t, a, b)
	require.Equal(t, oauthWhitelistEntryID(a), oauthWhitelistEntryID(b))
	require.Len(t, oauthWhitelistEntryID(a), 64)
}

func TestOAuthWhitelistEntryNeedsAClient(t *testing.T) {
	r := &oauthWhitelistEntryResource{}
	resp, _ := oauthWhitelistTestCreate(t, resource.Resource(r), oauthWhitelistTestPlan(oauthWhitelistTestEntryJSON))
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Client not configured")
}
