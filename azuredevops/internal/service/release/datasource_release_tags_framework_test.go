//go:build all || release

package release

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseruntimereads"
)

func TestReleaseTagsDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewReleaseTagsDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_release_tags", resp.TypeName)
}

func TestReleaseTagsDataSource_Configure(t *testing.T) {
	releaseRuntimeTestConfigure(t, NewReleaseTagsDataSource().(datasource.DataSourceWithConfigure))
}

func TestReleaseTagsDataSource_ReadReturnsTheTagsInServiceOrder(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockReleaseruntimereadsClient(ctrl)
	clients := &client.AggregatedClient{ReleaseRuntimeReadsClient: reads, Ctx: context.Background()}

	project, releaseID := "AdventureWorks", 9
	reads.EXPECT().
		GetReleaseTags(gomock.Any(), releaseruntimereads.GetReleaseTagsArgs{Project: &project, ReleaseId: &releaseID}).
		Return(&[]string{"hotfix", "canary"}, nil)

	var out releaseTagsDataModel
	resp := releaseRuntimeTestRead(t, NewReleaseTagsDataSource(), clients, &releaseTagsDataModel{
		ProjectID: types.StringValue(project),
		ReleaseID: types.Int64Value(int64(releaseID)),
		Tags:      types.ListNull(types.StringType),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)

	assert.Equal(t, "release-tags-AdventureWorks-9", out.ID.ValueString())
	var tags []string
	require.False(t, out.Tags.ElementsAs(context.Background(), &tags, false).HasError())
	assert.Equal(t, []string{"hotfix", "canary"}, tags)
}

func TestReleaseTagsDataSource_ReadOfAReleaseWithoutTagsIsAnEmptyList(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockReleaseruntimereadsClient(ctrl)
	clients := &client.AggregatedClient{ReleaseRuntimeReadsClient: reads, Ctx: context.Background()}
	reads.EXPECT().GetReleaseTags(gomock.Any(), gomock.Any()).Return(&[]string{}, nil)

	var out releaseTagsDataModel
	resp := releaseRuntimeTestRead(t, NewReleaseTagsDataSource(), clients, &releaseTagsDataModel{
		ProjectID: types.StringValue("p"), ReleaseID: types.Int64Value(1), Tags: types.ListNull(types.StringType),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.False(t, out.Tags.IsNull())
	assert.Empty(t, out.Tags.Elements())
}

func TestReleaseTagsDataSource_ReadSurfacesServiceError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockReleaseruntimereadsClient(ctrl)
	clients := &client.AggregatedClient{ReleaseRuntimeReadsClient: reads, Ctx: context.Background()}
	reads.EXPECT().GetReleaseTags(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp := releaseRuntimeTestRead(t, NewReleaseTagsDataSource(), clients, &releaseTagsDataModel{
		ProjectID: types.StringValue("p"), ReleaseID: types.Int64Value(1), Tags: types.ListNull(types.StringType),
	}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}
