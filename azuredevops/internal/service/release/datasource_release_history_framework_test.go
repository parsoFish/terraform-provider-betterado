//go:build all || release

package release

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseruntimereads"
)

func TestReleaseHistoryDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewReleaseHistoryDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_release_history", resp.TypeName)
}

func TestReleaseHistoryDataSource_Configure(t *testing.T) {
	releaseRuntimeTestConfigure(t, NewReleaseHistoryDataSource().(datasource.DataSourceWithConfigure))
}

func TestReleaseHistoryDataSource_ReadMapsEveryRevision(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockReleaseruntimereadsClient(ctrl)
	clients := &client.AggregatedClient{ReleaseRuntimeReadsClient: reads, Ctx: context.Background()}

	project, releaseID := "Contoso Web", 12
	changed := time.Date(2026, 12, 7, 10, 30, 0, 0, time.UTC)
	reads.EXPECT().
		GetReleaseHistory(gomock.Any(), releaseruntimereads.GetReleaseHistoryArgs{Project: &project, ReleaseId: &releaseID}).
		Return(&[]releaseapi.ReleaseRevision{
			{
				Comment:                    converter.String("Created release"),
				ChangeType:                 converter.String("Add"),
				ChangeDetails:              converter.String("Release created"),
				DefinitionSnapshotRevision: converter.Int(3),
				ChangedBy:                  &webapi.IdentityRef{DisplayName: converter.String("Ada Lovelace")},
				ChangedDate:                &azuredevops.Time{Time: changed},
			},
			{ChangeType: converter.String("Update")},
		}, nil)

	var out releaseHistoryDataModel
	resp := releaseRuntimeTestRead(t, NewReleaseHistoryDataSource(), clients, &releaseHistoryDataModel{
		ProjectID: types.StringValue(project),
		ReleaseID: types.Int64Value(int64(releaseID)),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)

	assert.Equal(t, "release-history-Contoso Web-12", out.ID.ValueString())
	require.Len(t, out.Revisions, 2)
	first := out.Revisions[0]
	assert.Equal(t, "Created release", first.Comment.ValueString())
	assert.Equal(t, "Add", first.ChangeType.ValueString())
	assert.Equal(t, "Release created", first.ChangeDetails.ValueString())
	assert.EqualValues(t, 3, first.DefinitionSnapshotRevision.ValueInt64())
	assert.Equal(t, "Ada Lovelace", first.ChangedBy.ValueString())
	assert.Equal(t, "2026-12-07T10:30:00Z", first.ChangedDate.ValueString())
	second := out.Revisions[1]
	assert.Equal(t, "Update", second.ChangeType.ValueString())
	assert.False(t, second.Comment.IsNull(), "an absent value is empty, not null")
	assert.Empty(t, second.ChangedBy.ValueString())
}

func TestReleaseHistoryDataSource_ReadOfAReleaseWithoutHistoryIsAnEmptyList(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockReleaseruntimereadsClient(ctrl)
	clients := &client.AggregatedClient{ReleaseRuntimeReadsClient: reads, Ctx: context.Background()}
	reads.EXPECT().GetReleaseHistory(gomock.Any(), gomock.Any()).Return(&[]releaseapi.ReleaseRevision{}, nil)

	var out releaseHistoryDataModel
	resp := releaseRuntimeTestRead(t, NewReleaseHistoryDataSource(), clients, &releaseHistoryDataModel{
		ProjectID: types.StringValue("p"), ReleaseID: types.Int64Value(3),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.NotNil(t, out.Revisions)
	assert.Empty(t, out.Revisions)
}

func TestReleaseHistoryDataSource_ReadSurfacesServiceError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockReleaseruntimereadsClient(ctrl)
	clients := &client.AggregatedClient{ReleaseRuntimeReadsClient: reads, Ctx: context.Background()}
	reads.EXPECT().GetReleaseHistory(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp := releaseRuntimeTestRead(t, NewReleaseHistoryDataSource(), clients, &releaseHistoryDataModel{
		ProjectID: types.StringValue("p"), ReleaseID: types.Int64Value(3),
	}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}
