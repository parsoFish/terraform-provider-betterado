//go:build all || filecontainer

package filecontainer

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/filecontainers"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fileContainerFakeClient is a filecontainers.Client that records the arguments it is given.
type fileContainerFakeClient struct {
	containers    []filecontainers.Container
	items         []filecontainers.Item
	err           error
	gotContainers filecontainers.ListContainersArgs
	gotItems      filecontainers.ListItemsArgs
}

func (f *fileContainerFakeClient) ListContainers(_ context.Context, args filecontainers.ListContainersArgs) ([]filecontainers.Container, error) {
	f.gotContainers = args
	return f.containers, f.err
}

func (f *fileContainerFakeClient) ListItems(_ context.Context, args filecontainers.ListItemsArgs) ([]filecontainers.Item, error) {
	f.gotItems = args
	return f.items, f.err
}

// fileContainerRead runs a data source's Read against a config of the given
// attribute values (every other attribute null).
func fileContainerRead(t *testing.T, ds datasource.DataSource, fake *fileContainerFakeClient, values map[string]tftypes.Value) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	switch d := ds.(type) {
	case *FileContainersDataSource:
		d.client = &client.AggregatedClient{FileContainersClient: fake, Ctx: ctx}
	case *FileContainerItemsDataSource:
		d.client = &client.AggregatedClient{FileContainersClient: fake, Ctx: ctx}
	}
	var sResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &sResp)
	require.False(t, sResp.Diagnostics.HasError(), "%v", sResp.Diagnostics)
	require.Empty(t, sResp.Schema.ValidateImplementation(ctx))
	typ := sResp.Schema.Type().TerraformType(ctx)
	obj, ok := typ.(tftypes.Object)
	require.True(t, ok)
	vals := make(map[string]tftypes.Value, len(obj.AttributeTypes))
	for name, at := range obj.AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	for k, v := range values {
		vals[k] = v
	}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, vals)}}, resp)
	return resp
}

func fileContainerStrings(values ...string) tftypes.Value {
	elems := make([]tftypes.Value, 0, len(values))
	for _, v := range values {
		elems = append(elems, tftypes.NewValue(tftypes.String, v))
	}
	return tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, elems)
}

func fileContainerStr(v string) *string { return &v }
func fileContainerNum(v int64) *int64   { return &v }

func TestFileContainersDataSource_ListsOrderedByIDAndSendsFilters(t *testing.T) {
	fake := &fileContainerFakeClient{containers: []filecontainers.Container{
		{ID: 20, Name: fileContainerStr("BUILD_2"), ArtifactURI: fileContainerStr("vstfs:///Build/Build/2"), Size: fileContainerNum(-1), ScopeIdentifier: fileContainerStr("scope-1")},
		{ID: 3, Name: fileContainerStr("BUILD_1"), Size: fileContainerNum(2048), SecurityToken: fileContainerStr(""), CreatedBy: fileContainerStr("user-1"), DateCreated: fileContainerStr("2024-10-26T07:38:11.15Z")},
	}}

	resp := fileContainerRead(t, NewFileContainersDataSource(), fake, map[string]tftypes.Value{
		"scope":         tftypes.NewValue(tftypes.String, "scope-1"),
		"artifact_uris": fileContainerStrings("vstfs:///Build/Build/1", "vstfs:///Build/Build/2"),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "scope-1", fake.gotContainers.Scope)
	assert.Equal(t, "vstfs:///Build/Build/1,vstfs:///Build/Build/2", fake.gotContainers.ArtifactURIs)

	var entries []fileContainerEntry
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("containers"), &entries).HasError())
	require.Len(t, entries, 2)
	assert.Equal(t, int64(3), entries[0].ID.ValueInt64())
	assert.Equal(t, "BUILD_1", entries[0].Name.ValueString())
	assert.Equal(t, int64(2048), entries[0].Size.ValueInt64())
	assert.Equal(t, "user-1", entries[0].CreatedBy.ValueString())
	assert.True(t, entries[0].ArtifactURI.IsNull(), "a field the service omits is null")
	assert.Equal(t, int64(20), entries[1].ID.ValueInt64())
	assert.Equal(t, int64(-1), entries[1].Size.ValueInt64(), "an untracked size is kept as the service reports it")
}

func TestFileContainersDataSource_NoContainersIsAnEmptyList(t *testing.T) {
	fake := &fileContainerFakeClient{}
	resp := fileContainerRead(t, NewFileContainersDataSource(), fake, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, fake.gotContainers.Scope)
	assert.Empty(t, fake.gotContainers.ArtifactURIs)

	var entries []fileContainerEntry
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("containers"), &entries).HasError())
	assert.NotNil(t, entries)
	assert.Empty(t, entries)
}

func TestFileContainersDataSource_ReturnsTheClientError(t *testing.T) {
	resp := fileContainerRead(t, NewFileContainersDataSource(), &fileContainerFakeClient{err: errors.New("kaboom")}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "kaboom")
}

func TestFileContainersDataSource_NeedsAConfiguredClient(t *testing.T) {
	ds := NewFileContainersDataSource()
	var sResp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &sResp)
	typ := sResp.Schema.Type().TerraformType(context.Background())
	obj := typ.(tftypes.Object)
	vals := map[string]tftypes.Value{}
	for name, at := range obj.AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, vals)}}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}
