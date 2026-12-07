//go:build all || collection

package collection

import (
	"context"
	"encoding/base64"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"
)

func collectionAvatarTestResource(f *collectionFake) *collectionAvatarResource {
	return &collectionAvatarResource{avatars: f, settle: collectionTestSettle()}
}

func collectionAvatarTestPlan(image string) collectionAvatarModel {
	return collectionAvatarModel{
		ID:           types.StringUnknown(),
		CollectionID: types.StringUnknown(),
		Value:        types.StringValue(base64.StdEncoding.EncodeToString([]byte(image))),
		ContentType:  types.StringUnknown(),
		SizeBytes:    types.Int64Unknown(),
		SHA256:       types.StringUnknown(),
	}
}

func collectionAvatarTestState(image string) collectionAvatarModel {
	return collectionAvatarModel{
		ID:           types.StringValue(collectionTestID),
		CollectionID: types.StringValue(collectionTestID),
		Value:        types.StringValue(base64.StdEncoding.EncodeToString([]byte(image))),
		ContentType:  types.StringValue("image/png"),
		SizeBytes:    types.Int64Value(int64(len(image))),
		SHA256:       types.StringValue(collectionImageDigest([]byte(image))),
	}
}

func TestCollectionAvatarCreateWaitsOutStaleReads(t *testing.T) {
	f := newCollectionFake()
	f.staleReads = 3
	resp, got := collectionTestCreate(t, resource.Resource(collectionAvatarTestResource(f)), collectionAvatarTestPlan("new-avatar"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, [][]byte{[]byte("new-avatar")}, f.avatarSets)
	require.Equal(t, collectionTestID, got.ID.ValueString())
	require.Equal(t, collectionTestID, got.CollectionID.ValueString())
	require.Equal(t, collectionImageDigest([]byte("new-avatar")), got.SHA256.ValueString(), "state is built from the settled read, not the stale one")
	require.Equal(t, int64(len("new-avatar")), got.SizeBytes.ValueInt64())
	require.Equal(t, "image/png", got.ContentType.ValueString())
}

func TestCollectionAvatarCreateTimesOut(t *testing.T) {
	f := newCollectionFake()
	f.staleReads = 1 << 20
	r := collectionAvatarTestResource(f)
	r.settle.timeout = 30 * time.Millisecond
	resp, _ := collectionTestCreate(t, resource.Resource(r), collectionAvatarTestPlan("new-avatar"))
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
}

func TestCollectionAvatarCreateSurfacesWriteError(t *testing.T) {
	f := newCollectionFake()
	f.setErr = collectionTestStatusError(403)
	resp, _ := collectionTestCreate(t, resource.Resource(collectionAvatarTestResource(f)), collectionAvatarTestPlan("new-avatar"))
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "HTTP 403")
}

func TestCollectionAvatarCreateRejectsUnresolvableCollection(t *testing.T) {
	f := newCollectionFake()
	f.getErr = collectionTestStatusError(401)
	resp, _ := collectionTestCreate(t, resource.Resource(collectionAvatarTestResource(f)), collectionAvatarTestPlan("new-avatar"))
	require.True(t, resp.Diagnostics.HasError())
	require.Empty(t, f.avatarSets)
}

func TestCollectionAvatarReadKeepsValueWhileServedImageIsUnchanged(t *testing.T) {
	f := newCollectionFake()
	f.avatar = []byte("served")
	state := collectionAvatarTestState("served")
	state.Value = types.StringValue(base64.StdEncoding.EncodeToString([]byte("what-was-uploaded")))
	resp, got := collectionTestRead(t, resource.Resource(collectionAvatarTestResource(f)), state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, state.Value.ValueString(), got.Value.ValueString())
}

func TestCollectionAvatarReadDetectsDrift(t *testing.T) {
	f := newCollectionFake()
	f.avatar = []byte("changed-outside")
	resp, got := collectionTestRead(t, resource.Resource(collectionAvatarTestResource(f)), collectionAvatarTestState("original"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, base64.StdEncoding.EncodeToString([]byte("changed-outside")), got.Value.ValueString())
	require.Equal(t, collectionImageDigest([]byte("changed-outside")), got.SHA256.ValueString())
}

func TestCollectionAvatarReadImportTakesServedImage(t *testing.T) {
	f := newCollectionFake()
	state := collectionAvatarModel{ID: types.StringValue(collectionTestID), CollectionID: types.StringValue(collectionTestID), Value: types.StringNull(), ContentType: types.StringNull(), SizeBytes: types.Int64Null(), SHA256: types.StringNull()}
	resp, got := collectionTestRead(t, resource.Resource(collectionAvatarTestResource(f)), state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, base64.StdEncoding.EncodeToString([]byte("default-avatar")), got.Value.ValueString())
}

func TestCollectionAvatarReadRemovesWhenNotFound(t *testing.T) {
	f := newCollectionFake()
	f.avatarErr = collectionTestStatusError(404)
	resp, _ := collectionTestRead(t, resource.Resource(collectionAvatarTestResource(f)), collectionAvatarTestState("x"))
	require.False(t, resp.Diagnostics.HasError())
	require.True(t, resp.State.Raw.IsNull())
}

func TestCollectionAvatarReadReturnsOtherErrors(t *testing.T) {
	f := newCollectionFake()
	f.avatarErr = collectionTestStatusError(500)
	resp, _ := collectionTestRead(t, resource.Resource(collectionAvatarTestResource(f)), collectionAvatarTestState("x"))
	require.True(t, resp.Diagnostics.HasError())
}

func TestCollectionAvatarUpdateWaitsOutStaleReads(t *testing.T) {
	f := newCollectionFake()
	f.avatar = []byte("old")
	f.staleReads = 2
	state := collectionAvatarTestState("old")
	plan := collectionAvatarTestPlan("newer")
	plan.ID, plan.CollectionID = state.ID, state.CollectionID
	resp, got := collectionTestUpdate(t, resource.Resource(collectionAvatarTestResource(f)), state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, collectionImageDigest([]byte("newer")), got.SHA256.ValueString())
	require.Equal(t, plan.Value.ValueString(), got.Value.ValueString())
}

func TestCollectionAvatarDeleteResetsAndWaits(t *testing.T) {
	f := newCollectionFake()
	f.avatar = []byte("custom")
	f.staleReads = 2
	resp := collectionTestDelete(t, resource.Resource(collectionAvatarTestResource(f)), collectionAvatarTestState("custom"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, 1, f.avatarDelete)
	require.Equal(t, []byte("default-avatar"), f.avatar)
}

func TestCollectionAvatarDeleteToleratesGone(t *testing.T) {
	f := newCollectionFake()
	f.avatarErr = collectionTestStatusError(404)
	resp := collectionTestDelete(t, resource.Resource(collectionAvatarTestResource(f)), collectionAvatarTestState("custom"))
	require.False(t, resp.Diagnostics.HasError())
	require.Zero(t, f.avatarDelete)
}

func TestCollectionAvatarDeleteSurfacesError(t *testing.T) {
	f := newCollectionFake()
	f.deleteErr = collectionTestStatusError(403)
	resp := collectionTestDelete(t, resource.Resource(collectionAvatarTestResource(f)), collectionAvatarTestState("custom"))
	require.True(t, resp.Diagnostics.HasError())
}

func TestCollectionAvatarValidator(t *testing.T) {
	v := collectionAvatarBase64Validator{}
	for value, valid := range map[string]bool{
		base64.StdEncoding.EncodeToString([]byte("png")): true,
		"":            false,
		"not base 64": false,
	} {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
		require.Equal(t, valid, !resp.Diagnostics.HasError(), "value %q", value)
	}
	resp := &validator.StringResponse{}
	v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringUnknown()}, resp)
	require.False(t, resp.Diagnostics.HasError(), "unknown values pass")
}

func TestCollectionAvatarImportRequiresID(t *testing.T) {
	r := collectionAvatarTestResource(newCollectionFake())
	s := collectionTestSchema(t, r)
	resp := &resource.ImportStateResponse{State: collectionTestEmptyState(t, s)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: ""}, resp)
	require.True(t, resp.Diagnostics.HasError())
}
