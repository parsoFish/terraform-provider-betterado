//go:build all || data_release_agent_artifacts

package release

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseinstancereads"
)

func TestReleaseAgentArtifactsDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewReleaseAgentArtifactsDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_release_agent_artifacts", resp.TypeName)
}

func TestReleaseAgentArtifactsDataSource_Configure(t *testing.T) {
	releaseDataSourceTestConfigure(t, NewReleaseAgentArtifactsDataSource().(datasource.DataSourceWithConfigure))
}

func TestReleaseAgentArtifactsDataSource_ReadMapsEveryArtifact(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockReleaseinstancereadsClient(ctrl)
	clients := &client.AggregatedClient{ReleaseInstanceReadsClient: reads, Ctx: context.Background()}

	projectID := uuid.NewString()
	releaseID := 12
	build := releaseapi.AgentArtifactTypeValues.Build
	reads.EXPECT().
		GetAgentArtifactDefinitions(gomock.Any(), releaseinstancereads.GetAgentArtifactDefinitionsArgs{Project: &projectID, ReleaseId: &releaseID}).
		Return(&[]releaseapi.AgentArtifactDefinition{
			{
				Alias:        converter.String("_build"),
				ArtifactType: &build,
				Name:         converter.String("Contoso Web CI"),
				Version:      converter.String("1042"),
				Details:      converter.String(`{"branch":"main"}`),
			},
			{Alias: converter.String("_scripts")},
		}, nil)

	var out releaseAgentArtifactsDataModel
	resp := releaseDataSourceTestRead(t, NewReleaseAgentArtifactsDataSource(), clients, &releaseAgentArtifactsDataModel{
		ProjectID: types.StringValue(projectID),
		ReleaseID: types.Int64Value(int64(releaseID)),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)

	assert.Equal(t, "release-agent-artifacts-"+projectID+"-12", out.ID.ValueString())
	require.Len(t, out.Artifacts, 2)
	first := out.Artifacts[0]
	assert.Equal(t, "_build", first.Alias.ValueString())
	assert.Equal(t, "build", first.ArtifactType.ValueString())
	assert.Equal(t, "Contoso Web CI", first.Name.ValueString())
	assert.Equal(t, "1042", first.Version.ValueString())
	assert.Equal(t, `{"branch":"main"}`, first.Details.ValueString())
	second := out.Artifacts[1]
	assert.Equal(t, "_scripts", second.Alias.ValueString())
	assert.False(t, second.Version.IsNull(), "an absent value is empty, not null")
	assert.Empty(t, second.Version.ValueString())
	assert.Empty(t, second.ArtifactType.ValueString())
}

func TestReleaseAgentArtifactsDataSource_ReadOfAReleaseWithoutArtifactsIsAnEmptyList(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockReleaseinstancereadsClient(ctrl)
	clients := &client.AggregatedClient{ReleaseInstanceReadsClient: reads, Ctx: context.Background()}
	reads.EXPECT().GetAgentArtifactDefinitions(gomock.Any(), gomock.Any()).Return(&[]releaseapi.AgentArtifactDefinition{}, nil)

	var out releaseAgentArtifactsDataModel
	resp := releaseDataSourceTestRead(t, NewReleaseAgentArtifactsDataSource(), clients, &releaseAgentArtifactsDataModel{
		ProjectID: types.StringValue(uuid.NewString()), ReleaseID: types.Int64Value(3),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.NotNil(t, out.Artifacts)
	assert.Empty(t, out.Artifacts)
}

func TestReleaseAgentArtifactsDataSource_ReadSurfacesServiceError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockReleaseinstancereadsClient(ctrl)
	clients := &client.AggregatedClient{ReleaseInstanceReadsClient: reads, Ctx: context.Background()}
	reads.EXPECT().GetAgentArtifactDefinitions(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp := releaseDataSourceTestRead(t, NewReleaseAgentArtifactsDataSource(), clients, &releaseAgentArtifactsDataModel{
		ProjectID: types.StringValue(uuid.NewString()), ReleaseID: types.Int64Value(3),
	}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}
