//go:build all || collection

package collection

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"reflect"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
)

// collectionAdoptionStore gives a request or response the private state the
// framework would hand a resource (its type is internal, so it is built by
// reflection) and returns it as a store.
func collectionAdoptionStore(t *testing.T, target any) adoption.Store {
	t.Helper()
	field := reflect.ValueOf(target).Elem().FieldByName("Private")
	require.True(t, field.IsValid(), "%T has no Private field", target)
	if field.IsNil() {
		field.Set(reflect.New(field.Type().Elem()))
	}
	store, ok := field.Interface().(adoption.Store)
	require.True(t, ok)
	return store
}

// collectionAdoptionCreate runs Create with plan and returns the response and its private store.
func collectionAdoptionCreate[T any](t *testing.T, r resource.Resource, plan T) (*resource.CreateResponse, adoption.Store) {
	t.Helper()
	s := collectionTestSchema(t, r)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s.Schema, Raw: collectionTestObject[T](t, s, nil)}}
	store := collectionAdoptionStore(t, resp)
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s.Schema, Raw: collectionTestObject(t, s, &plan)}}, resp)
	return resp, store
}

// collectionAdoptionDelete runs Delete for state; a non-nil from carries the
// record a Create left, nil is an imported resource.
func collectionAdoptionDelete[T any](t *testing.T, r resource.Resource, state T, from adoption.Store, key string) *resource.DeleteResponse {
	t.Helper()
	s := collectionTestSchema(t, r)
	resp := &resource.DeleteResponse{State: tfsdk.State{Schema: s.Schema, Raw: collectionTestObject(t, s, &state)}}
	req := resource.DeleteRequest{State: tfsdk.State{Schema: s.Schema, Raw: collectionTestObject(t, s, &state)}}
	store := collectionAdoptionStore(t, &req)
	if from != nil {
		raw, d := from.GetKey(context.Background(), key)
		require.False(t, d.HasError())
		require.NotEmpty(t, raw, "Create recorded nothing under %q", key)
		require.False(t, store.SetKey(context.Background(), key, raw).HasError())
	}
	r.Delete(context.Background(), req, resp)
	return resp
}

// ── avatar ───────────────────────────────────────────────────────────────────

func TestCollectionAvatarAdoption_DestroyUploadsTheRecordedAvatarAgain(t *testing.T) {
	f := newCollectionFake()
	f.avatar = []byte("what-the-org-had")
	f.staleReads = 2
	r := collectionAvatarTestResource(f)
	resp, store := collectionAdoptionCreate(t, resource.Resource(r), collectionAvatarTestPlan("new-avatar"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, []byte("new-avatar"), f.avatar)
	got, found, d := adoption.Recorded[collectionAvatarPrior](context.Background(), store, collectionAvatarPriorKey)
	require.False(t, d.HasError())
	require.True(t, found)
	require.Equal(t, base64.StdEncoding.EncodeToString([]byte("what-the-org-had")), got.Image)

	del := collectionAdoptionDelete(t, resource.Resource(r), collectionAvatarTestState("new-avatar"), store, collectionAvatarPriorKey)
	require.False(t, del.Diagnostics.HasError(), "%v", del.Diagnostics)
	require.Equal(t, []byte("what-the-org-had"), f.avatar, "the avatar the organization had is back")
	require.Zero(t, f.avatarDelete, "it is uploaded again, not reset to a default")
}

func TestCollectionAvatarAdoption_ImportedResourceLeavesTheAvatar(t *testing.T) {
	f := newCollectionFake()
	f.avatar = []byte("custom")
	del := collectionAdoptionDelete[collectionAvatarModel](t, resource.Resource(collectionAvatarTestResource(f)), collectionAvatarTestState("custom"), nil, "")
	require.False(t, del.Diagnostics.HasError(), "%v", del.Diagnostics)
	require.Equal(t, []byte("custom"), f.avatar)
	require.Empty(t, f.avatarSets)
	require.Zero(t, f.avatarDelete)
}

func TestCollectionAvatarAdoption_ARefusedRestoreIsAnError(t *testing.T) {
	f := newCollectionFake()
	r := collectionAvatarTestResource(f)
	_, store := collectionAdoptionCreate(t, resource.Resource(r), collectionAvatarTestPlan("new-avatar"))
	f.setErr = collectionTestStatusError(403)
	del := collectionAdoptionDelete(t, resource.Resource(r), collectionAvatarTestState("new-avatar"), store, collectionAvatarPriorKey)
	require.True(t, del.Diagnostics.HasError())
	require.Contains(t, del.Diagnostics.Errors()[0].Detail(), "HTTP 403")
	require.Contains(t, del.Diagnostics.Errors()[0].Summary(), "avatar of collection")
}

func TestCollectionAvatarAdoption_ARestoreTheServiceNeverShowsIsAnError(t *testing.T) {
	f := newCollectionFake()
	r := collectionAvatarTestResource(f)
	_, store := collectionAdoptionCreate(t, resource.Resource(r), collectionAvatarTestPlan("new-avatar"))
	f.staleReads = 1 << 20
	r.settle.timeout = 30 * time.Millisecond
	del := collectionAdoptionDelete(t, resource.Resource(r), collectionAvatarTestState("new-avatar"), store, collectionAvatarPriorKey)
	require.True(t, del.Diagnostics.HasError())
	require.Contains(t, del.Diagnostics.Errors()[0].Detail(), "could not be put back")
}

func TestCollectionAvatarAdoption_AFailedSettleKeepsStateAndRecord(t *testing.T) {
	f := newCollectionFake()
	f.avatar = []byte("what-the-org-had")
	f.staleReads = 1 << 20
	r := collectionAvatarTestResource(f)
	r.settle.timeout = 30 * time.Millisecond
	resp, store := collectionAdoptionCreate(t, resource.Resource(r), collectionAvatarTestPlan("new-avatar"))
	require.True(t, resp.Diagnostics.HasError())
	require.False(t, resp.State.Raw.IsNull(), "the resource stays tracked after the write was accepted")
	_, found, _ := adoption.Recorded[collectionAvatarPrior](context.Background(), store, collectionAvatarPriorKey)
	require.True(t, found)
}

func TestCollectionAvatarAdoption_AnAvatarTooLargeToKeepIsRefusedBeforeTheWrite(t *testing.T) {
	f := newCollectionFake()
	f.avatar = make([]byte, collectionAvatarMaxPriorBytes+1)
	resp, _ := collectionAdoptionCreate(t, resource.Resource(collectionAvatarTestResource(f)), collectionAvatarTestPlan("new-avatar"))
	require.True(t, resp.Diagnostics.HasError())
	require.Empty(t, f.avatarSets, "nothing was written")
}

// ── properties ───────────────────────────────────────────────────────────────

func TestCollectionPropertiesAdoption_DestroyPutsTheRecordedValuesBack(t *testing.T) {
	f := newCollectionFake()
	f.record.Properties = map[string]interface{}{
		"Kept":      map[string]interface{}{"$type": "System.String", "$value": "original"},
		"Unmanaged": "x",
	}
	f.staleReads = 2
	r := collectionPropertiesTestResource(f)
	resp, store := collectionAdoptionCreate(t, resource.Resource(r), collectionPropertiesTestPlan(t, map[string]string{"kept": "managed", "fresh": "1"}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, "managed", collectionPropertyString(f.record.Properties["Kept"]))

	del := collectionAdoptionDelete(t, resource.Resource(r), collectionPropertiesTestState(t, map[string]string{"kept": "managed", "fresh": "1"}), store, collectionPropertiesPriorKey)
	require.False(t, del.Diagnostics.HasError(), "%v", del.Diagnostics)
	require.Equal(t, "original", collectionPropertyString(f.record.Properties["Kept"]), "a property the bag held gets its value back")
	require.NotContains(t, f.record.Properties, "Fresh", "a property the bag did not hold is removed")
	require.Contains(t, f.record.Properties, "Unmanaged")
}

func TestCollectionPropertiesAdoption_ImportedResourceLeavesTheProperties(t *testing.T) {
	f := newCollectionFake()
	f.record.Properties = map[string]interface{}{"A": "1"}
	del := collectionAdoptionDelete[collectionPropertiesModel](t, resource.Resource(collectionPropertiesTestResource(f)), collectionPropertiesTestState(t, map[string]string{"a": "1"}), nil, "")
	require.False(t, del.Diagnostics.HasError(), "%v", del.Diagnostics)
	require.Empty(t, f.patches)
	require.Contains(t, f.record.Properties, "A")
}

func TestCollectionPropertiesAdoption_ARefusedRestoreIsAnError(t *testing.T) {
	f := newCollectionFake()
	r := collectionPropertiesTestResource(f)
	_, store := collectionAdoptionCreate(t, resource.Resource(r), collectionPropertiesTestPlan(t, map[string]string{"a": "1"}))
	f.patchErr = collectionTestStatusError(403)
	del := collectionAdoptionDelete(t, resource.Resource(r), collectionPropertiesTestState(t, map[string]string{"a": "1"}), store, collectionPropertiesPriorKey)
	require.True(t, del.Diagnostics.HasError())
	require.Contains(t, del.Diagnostics.Errors()[0].Detail(), "HTTP 403")
}

func TestCollectionPropertiesAdoption_ARemovalTheServiceNeverShowsIsAnError(t *testing.T) {
	f := newCollectionFake()
	r := collectionPropertiesTestResource(f)
	_, store := collectionAdoptionCreate(t, resource.Resource(r), collectionPropertiesTestPlan(t, map[string]string{"a": "1"}))
	f.staleReads = 1 << 20
	r.settle.timeout = 30 * time.Millisecond
	del := collectionAdoptionDelete(t, resource.Resource(r), collectionPropertiesTestState(t, map[string]string{"a": "1"}), store, collectionPropertiesPriorKey)
	require.True(t, del.Diagnostics.HasError())
	require.Contains(t, del.Diagnostics.Errors()[0].Detail(), "could not be put back")
}

func TestCollectionPropertiesAdoption_AFailedSettleKeepsStateAndRecord(t *testing.T) {
	f := newCollectionFake()
	f.staleReads = 1 << 20
	r := collectionPropertiesTestResource(f)
	r.settle.timeout = 30 * time.Millisecond
	resp, store := collectionAdoptionCreate(t, resource.Resource(r), collectionPropertiesTestPlan(t, map[string]string{"a": "1"}))
	require.True(t, resp.Diagnostics.HasError())
	require.False(t, resp.State.Raw.IsNull())
	_, found, _ := adoption.Recorded[adoption.Bag](context.Background(), store, collectionPropertiesPriorKey)
	require.True(t, found)
}

func TestCollectionPropertiesAdoption_UpdateAdoptsANameAddedLater(t *testing.T) {
	f := newCollectionFake()
	f.record.Properties = map[string]interface{}{"Later": map[string]interface{}{"$type": "System.String", "$value": "before"}}
	r := collectionPropertiesTestResource(f)
	_, store := collectionAdoptionCreate(t, resource.Resource(r), collectionPropertiesTestPlan(t, map[string]string{"a": "1"}))

	s := collectionTestSchema(t, resource.Resource(r))
	state := collectionPropertiesTestState(t, map[string]string{"a": "1"})
	plan := collectionPropertiesTestState(t, map[string]string{"a": "1", "later": "2"})
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s.Schema, Raw: collectionTestObject(t, s, &state)}}
	req := resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: s.Schema, Raw: collectionTestObject(t, s, &plan)},
		State: tfsdk.State{Schema: s.Schema, Raw: collectionTestObject(t, s, &state)},
	}
	reqStore := collectionAdoptionStore(t, &req)
	raw, _ := store.GetKey(context.Background(), collectionPropertiesPriorKey)
	require.False(t, reqStore.SetKey(context.Background(), collectionPropertiesPriorKey, raw).HasError())
	respStore := collectionAdoptionStore(t, resp)
	require.False(t, respStore.SetKey(context.Background(), collectionPropertiesPriorKey, raw).HasError())
	r.Update(context.Background(), req, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	got, _, _ := adoption.Recorded[adoption.Bag](context.Background(), respStore, collectionPropertiesPriorKey)
	require.NotNil(t, got["later"])
	require.Equal(t, "before", *got["later"])
}

func TestCollectionAvatarSameImage_ComparesPixelsNotEncodings(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for x := 0; x < 4; x++ {
		for y := 0; y < 4; y++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 40), G: uint8(y * 40), B: 7, A: 255})
		}
	}
	encode := func(level png.CompressionLevel) string {
		var buf bytes.Buffer
		require.NoError(t, (&png.Encoder{CompressionLevel: level}).Encode(&buf, img))
		return base64.StdEncoding.EncodeToString(buf.Bytes())
	}
	fast, best := encode(png.BestSpeed), encode(png.BestCompression)
	require.NotEqual(t, fast, best, "the two encodings differ")
	require.True(t, collectionAvatarSameImage(fast, best))

	img.Set(1, 1, color.RGBA{A: 255})
	require.False(t, collectionAvatarSameImage(fast, encode(png.BestSpeed)), "a changed pixel is another picture")
	require.False(t, collectionAvatarSameImage("not-base64!", fast))
	require.True(t, collectionAvatarSameImage(base64.StdEncoding.EncodeToString([]byte("x")), base64.StdEncoding.EncodeToString([]byte("x"))))
	require.False(t, collectionAvatarSameImage(base64.StdEncoding.EncodeToString([]byte("x")), base64.StdEncoding.EncodeToString([]byte("y"))))
}
