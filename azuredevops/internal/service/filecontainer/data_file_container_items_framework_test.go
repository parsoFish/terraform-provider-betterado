//go:build all || filecontainer

package filecontainer

import (
	"context"
	"errors"
	"math/big"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/filecontainers"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func fileContainerItemsConfig(containerID int64) map[string]tftypes.Value {
	return map[string]tftypes.Value{"container_id": tftypes.NewValue(tftypes.Number, big.NewFloat(float64(containerID)))}
}

func TestFileContainerItemsDataSource_ListsOrderedByPathAndSendsTheArguments(t *testing.T) {
	artifactID := uint64(105070671)
	fake := &fileContainerFakeClient{items: []filecontainers.Item{
		{
			ContainerID: 77, Path: fileContainerStr("attachments/note.md"), ItemType: fileContainerStr("file"), Status: fileContainerStr("created"),
			FileLength: fileContainerNum(19), FileEncoding: fileContainerNum(1), FileType: fileContainerNum(1), ArtifactID: &artifactID,
			BlobMetadata: &filecontainers.BlobMetadata{ArtifactHash: fileContainerStr("B4E3"), ArtifactID: &artifactID, ScopeIdentifier: fileContainerStr("scope-1")},
		},
		{ContainerID: 77, Path: fileContainerStr("attachments"), ItemType: fileContainerStr("folder"), ContentID: fileContainerStr(""), CreatedBy: fileContainerStr("user-1")},
	}}

	cfg := fileContainerItemsConfig(77)
	cfg["scope"] = tftypes.NewValue(tftypes.String, "scope-1")
	cfg["item_path"] = tftypes.NewValue(tftypes.String, "attachments")
	cfg["is_shallow"] = tftypes.NewValue(tftypes.Bool, true)
	cfg["include_blob_metadata"] = tftypes.NewValue(tftypes.Bool, true)
	resp := fileContainerRead(t, NewFileContainerItemsDataSource(), fake, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, filecontainers.ListItemsArgs{ContainerID: 77, Scope: "scope-1", ItemPath: "attachments", IsShallow: true, IncludeBlobMetadata: true}, fake.gotItems)

	var items []fileContainerItem
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("items"), &items).HasError())
	require.Len(t, items, 2)
	assert.Equal(t, "attachments", items[0].Path.ValueString())
	assert.Equal(t, "folder", items[0].ItemType.ValueString())
	assert.Equal(t, "user-1", items[0].CreatedBy.ValueString())
	assert.Nil(t, items[0].BlobMetadata)
	assert.True(t, items[0].FileLength.IsNull())
	assert.Equal(t, "attachments/note.md", items[1].Path.ValueString())
	assert.Equal(t, int64(19), items[1].FileLength.ValueInt64())
	assert.Equal(t, int64(105070671), items[1].ArtifactID.ValueInt64())
	require.NotNil(t, items[1].BlobMetadata)
	assert.Equal(t, "B4E3", items[1].BlobMetadata.ArtifactHash.ValueString())
	assert.True(t, items[1].BlobMetadata.SessionID.IsNull())
}

func TestFileContainerItemsDataSource_NoItemsIsAnEmptyList(t *testing.T) {
	resp := fileContainerRead(t, NewFileContainerItemsDataSource(), &fileContainerFakeClient{}, fileContainerItemsConfig(1))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var items []fileContainerItem
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("items"), &items).HasError())
	assert.NotNil(t, items)
	assert.Empty(t, items)
}

func TestFileContainerItemsDataSource_RejectsANegativeContainerID(t *testing.T) {
	fake := &fileContainerFakeClient{}
	resp := fileContainerRead(t, NewFileContainerItemsDataSource(), fake, fileContainerItemsConfig(-5))
	require.True(t, resp.Diagnostics.HasError())
	assert.Zero(t, fake.gotItems.ContainerID)
}

func TestFileContainerItemsDataSource_ReturnsTheClientError(t *testing.T) {
	resp := fileContainerRead(t, NewFileContainerItemsDataSource(), &fileContainerFakeClient{err: errors.New("container not found")}, fileContainerItemsConfig(1))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "container not found")
}
