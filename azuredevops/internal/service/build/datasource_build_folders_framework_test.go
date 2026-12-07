//go:build all || build

package build

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func build05FoldersConfig(path, order string) *buildFoldersModel {
	m := &buildFoldersModel{ID: types.StringNull(), ProjectID: types.StringValue("proj"), Path: types.StringNull(), QueryOrder: types.StringNull()}
	if path != "" {
		m.Path = types.StringValue(path)
	}
	if order != "" {
		m.QueryOrder = types.StringValue(order)
	}
	return m
}

func TestBuildFolders_SchemaAndMetadata(t *testing.T) {
	t.Parallel()
	s := build05Schema(t, NewBuildFoldersDataSource())
	assert.True(t, s.Attributes["project_id"].IsRequired())
	assert.True(t, s.Attributes["path"].IsOptional())
	assert.True(t, s.Attributes["folders"].IsComputed())
	var resp datasource.MetadataResponse
	NewBuildFoldersDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_build_folders", resp.TypeName)
}

func TestBuildFolders_ReadPassesFiltersAndMapsRows(t *testing.T) {
	t.Parallel()
	env := build05NewEnv(t)
	created := &azuredevops.Time{Time: time.Date(2026, 7, 3, 6, 0, 0, 0, time.UTC)}
	env.mock.EXPECT().GetFolders(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.GetFoldersArgs) (*[]build.Folder, error) {
			require.NotNil(t, args.Project)
			assert.Equal(t, "proj", *args.Project)
			require.NotNil(t, args.Path)
			assert.Equal(t, `\Team`, *args.Path)
			require.NotNil(t, args.QueryOrder)
			assert.Equal(t, build.FolderQueryOrderValues.FolderAscending, *args.QueryOrder)
			return &[]build.Folder{
				{
					Path: build05Str(`\Team`), Description: build05Str("top"), CreatedOn: created, LastChangedDate: created,
					CreatedBy: &webapi.IdentityRef{Id: build05Str("id-1"), DisplayName: build05Str("Ada")},
				},
				{Path: build05Str(`\Team\Sub`)},
			}, nil
		},
	)
	resp := build05DataSourceRead(t, &BuildFoldersDataSource{client: env.client}, build05FoldersConfig(`\Team`, "folderAscending"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var out buildFoldersModel
	require.False(t, resp.State.Get(context.Background(), &out).HasError())

	assert.Equal(t, `proj/\Team`, out.ID.ValueString())
	require.Len(t, out.Folders, 2)
	assert.Equal(t, `\Team`, out.Folders[0].Path.ValueString())
	assert.Equal(t, "top", out.Folders[0].Description.ValueString())
	assert.Equal(t, "2026-07-03T06:00:00Z", out.Folders[0].CreatedOn.ValueString())
	assert.Equal(t, "Ada", out.Folders[0].CreatedByDisplayName.ValueString())
	assert.Equal(t, "id-1", out.Folders[0].CreatedByID.ValueString())
	assert.True(t, out.Folders[0].LastChangedByID.IsNull())
	assert.True(t, out.Folders[1].Description.IsNull())
}

func TestBuildFolders_ReadWithoutFilters(t *testing.T) {
	t.Parallel()
	env := build05NewEnv(t)
	env.mock.EXPECT().GetFolders(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.GetFoldersArgs) (*[]build.Folder, error) {
			assert.Nil(t, args.Path)
			assert.Nil(t, args.QueryOrder)
			return &[]build.Folder{}, nil
		},
	)
	resp := build05DataSourceRead(t, &BuildFoldersDataSource{client: env.client}, build05FoldersConfig("", ""))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var out buildFoldersModel
	require.False(t, resp.State.Get(context.Background(), &out).HasError())
	assert.Equal(t, "proj", out.ID.ValueString())
	assert.NotNil(t, out.Folders)
	assert.Empty(t, out.Folders)
}

func TestBuildFolders_ReadError(t *testing.T) {
	t.Parallel()
	env := build05NewEnv(t)
	env.mock.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(nil, build05Err(500, "Boom", "boom"))
	resp := build05DataSourceRead(t, &BuildFoldersDataSource{client: env.client}, build05FoldersConfig("", ""))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Error reading build folders")
}
