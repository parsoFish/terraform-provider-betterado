//go:build all || oauthwhitelist

package oauthwhitelist

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/oauthwhitelist"
	"github.com/stretchr/testify/require"
)

// oauthWhitelistFake is an in-memory oauthwhitelist.Client. A write becomes
// visible to reads only after staleReads reads served the previous list, which
// models the service's eventual consistency.
type oauthWhitelistFake struct {
	list       []oauthwhitelist.Entry
	staleReads int
	pending    []func()
	left       int

	listErr   error
	createErr error
	deleteErr error
	// answer is what CreateEntry returns; nil models a service that answers with no body.
	answer *oauthwhitelist.Entry
	// stored is what a created entry is listed as (the service adds fields); nil lists it as sent.
	stored func(oauthwhitelist.Entry) oauthwhitelist.Entry

	created []oauthwhitelist.Entry
	deleted []oauthwhitelist.Entry
}

func (f *oauthWhitelistFake) queue(apply func()) {
	f.pending = append(f.pending, apply)
	f.left = f.staleReads
}

func (f *oauthWhitelistFake) ListEntries(context.Context) (*[]oauthwhitelist.Entry, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	if len(f.pending) > 0 {
		if f.left > 0 {
			f.left--
		} else {
			for _, apply := range f.pending {
				apply()
			}
			f.pending = nil
		}
	}
	out := append([]oauthwhitelist.Entry(nil), f.list...)
	return &out, nil
}

func (f *oauthWhitelistFake) CreateEntry(_ context.Context, args oauthwhitelist.CreateEntryArgs) (*oauthwhitelist.Entry, error) {
	if f.createErr != nil {
		return nil, f.createErr
	}
	entry := *args.Entry
	f.created = append(f.created, entry)
	if f.stored != nil {
		entry = f.stored(entry)
	}
	f.queue(func() { f.list = append(f.list, entry) })
	return f.answer, nil
}

func (f *oauthWhitelistFake) DeleteEntry(_ context.Context, args oauthwhitelist.DeleteEntryArgs) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	entry := *args.Entry
	f.deleted = append(f.deleted, entry)
	f.queue(func() {
		var kept []oauthwhitelist.Entry
		for _, e := range f.list {
			if !oauthWhitelistMatches(entry, e) {
				kept = append(kept, e)
			}
		}
		f.list = kept
	})
	return nil
}

func oauthWhitelistTestEntry(t *testing.T, raw string) oauthwhitelist.Entry {
	t.Helper()
	var e oauthwhitelist.Entry
	require.NoError(t, json.Unmarshal([]byte(raw), &e))
	return e
}

func oauthWhitelistTestSettle() oauthWhitelistSettle {
	return oauthWhitelistSettle{timeout: 2 * time.Second, interval: time.Millisecond}
}

func oauthWhitelistTestStatusError(code int) error {
	msg := "status " + http.StatusText(code)
	return azuredevops.WrappedError{StatusCode: &code, Message: &msg}
}

func oauthWhitelistTestResource(f *oauthWhitelistFake) *oauthWhitelistEntryResource {
	return &oauthWhitelistEntryResource{entries: f, settle: oauthWhitelistTestSettle()}
}

func oauthWhitelistTestSchema(t *testing.T, r resource.Resource) tfsdk.Plan {
	t.Helper()
	var resp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	return tfsdk.Plan{Schema: resp.Schema}
}

func oauthWhitelistTestObject(t *testing.T, s tfsdk.Plan, model *oauthWhitelistEntryModel) tftypes.Value {
	t.Helper()
	typ := s.Schema.Type().TerraformType(context.Background())
	if model == nil {
		return tftypes.NewValue(typ, nil)
	}
	plan := tfsdk.Plan{Schema: s.Schema, Raw: tftypes.NewValue(typ, nil)}
	require.False(t, plan.Set(context.Background(), model).HasError())
	return plan.Raw
}

func oauthWhitelistTestCreate(t *testing.T, r resource.Resource, plan oauthWhitelistEntryModel) (*resource.CreateResponse, oauthWhitelistEntryModel) {
	t.Helper()
	s := oauthWhitelistTestSchema(t, r)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s.Schema, Raw: oauthWhitelistTestObject(t, s, nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s.Schema, Raw: oauthWhitelistTestObject(t, s, &plan)}}, resp)
	var out oauthWhitelistEntryModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func oauthWhitelistTestRead(t *testing.T, r resource.Resource, state oauthWhitelistEntryModel) (*resource.ReadResponse, oauthWhitelistEntryModel) {
	t.Helper()
	s := oauthWhitelistTestSchema(t, r)
	raw := oauthWhitelistTestObject(t, s, &state)
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: s.Schema, Raw: raw}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s.Schema, Raw: raw}}, resp)
	var out oauthWhitelistEntryModel
	if !resp.Diagnostics.HasError() && !resp.State.Raw.IsNull() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func oauthWhitelistTestDelete(t *testing.T, r resource.Resource, state oauthWhitelistEntryModel) *resource.DeleteResponse {
	t.Helper()
	s := oauthWhitelistTestSchema(t, r)
	resp := &resource.DeleteResponse{State: tfsdk.State{Schema: s.Schema, Raw: oauthWhitelistTestObject(t, s, &state)}}
	r.Delete(context.Background(), resource.DeleteRequest{State: tfsdk.State{Schema: s.Schema, Raw: oauthWhitelistTestObject(t, s, &state)}}, resp)
	return resp
}

func oauthWhitelistTestEmptyState(s tfsdk.Plan) tfsdk.State {
	return tfsdk.State{Schema: s.Schema, Raw: tftypes.NewValue(s.Schema.Type().TerraformType(context.Background()), nil)}
}

func oauthWhitelistTestPath(name string) path.Path { return path.Root(name) }
