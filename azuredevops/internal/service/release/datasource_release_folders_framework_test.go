//go:build all || data_release_folders

package release

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func TestReleaseFoldersDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewReleaseFoldersDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_release_folders", resp.TypeName)
}

func TestReleaseFoldersDataSource_Configure(t *testing.T) {
	releaseDataSourceTestConfigure(t, NewReleaseFoldersDataSource().(datasource.DataSourceWithConfigure))
}

func TestReleaseFoldersDataSource_QueryOrderValidator(t *testing.T) {
	var schemaResp datasource.SchemaResponse
	NewReleaseFoldersDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	attr, ok := schemaResp.Schema.Attributes["query_order"]
	require.True(t, ok)
	require.True(t, attr.IsOptional())
	validators := attr.(interface{ StringValidators() []validator.String }).StringValidators()
	require.NotEmpty(t, validators)

	for value, accepted := range map[string]bool{
		"none": true, "ascending": true, "descending": true,
		"Ascending": false, "random": false, "": false,
	} {
		resp := validator.StringResponse{}
		for _, v := range validators {
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, &resp)
		}
		assert.Equal(t, accepted, !resp.Diagnostics.HasError(), "query_order %q", value)
	}
}

func TestReleaseFoldersDataSource_ReadPassesPathAndQueryOrder(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	releaseClient := azdosdkmocks.NewMockReleaseClient(ctrl)
	clients := &client.AggregatedClient{ReleaseClient: releaseClient, Ctx: context.Background()}

	projectID := uuid.NewString()
	path := "\\Team"
	order := releaseapi.FolderPathQueryOrderValues.Descending
	created := time.Date(2026, time.May, 6, 7, 8, 9, 0, time.UTC)
	releaseClient.EXPECT().
		GetFolders(clients.Ctx, releaseapi.GetFoldersArgs{Project: &projectID, Path: &path, QueryOrder: &order}).
		Return(&[]releaseapi.Folder{
			{
				Path:            converter.String("\\Team\\B"),
				Description:     converter.String("second"),
				CreatedBy:       &webapi.IdentityRef{DisplayName: converter.String("Ada Lovelace")},
				CreatedOn:       &azuredevops.Time{Time: created},
				LastChangedBy:   &webapi.IdentityRef{DisplayName: converter.String("Grace Hopper")},
				LastChangedDate: &azuredevops.Time{Time: created.Add(time.Hour)},
			},
			{Path: converter.String("\\Team\\A")},
		}, nil)

	var out releaseFoldersDataModel
	resp := releaseDataSourceTestRead(t, NewReleaseFoldersDataSource(), clients, &releaseFoldersDataModel{
		ProjectID:  types.StringValue(projectID),
		Path:       types.StringValue(path),
		QueryOrder: types.StringValue("descending"),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)

	require.Len(t, out.Folders, 2)
	assert.Equal(t, "\\Team\\B", out.Folders[0].Path.ValueString())
	assert.Equal(t, "second", out.Folders[0].Description.ValueString())
	assert.Equal(t, "Ada Lovelace", out.Folders[0].CreatedBy.ValueString())
	assert.Equal(t, "2026-05-06T07:08:09Z", out.Folders[0].CreatedOn.ValueString())
	assert.Equal(t, "Grace Hopper", out.Folders[0].LastChangedBy.ValueString())
	assert.Equal(t, "2026-05-06T08:08:09Z", out.Folders[0].LastChangedDate.ValueString())
	assert.Equal(t, "\\Team\\A", out.Folders[1].Path.ValueString())
	assert.False(t, out.Folders[1].Description.IsNull())
	assert.Empty(t, out.Folders[1].CreatedBy.ValueString())
}

func TestReleaseFoldersDataSource_ReadWithoutOptionalArgumentsListsAllFolders(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	releaseClient := azdosdkmocks.NewMockReleaseClient(ctrl)
	clients := &client.AggregatedClient{ReleaseClient: releaseClient, Ctx: context.Background()}

	projectID := uuid.NewString()
	releaseClient.EXPECT().
		GetFolders(clients.Ctx, releaseapi.GetFoldersArgs{Project: &projectID}).
		Return(&[]releaseapi.Folder{}, nil)

	var out releaseFoldersDataModel
	resp := releaseDataSourceTestRead(t, NewReleaseFoldersDataSource(), clients, &releaseFoldersDataModel{ProjectID: types.StringValue(projectID)}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.NotNil(t, out.Folders)
	assert.Empty(t, out.Folders)
	assert.NotEmpty(t, out.ID.ValueString())
}

func TestReleaseFoldersDataSource_ReadSurfacesServiceError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	releaseClient := azdosdkmocks.NewMockReleaseClient(ctrl)
	clients := &client.AggregatedClient{ReleaseClient: releaseClient, Ctx: context.Background()}
	releaseClient.EXPECT().GetFolders(clients.Ctx, gomock.Any()).Return(nil, errors.New("boom"))

	resp := releaseDataSourceTestRead(t, NewReleaseFoldersDataSource(), clients, &releaseFoldersDataModel{ProjectID: types.StringValue(uuid.NewString())}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}
