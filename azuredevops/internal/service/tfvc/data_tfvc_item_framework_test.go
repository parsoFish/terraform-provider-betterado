//go:build all || tfvc

package tfvc

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/tfvc"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func tfvcItemTestConfig() tfvcItemModel {
	return tfvcItemModel{
		ID: types.StringNull(), ProjectID: types.StringNull(), Path: types.StringValue("$/Contoso Web/src/main.txt"),
		Version: types.StringNull(), VersionType: types.StringNull(), VersionOption: types.StringNull(),
		IncludeContent: types.BoolNull(), RecursionLevel: types.StringNull(),
		IsFolder: types.BoolNull(), IsSymLink: types.BoolNull(), IsBranch: types.BoolNull(), IsPendingChange: types.BoolNull(),
		DeletionID: types.Int64Null(), Encoding: types.Int64Null(), HashValue: types.StringNull(), Size: types.Int64Null(),
		ChangesetID: types.Int64Null(), ChangeDate: types.StringNull(), ContentType: types.StringNull(), Content: types.StringNull(),
		Items: types.ListNull(types.ObjectType{AttrTypes: tfvcItemChildAttrTypes}),
	}
}

func tfvcItemTestAPI(p string, folder bool, version int) git.TfvcItem {
	size := uint64(12)
	return git.TfvcItem{
		Path: converter.String(p), IsFolder: converter.Bool(folder), IsSymLink: converter.Bool(false), IsBranch: converter.Bool(false),
		IsPendingChange: converter.Bool(false), Encoding: converter.Int(65001), HashValue: converter.String("aGFzaA=="),
		Size: &size, Version: &version, ChangeDate: tfvcTestTime(),
		ContentMetadata: &git.FileContentMetadata{ContentType: converter.String("text/plain")},
	}
}

func TestTfvcItemDataSource_readsTheItemAtAVersionWithItsContent(t *testing.T) {
	tfvcMock := tfvcTestMock(t)
	item := tfvcItemTestAPI("$/Contoso Web/src/main.txt", false, 4)
	withContent := item
	withContent.Content = converter.String("hello")
	var sent []tfvc.GetItemArgs
	tfvcMock.EXPECT().GetItem(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ interface{}, args tfvc.GetItemArgs) (*git.TfvcItem, error) {
			sent = append(sent, args)
			if args.IncludeContent != nil && *args.IncludeContent {
				return &withContent, nil
			}
			return &item, nil
		},
	).Times(2)
	cfg := tfvcItemTestConfig()
	cfg.ProjectID = types.StringValue(tfvcTestProject)
	cfg.Version = types.StringValue("3")
	cfg.VersionType = types.StringValue("changeset")
	cfg.VersionOption = types.StringValue("previous")
	cfg.IncludeContent = types.BoolValue(true)
	resp, got := tfvcTestRead(t, NewTfvcItemDataSource(), tfvcMock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, sent, 2)
	assert.Nil(t, sent[0].IncludeContent, "the metadata is read first, without the content")
	assert.True(t, *sent[1].IncludeContent)
	for _, args := range sent {
		assert.Equal(t, tfvcTestProject, *args.Project)
		assert.Equal(t, "$/Contoso Web/src/main.txt", *args.Path)
		assert.Equal(t, "3", *args.VersionDescriptor.Version)
		assert.Equal(t, git.TfvcVersionTypeValues.Changeset, *args.VersionDescriptor.VersionType)
		assert.Equal(t, git.TfvcVersionOptionValues.Previous, *args.VersionDescriptor.VersionOption)
	}

	assert.Equal(t, tfvcTestProject+"/$/Contoso Web/src/main.txt", got.ID.ValueString())
	assert.False(t, got.IsFolder.ValueBool())
	assert.Equal(t, int64(4), got.ChangesetID.ValueInt64())
	assert.Equal(t, int64(12), got.Size.ValueInt64())
	assert.Equal(t, int64(65001), got.Encoding.ValueInt64())
	assert.Equal(t, "aGFzaA==", got.HashValue.ValueString())
	assert.Equal(t, "text/plain", got.ContentType.ValueString())
	assert.Equal(t, "2026-01-02T03:04:05Z", got.ChangeDate.ValueString())
	assert.Equal(t, "hello", got.Content.ValueString())
	assert.Empty(t, got.Items.Elements())
	assert.False(t, got.Items.IsNull())
}

func TestTfvcItemDataSource_aFolderHasNoContentAndIsNotAskedForIt(t *testing.T) {
	tfvcMock := tfvcTestMock(t)
	folder := tfvcItemTestAPI("$/Contoso Web/src", true, 2)
	// One call only: the service refuses the content of a folder.
	tfvcMock.EXPECT().GetItem(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ interface{}, args tfvc.GetItemArgs) (*git.TfvcItem, error) {
			assert.Nil(t, args.IncludeContent)
			return &folder, nil
		},
	).Times(1)
	cfg := tfvcItemTestConfig()
	cfg.Path = types.StringValue("$/Contoso Web/src")
	cfg.IncludeContent = types.BoolValue(true)
	resp, got := tfvcTestRead(t, NewTfvcItemDataSource(), tfvcMock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, got.IsFolder.ValueBool())
	assert.True(t, got.Content.IsNull())
}

func TestTfvcItemDataSource_contentIsOnlyReadWhenAskedFor(t *testing.T) {
	tfvcMock := tfvcTestMock(t)
	item := tfvcItemTestAPI("$/Contoso Web/src/main.txt", false, 4)
	tfvcMock.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(&item, nil).Times(1)
	resp, got := tfvcTestRead(t, NewTfvcItemDataSource(), tfvcMock, tfvcItemTestConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, got.Content.IsNull())
	assert.Equal(t, "$/Contoso Web/src/main.txt", got.ID.ValueString(), "without a project the id is the path")
}

func TestTfvcItemDataSource_aContentErrorIsReturned(t *testing.T) {
	tfvcMock := tfvcTestMock(t)
	item := tfvcItemTestAPI("$/Contoso Web/src/main.txt", false, 4)
	gomock.InOrder(
		tfvcMock.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(&item, nil),
		tfvcMock.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(nil, assert.AnError),
	)
	cfg := tfvcItemTestConfig()
	cfg.IncludeContent = types.BoolValue(true)
	resp, _ := tfvcTestRead(t, NewTfvcItemDataSource(), tfvcMock, cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), assert.AnError.Error())
}

func TestTfvcItemDataSource_listsTheChildrenWithoutTheFolderItself(t *testing.T) {
	tfvcMock := tfvcTestMock(t)
	folder := tfvcItemTestAPI("$/Contoso Web/src", true, 2)
	tfvcMock.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(&folder, nil)
	var sent tfvc.GetItemsArgs
	tfvcMock.EXPECT().GetItems(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ interface{}, args tfvc.GetItemsArgs) (*[]git.TfvcItem, error) {
			sent = args
			return &[]git.TfvcItem{
				tfvcItemTestAPI("$/Contoso Web/src/", true, 2),
				tfvcItemTestAPI("$/Contoso Web/src/a.txt", false, 3),
				tfvcItemTestAPI("$/Contoso Web/src/b", true, 4),
			}, nil
		},
	)
	cfg := tfvcItemTestConfig()
	cfg.Path = types.StringValue("$/Contoso Web/src")
	cfg.RecursionLevel = types.StringValue("one_level")
	resp, got := tfvcTestRead(t, NewTfvcItemDataSource(), tfvcMock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "$/Contoso Web/src", *sent.ScopePath)
	assert.Equal(t, git.VersionControlRecursionTypeValues.OneLevel, *sent.RecursionLevel)
	assert.True(t, got.IsFolder.ValueBool())
	items := got.Items.Elements()
	require.Len(t, items, 2)
	first := items[0].(types.Object).Attributes()
	assert.Equal(t, "$/Contoso Web/src/a.txt", first["path"].(types.String).ValueString())
	assert.Equal(t, int64(3), first["changeset_id"].(types.Int64).ValueInt64())
}

func TestTfvcItemDataSource_fullRecursionAsksForFull(t *testing.T) {
	tfvcMock := tfvcTestMock(t)
	folder := tfvcItemTestAPI("$/", true, 1)
	tfvcMock.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(&folder, nil)
	tfvcMock.EXPECT().GetItems(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ interface{}, args tfvc.GetItemsArgs) (*[]git.TfvcItem, error) {
			assert.Equal(t, git.VersionControlRecursionTypeValues.Full, *args.RecursionLevel)
			return &[]git.TfvcItem{tfvcItemTestAPI("$/", true, 1)}, nil
		},
	)
	cfg := tfvcItemTestConfig()
	cfg.Path = types.StringValue("$/")
	cfg.RecursionLevel = types.StringValue("full")
	resp, got := tfvcTestRead(t, NewTfvcItemDataSource(), tfvcMock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, got.Items.Elements())
}

func TestTfvcItemDataSource_versionAndTypeGoTogether(t *testing.T) {
	cfg := tfvcItemTestConfig()
	cfg.Version = types.StringValue("3")
	resp, _ := tfvcTestRead(t, NewTfvcItemDataSource(), tfvcTestMock(t), cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "version_type")

	cfg = tfvcItemTestConfig()
	cfg.VersionType = types.StringValue("changeset")
	resp, _ = tfvcTestRead(t, NewTfvcItemDataSource(), tfvcTestMock(t), cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "needs version")
}

func TestTfvcItemDataSource_aMissingItemIsAnError(t *testing.T) {
	tfvcMock := tfvcTestMock(t)
	tfvcMock.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(nil, assert.AnError)
	resp, _ := tfvcTestRead(t, NewTfvcItemDataSource(), tfvcMock, tfvcItemTestConfig())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), assert.AnError.Error())
}

func TestTfvcItemDataSource_flagsTheServiceLeavesOutAreFalse(t *testing.T) {
	tfvcMock := tfvcTestMock(t)
	// The service leaves a flag out of its answer when it is false.
	tfvcMock.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(&git.TfvcItem{Path: converter.String("$/"), IsFolder: converter.Bool(true)}, nil)
	cfg := tfvcItemTestConfig()
	cfg.Path = types.StringValue("$/")
	resp, got := tfvcTestRead(t, NewTfvcItemDataSource(), tfvcMock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, got.IsFolder.ValueBool())
	for name, flag := range map[string]types.Bool{"is_sym_link": got.IsSymLink, "is_branch": got.IsBranch, "is_pending_change": got.IsPendingChange} {
		assert.False(t, flag.IsNull(), name)
		assert.False(t, flag.ValueBool(), name)
	}
}
