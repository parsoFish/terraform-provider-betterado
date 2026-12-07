//go:build all || collection

package collection

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/orgcollection"
)

const collectionTestID = "11111111-1111-1111-1111-111111111111"

// collectionFake is an in-memory orgcollection.Client. A write becomes visible
// to reads only after staleReads reads served the previous state, which models
// the service's eventual consistency.
type collectionFake struct {
	record     orgcollection.Collection
	avatar     []byte
	staleReads int

	pending []func()
	left    int

	renameResponds bool
	getErr         error
	renameErr      error
	ownerErr       error
	ownerResponds  bool
	avatarErr      error
	setErr         error
	deleteErr      error
	patchErr       error

	renames      []string
	transfers    []string
	wroteOwner   string
	wroteName    string
	calls        []string
	avatarSets   [][]byte
	avatarDelete int
	patches      [][]orgcollection.PropertyPatchOperation
}

func newCollectionFake() *collectionFake {
	return &collectionFake{
		record: orgcollection.Collection{
			ID: collectionTestID, Name: "fabrikam", Status: "enabled", Owner: "owner-1", TenantID: "tenant-1",
			DateCreated: "2024-01-01T00:00:00Z", LastUpdated: "2024-01-02T00:00:00Z", PreferredRegion: "EAU", PreferredGeography: "AU",
			Properties: map[string]interface{}{},
		},
		avatar: []byte("default-avatar"),
	}
}

func (f *collectionFake) queue(apply func()) {
	f.pending = append(f.pending, apply)
	f.left = f.staleReads
}

// tick serves one read: pending writes apply once the stale reads are used up.
func (f *collectionFake) tick() {
	if len(f.pending) == 0 {
		return
	}
	if f.left > 0 {
		f.left--
		return
	}
	for _, apply := range f.pending {
		apply()
	}
	f.pending = nil
}

// GetCollection serves the record without its property bag, as the service does.
func (f *collectionFake) GetCollection(context.Context) (*orgcollection.Collection, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	f.tick()
	c := f.record
	c.Properties = nil
	return &c, nil
}

func (f *collectionFake) GetCollectionWithProperties(context.Context) (*orgcollection.Collection, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	f.tick()
	c := f.record
	c.Properties = make(map[string]interface{}, len(f.record.Properties))
	for k, v := range f.record.Properties {
		c.Properties[k] = v
	}
	return &c, nil
}

func (f *collectionFake) RenameCollection(_ context.Context, _, name string) (*orgcollection.Collection, error) {
	if f.renameErr != nil {
		return nil, f.renameErr
	}
	f.renames = append(f.renames, name)
	f.calls = append(f.calls, "rename")
	f.wroteName = name
	f.queue(func() { f.record.Name = name })
	if f.renameResponds {
		// The service's answer carries everything written so far, as the service's own state.
		c := f.record
		c.Name = name
		if f.wroteOwner != "" {
			c.Owner = f.wroteOwner
		}
		return &c, nil
	}
	return nil, nil
}

func (f *collectionFake) TransferOwnership(_ context.Context, _, ownerID string) (*orgcollection.Collection, error) {
	if f.ownerErr != nil {
		return nil, f.ownerErr
	}
	f.transfers = append(f.transfers, ownerID)
	f.calls = append(f.calls, "transfer")
	// The service answers with the owner id in lower case whatever was sent.
	served := strings.ToLower(ownerID)
	f.wroteOwner = served
	f.queue(func() { f.record.Owner = served })
	if f.ownerResponds {
		c := f.record
		c.Owner = served
		if f.wroteName != "" {
			c.Name = f.wroteName
		}
		return &c, nil
	}
	return nil, nil
}

func (f *collectionFake) GetAvatar(context.Context, string) (*orgcollection.Image, error) {
	if f.avatarErr != nil {
		return nil, f.avatarErr
	}
	f.tick()
	return &orgcollection.Image{Data: append([]byte(nil), f.avatar...), ContentType: "image/png"}, nil
}

func (f *collectionFake) SetAvatar(_ context.Context, _ string, image []byte) error {
	if f.setErr != nil {
		return f.setErr
	}
	f.avatarSets = append(f.avatarSets, image)
	f.queue(func() { f.avatar = image })
	return nil
}

func (f *collectionFake) DeleteAvatar(context.Context, string) error {
	f.avatarDelete++
	if f.deleteErr != nil {
		return f.deleteErr
	}
	f.queue(func() { f.avatar = []byte("default-avatar") })
	return nil
}

func (f *collectionFake) PatchProperties(_ context.Context, _ string, ops []orgcollection.PropertyPatchOperation) error {
	if f.patchErr != nil {
		return f.patchErr
	}
	f.patches = append(f.patches, ops)
	f.queue(func() {
		for _, op := range ops {
			// The service keys the bag case-insensitively, stores the first letter
			// upper-cased and types the values.
			key := collectionFakeBagKey(op.Path[1:])
			for existing := range f.record.Properties {
				if strings.EqualFold(existing, key) {
					delete(f.record.Properties, existing)
				}
			}
			if op.Op == "add" {
				f.record.Properties[key] = map[string]interface{}{"$type": "System.String", "$value": op.Value}
			}
		}
	})
	return nil
}

func collectionFakeBagKey(key string) string {
	if key == "" {
		return key
	}
	return strings.ToUpper(key[:1]) + key[1:]
}

func collectionTestSettle() collectionSettle {
	return collectionSettle{timeout: 2 * time.Second, interval: time.Millisecond}
}

func collectionTestStatusError(code int) error {
	return &orgcollection.StatusError{Method: "GET", StatusCode: code, Body: http.StatusText(code)}
}

// collectionTestObject renders a model (nil: the null object) as the raw value of schema s.
func collectionTestObject[T any](t *testing.T, s tfsdk.Plan, model *T) tftypes.Value {
	t.Helper()
	typ := s.Schema.Type().TerraformType(context.Background())
	if model == nil {
		return tftypes.NewValue(typ, nil)
	}
	st := tfsdk.State{Schema: s.Schema, Raw: tftypes.NewValue(typ, nil)}
	require.False(t, st.Set(context.Background(), model).HasError())
	return st.Raw
}

func collectionTestSchema(t *testing.T, r resource.Resource) tfsdk.Plan {
	t.Helper()
	resp := resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return tfsdk.Plan{Schema: resp.Schema}
}

// collectionTestCreate runs Create of r with plan.
func collectionTestCreate[T any](t *testing.T, r resource.Resource, plan T) (*resource.CreateResponse, T) {
	t.Helper()
	s := collectionTestSchema(t, r)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s.Schema, Raw: collectionTestObject[T](t, s, nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s.Schema, Raw: collectionTestObject(t, s, &plan)}}, resp)
	var out T
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

// collectionTestRead runs Read of r from state.
func collectionTestRead[T any](t *testing.T, r resource.Resource, state T) (*resource.ReadResponse, T) {
	t.Helper()
	s := collectionTestSchema(t, r)
	raw := collectionTestObject(t, s, &state)
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: s.Schema, Raw: raw}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s.Schema, Raw: raw}}, resp)
	var out T
	if !resp.Diagnostics.HasError() && !resp.State.Raw.IsNull() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

// collectionTestUpdate runs Update of r from state to plan.
func collectionTestUpdate[T any](t *testing.T, r resource.Resource, state, plan T) (*resource.UpdateResponse, T) {
	t.Helper()
	s := collectionTestSchema(t, r)
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s.Schema, Raw: collectionTestObject(t, s, &state)}}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: s.Schema, Raw: collectionTestObject(t, s, &plan)},
		State: tfsdk.State{Schema: s.Schema, Raw: collectionTestObject(t, s, &state)},
	}, resp)
	var out T
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

// collectionTestDelete runs Delete of r for state.
func collectionTestDelete[T any](t *testing.T, r resource.Resource, state T) *resource.DeleteResponse {
	t.Helper()
	s := collectionTestSchema(t, r)
	resp := &resource.DeleteResponse{State: tfsdk.State{Schema: s.Schema, Raw: collectionTestObject(t, s, &state)}}
	r.Delete(context.Background(), resource.DeleteRequest{State: tfsdk.State{Schema: s.Schema, Raw: collectionTestObject(t, s, &state)}}, resp)
	return resp
}

// s0 returns an empty (null) state for the schema carried by p.
func collectionTestEmptyState(t *testing.T, p tfsdk.Plan) tfsdk.State {
	t.Helper()
	return tfsdk.State{Schema: p.Schema, Raw: tftypes.NewValue(p.Schema.Type().TerraformType(context.Background()), nil)}
}
