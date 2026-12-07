//go:build all || release

package release

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseruntimereads"
)

func TestReleaseIssuesDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewReleaseIssuesDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_release_issues", resp.TypeName)
}

func TestReleaseIssuesDataSource_Configure(t *testing.T) {
	releaseRuntimeTestConfigure(t, NewReleaseIssuesDataSource().(datasource.DataSourceWithConfigure))
}

func TestReleaseIssuesDataSource_ReadMapsEveryIssue(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockReleaseruntimereadsClient(ctrl)
	clients := &client.AggregatedClient{ReleaseRuntimeReadsClient: reads, Ctx: context.Background()}

	project, buildID := "Fabrikam", 175
	reads.EXPECT().
		GetBuildIssues(gomock.Any(), releaseruntimereads.GetBuildIssuesArgs{Project: &project, BuildId: &buildID}).
		Return(&[]releaseapi.Issue{
			{
				IssueType: converter.String("warning"),
				Message:   converter.String("trigger skipped"),
				Data:      &map[string]string{"definition": "Contoso Web", "branch": "main"},
			},
			{Message: converter.String("bare")},
		}, nil)

	var out releaseIssuesDataModel
	resp := releaseRuntimeTestRead(t, NewReleaseIssuesDataSource(), clients, &releaseIssuesDataModel{
		ProjectID: types.StringValue(project),
		BuildID:   types.Int64Value(int64(buildID)),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)

	assert.Equal(t, "release-issues-Fabrikam-175", out.ID.ValueString())
	require.Len(t, out.Issues, 2)
	assert.Equal(t, "warning", out.Issues[0].IssueType.ValueString())
	assert.Equal(t, "trigger skipped", out.Issues[0].Message.ValueString())
	data := map[string]string{}
	require.False(t, out.Issues[0].Data.ElementsAs(context.Background(), &data, false).HasError())
	assert.Equal(t, map[string]string{"definition": "Contoso Web", "branch": "main"}, data)
	assert.False(t, out.Issues[1].Data.IsNull(), "an issue without data has an empty map")
	assert.Empty(t, out.Issues[1].Data.Elements())
}

func TestReleaseIssuesDataSource_ReadOfABuildWithoutIssuesIsAnEmptyList(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockReleaseruntimereadsClient(ctrl)
	clients := &client.AggregatedClient{ReleaseRuntimeReadsClient: reads, Ctx: context.Background()}
	reads.EXPECT().GetBuildIssues(gomock.Any(), gomock.Any()).Return(&[]releaseapi.Issue{}, nil)

	var out releaseIssuesDataModel
	resp := releaseRuntimeTestRead(t, NewReleaseIssuesDataSource(), clients, &releaseIssuesDataModel{
		ProjectID: types.StringValue("p"), BuildID: types.Int64Value(1),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.NotNil(t, out.Issues)
	assert.Empty(t, out.Issues)
}

func TestReleaseIssuesDataSource_ReadSurfacesServiceError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockReleaseruntimereadsClient(ctrl)
	clients := &client.AggregatedClient{ReleaseRuntimeReadsClient: reads, Ctx: context.Background()}
	reads.EXPECT().GetBuildIssues(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp := releaseRuntimeTestRead(t, NewReleaseIssuesDataSource(), clients, &releaseIssuesDataModel{
		ProjectID: types.StringValue("p"), BuildID: types.Int64Value(1),
	}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}
