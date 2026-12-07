//go:build all || data_release

package release

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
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

func TestReleaseDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewReleaseDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_release", resp.TypeName)
}

func TestReleaseDataSource_Configure(t *testing.T) {
	releaseDataSourceTestConfigure(t, NewReleaseDataSource().(datasource.DataSourceWithConfigure))
}

func TestReleaseDataSource_ReadMapsTheRelease(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	releaseClient := azdosdkmocks.NewMockReleaseClient(ctrl)
	clients := &client.AggregatedClient{ReleaseClient: releaseClient, Ctx: context.Background()}

	projectID := uuid.NewString()
	releaseID := 8
	created := time.Date(2026, time.March, 4, 5, 6, 7, 0, time.UTC)
	status := releaseapi.ReleaseStatusValues.Active
	reason := releaseapi.ReleaseReasonValues.Manual
	envStatus := releaseapi.EnvironmentStatusValues.InProgress
	timeToDeploy := 1.5
	releaseClient.EXPECT().
		GetRelease(gomock.Any(), releaseapi.GetReleaseArgs{Project: &projectID, ReleaseId: &releaseID}).
		Return(&releaseapi.Release{
			Id:                         converter.Int(releaseID),
			Name:                       converter.String("Release-8"),
			Description:                converter.String("nightly"),
			Comment:                    converter.String("by hand"),
			Status:                     &status,
			Reason:                     &reason,
			KeepForever:                converter.Bool(true),
			ReleaseDefinition:          &releaseapi.ReleaseDefinitionShallowReference{Id: converter.Int(4), Name: converter.String("Contoso Web"), Path: converter.String(`\Team`)},
			ReleaseDefinitionRevision:  converter.Int(3),
			DefinitionSnapshotRevision: converter.Int(2),
			ReleaseNameFormat:          converter.String("Release-$(rev:r)"),
			PoolName:                   converter.String("Azure Pipelines"),
			LogsContainerUrl:           converter.String("https://example.invalid/logs"),
			TriggeringArtifactAlias:    converter.String("_build"),
			CreatedBy:                  &webapi.IdentityRef{DisplayName: converter.String("Ada Lovelace")},
			CreatedOn:                  &azuredevops.Time{Time: created},
			ModifiedBy:                 &webapi.IdentityRef{DisplayName: converter.String("Grace Hopper")},
			ModifiedOn:                 &azuredevops.Time{Time: created.Add(time.Hour)},
			Tags:                       &[]string{"nightly", "blue"},
			Variables: &map[string]releaseapi.ConfigurationVariableValue{
				"PLAIN":  {Value: converter.String("visible"), IsSecret: converter.Bool(false)},
				"SECRET": {IsSecret: converter.Bool(true)},
			},
			Artifacts: &[]releaseapi.Artifact{
				{Alias: converter.String("_build"), Type: converter.String("Build"), IsPrimary: converter.Bool(true), IsRetained: converter.Bool(false)},
			},
			Environments: &[]releaseapi.ReleaseEnvironment{
				{
					Id:                      converter.Int(21),
					Name:                    converter.String("Stage1"),
					Status:                  &envStatus,
					Rank:                    converter.Int(1),
					DefinitionEnvironmentId: converter.Int(5),
					TriggerReason:           converter.String("Manual"),
					TimeToDeploy:            &timeToDeploy,
					CreatedOn:               &azuredevops.Time{Time: created},
					PreDeployApprovals:      &[]releaseapi.ReleaseApproval{{Id: converter.Int(32)}, {Id: converter.Int(31)}},
				},
				{Id: converter.Int(22), Name: converter.String("Stage2")},
			},
		}, nil)

	var out releaseInstanceDataModel
	resp := releaseDataSourceTestRead(t, NewReleaseDataSource(), clients, &releaseInstanceDataModel{
		ProjectID: types.StringValue(projectID),
		ReleaseID: types.Int64Value(int64(releaseID)),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)

	assert.Equal(t, "release-"+projectID+"-8", out.ID.ValueString())
	assert.Equal(t, "Release-8", out.Name.ValueString())
	assert.Equal(t, "nightly", out.Description.ValueString())
	assert.Equal(t, "by hand", out.Comment.ValueString())
	assert.Equal(t, "active", out.Status.ValueString())
	assert.Equal(t, "manual", out.Reason.ValueString())
	assert.True(t, out.KeepForever.ValueBool())
	assert.Equal(t, int64(4), out.ReleaseDefinitionID.ValueInt64())
	assert.Equal(t, "Contoso Web", out.ReleaseDefinitionName.ValueString())
	assert.Equal(t, `\Team`, out.ReleaseDefinitionPath.ValueString())
	assert.Equal(t, int64(3), out.ReleaseDefinitionRevision.ValueInt64())
	assert.Equal(t, int64(2), out.DefinitionSnapshotRev.ValueInt64())
	assert.Equal(t, "Release-$(rev:r)", out.ReleaseNameFormat.ValueString())
	assert.Equal(t, "Azure Pipelines", out.PoolName.ValueString())
	assert.Equal(t, "_build", out.TriggeringArtifactAlias.ValueString())
	assert.Equal(t, "Ada Lovelace", out.CreatedBy.ValueString())
	assert.Equal(t, "2026-03-04T05:06:07Z", out.CreatedOn.ValueString())
	assert.Equal(t, "Grace Hopper", out.ModifiedBy.ValueString())
	assert.Equal(t, "2026-03-04T06:06:07Z", out.ModifiedOn.ValueString())
	assert.Equal(t, []string{"nightly", "blue"}, out.Tags)
	assert.Equal(t, map[string]string{"PLAIN": "visible", "SECRET": ""}, out.Variables)

	require.Len(t, out.Artifacts, 1)
	assert.Equal(t, "_build", out.Artifacts[0].Alias.ValueString())
	assert.Equal(t, "Build", out.Artifacts[0].Type.ValueString())
	assert.True(t, out.Artifacts[0].IsPrimary.ValueBool())
	assert.False(t, out.Artifacts[0].IsRetained.ValueBool())

	require.Len(t, out.Environments, 2)
	stage := out.Environments[0]
	assert.Equal(t, int64(21), stage.ID.ValueInt64())
	assert.Equal(t, "Stage1", stage.Name.ValueString())
	assert.Equal(t, "inProgress", stage.Status.ValueString())
	assert.Equal(t, int64(1), stage.Rank.ValueInt64())
	assert.Equal(t, int64(5), stage.DefinitionEnvironmentID.ValueInt64())
	assert.Equal(t, "Manual", stage.TriggerReason.ValueString())
	assert.InDelta(t, 1.5, stage.TimeToDeploy.ValueFloat64(), 0.0001)
	assert.Equal(t, "2026-03-04T05:06:07Z", stage.CreatedOn.ValueString())
	assert.Equal(t, []int64{31, 32}, stage.PreDeployApprovalStepIDs, "approval step ids are listed in ascending order")
	assert.NotNil(t, stage.PostDeployApprovalStepID)
	assert.Empty(t, stage.PostDeployApprovalStepID)
	assert.Empty(t, out.Environments[1].Status.ValueString())
	assert.False(t, out.Environments[1].Status.IsNull(), "an absent value is empty, not null")
}

func TestReleaseDataSource_ReadOfASparseReleaseHasNoNulls(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	releaseClient := azdosdkmocks.NewMockReleaseClient(ctrl)
	clients := &client.AggregatedClient{ReleaseClient: releaseClient, Ctx: context.Background()}
	releaseClient.EXPECT().GetRelease(gomock.Any(), gomock.Any()).Return(&releaseapi.Release{Id: converter.Int(1)}, nil)

	var out releaseInstanceDataModel
	resp := releaseDataSourceTestRead(t, NewReleaseDataSource(), clients, &releaseInstanceDataModel{
		ProjectID: types.StringValue(uuid.NewString()), ReleaseID: types.Int64Value(1),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.False(t, out.Name.IsNull())
	assert.False(t, out.CreatedOn.IsNull())
	assert.False(t, out.KeepForever.IsNull())
	assert.NotNil(t, out.Tags)
	assert.NotNil(t, out.Variables)
	assert.NotNil(t, out.Artifacts)
	assert.NotNil(t, out.Environments)
}

func TestReleaseDataSource_ReadSurfacesServiceErrorAndEmptyBody(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	releaseClient := azdosdkmocks.NewMockReleaseClient(ctrl)
	clients := &client.AggregatedClient{ReleaseClient: releaseClient, Ctx: context.Background()}
	input := &releaseInstanceDataModel{ProjectID: types.StringValue(uuid.NewString()), ReleaseID: types.Int64Value(9)}

	releaseClient.EXPECT().GetRelease(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp := releaseDataSourceTestRead(t, NewReleaseDataSource(), clients, input, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")

	// The service answers an empty body for a release that does not exist in places.
	releaseClient.EXPECT().GetRelease(gomock.Any(), gomock.Any()).Return(&releaseapi.Release{}, nil)
	resp = releaseDataSourceTestRead(t, NewReleaseDataSource(), clients, input, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "not found")
}
