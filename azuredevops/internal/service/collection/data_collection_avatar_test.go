//go:build all || collection

package collection

import (
	"context"
	"encoding/base64"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"
)

func collectionAvatarDataTestRead(t *testing.T, f *collectionFake, config collectionAvatarDataModel) (*datasource.ReadResponse, collectionAvatarDataModel) {
	t.Helper()
	d := &collectionAvatarDataSource{avatars: f}
	sresp := datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sresp)
	require.False(t, sresp.Diagnostics.HasError())
	typ := sresp.Schema.Type().TerraformType(context.Background())
	st := tfsdk.State{Schema: sresp.Schema, Raw: tftypes.NewValue(typ, nil)}
	require.False(t, st.Set(context.Background(), &config).HasError())
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sresp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: sresp.Schema, Raw: st.Raw}}, resp)
	var got collectionAvatarDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func collectionAvatarDataTestConfig(id string) collectionAvatarDataModel {
	m := collectionAvatarDataModel{ID: types.StringNull(), CollectionID: types.StringNull(), Value: types.StringNull(), ContentType: types.StringNull(), SizeBytes: types.Int64Null(), SHA256: types.StringNull()}
	if id != "" {
		m.CollectionID = types.StringValue(id)
	}
	return m
}

func TestCollectionAvatarDataSourceReadsOwnCollectionByDefault(t *testing.T) {
	f := newCollectionFake()
	resp, got := collectionAvatarDataTestRead(t, f, collectionAvatarDataTestConfig(""))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, collectionTestID, got.CollectionID.ValueString())
	require.Equal(t, collectionTestID, got.ID.ValueString())
	require.Equal(t, base64.StdEncoding.EncodeToString([]byte("default-avatar")), got.Value.ValueString())
	require.Equal(t, "image/png", got.ContentType.ValueString())
	require.Equal(t, int64(len("default-avatar")), got.SizeBytes.ValueInt64())
	require.Equal(t, collectionImageDigest([]byte("default-avatar")), got.SHA256.ValueString())
}

func TestCollectionAvatarDataSourceUsesGivenCollectionWithoutLookup(t *testing.T) {
	f := newCollectionFake()
	f.getErr = collectionTestStatusError(500) // the record is not needed when an id is given
	resp, got := collectionAvatarDataTestRead(t, f, collectionAvatarDataTestConfig("33333333-3333-3333-3333-333333333333"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, "33333333-3333-3333-3333-333333333333", got.ID.ValueString())
}

func TestCollectionAvatarDataSourceSurfacesReadError(t *testing.T) {
	f := newCollectionFake()
	f.avatarErr = collectionTestStatusError(404)
	resp, _ := collectionAvatarDataTestRead(t, f, collectionAvatarDataTestConfig(""))
	require.True(t, resp.Diagnostics.HasError())
}
