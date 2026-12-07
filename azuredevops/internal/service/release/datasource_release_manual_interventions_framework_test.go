//go:build all || release

package release

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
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
)

// releaseManualInterventionTestAPI is a manual intervention as the service returns it.
func releaseManualInterventionTestAPI(id int, taskInstance uuid.UUID) releaseapi.ManualIntervention {
	pending := releaseapi.ManualInterventionStatusValues.Pending
	created := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	modified := time.Date(2026, 12, 7, 9, 5, 0, 0, time.UTC)
	return releaseapi.ManualIntervention{
		Id:                 &id,
		Name:               converter.String("Manual Intervention"),
		Status:             &pending,
		Instructions:       converter.String("Check the canary"),
		Comments:           converter.String("waiting"),
		Approver:           &webapi.IdentityRef{DisplayName: converter.String("Ada Lovelace")},
		CreatedOn:          &azuredevops.Time{Time: created},
		ModifiedOn:         &azuredevops.Time{Time: modified},
		TaskInstanceId:     &taskInstance,
		ReleaseDefinition:  &releaseapi.ReleaseDefinitionShallowReference{Id: converter.Int(4), Name: converter.String("Contoso Web CD")},
		ReleaseEnvironment: &releaseapi.ReleaseEnvironmentShallowReference{Id: converter.Int(8), Name: converter.String("Stage1")},
	}
}

func TestReleaseManualInterventionsDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewReleaseManualInterventionsDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_release_manual_interventions", resp.TypeName)
}

func TestReleaseManualInterventionsDataSource_Configure(t *testing.T) {
	releaseRuntimeTestConfigure(t, NewReleaseManualInterventionsDataSource().(datasource.DataSourceWithConfigure))
}

func TestReleaseManualInterventionsDataSource_ReadMapsEveryIntervention(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	sdk := azdosdkmocks.NewMockReleaseClient(ctrl)
	clients := &client.AggregatedClient{ReleaseClient: sdk, Ctx: context.Background()}

	project, releaseID := "Contoso Web", 12
	task := uuid.New()
	first := releaseManualInterventionTestAPI(3, task)
	sdk.EXPECT().
		GetManualInterventions(gomock.Any(), releaseapi.GetManualInterventionsArgs{Project: &project, ReleaseId: &releaseID}).
		Return(&[]releaseapi.ManualIntervention{first, {Id: converter.Int(4)}}, nil)

	var out releaseManualInterventionsDataModel
	resp := releaseRuntimeTestRead(t, NewReleaseManualInterventionsDataSource(), clients, &releaseManualInterventionsDataModel{
		ProjectID: types.StringValue(project),
		ReleaseID: types.Int64Value(int64(releaseID)),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)

	assert.Equal(t, "release-manual-interventions-Contoso Web-12", out.ID.ValueString())
	require.Len(t, out.ManualInterventions, 2)
	got := out.ManualInterventions[0]
	assert.EqualValues(t, 3, got.ID.ValueInt64())
	assert.Equal(t, "Manual Intervention", got.Name.ValueString())
	assert.Equal(t, "pending", got.Status.ValueString())
	assert.Equal(t, "Check the canary", got.Instructions.ValueString())
	assert.Equal(t, "waiting", got.Comments.ValueString())
	assert.Equal(t, "Ada Lovelace", got.Approver.ValueString())
	assert.Equal(t, "2026-12-07T09:00:00Z", got.CreatedOn.ValueString())
	assert.Equal(t, "2026-12-07T09:05:00Z", got.ModifiedOn.ValueString())
	assert.Equal(t, task.String(), got.TaskInstanceID.ValueString())
	assert.EqualValues(t, 4, got.ReleaseDefinitionID.ValueInt64())
	assert.Equal(t, "Contoso Web CD", got.ReleaseDefinitionName.ValueString())
	assert.EqualValues(t, 8, got.ReleaseEnvironmentID.ValueInt64())
	assert.Equal(t, "Stage1", got.ReleaseEnvironmentName.ValueString())
	second := out.ManualInterventions[1]
	assert.EqualValues(t, 4, second.ID.ValueInt64())
	assert.False(t, second.Status.IsNull(), "an absent value is empty, not null")
	assert.Empty(t, second.TaskInstanceID.ValueString())
}

func TestReleaseManualInterventionsDataSource_ReadOfAReleaseWithoutInterventionsIsAnEmptyList(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	sdk := azdosdkmocks.NewMockReleaseClient(ctrl)
	clients := &client.AggregatedClient{ReleaseClient: sdk, Ctx: context.Background()}
	sdk.EXPECT().GetManualInterventions(gomock.Any(), gomock.Any()).Return(&[]releaseapi.ManualIntervention{}, nil)

	var out releaseManualInterventionsDataModel
	resp := releaseRuntimeTestRead(t, NewReleaseManualInterventionsDataSource(), clients, &releaseManualInterventionsDataModel{
		ProjectID: types.StringValue("p"), ReleaseID: types.Int64Value(1),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.NotNil(t, out.ManualInterventions)
	assert.Empty(t, out.ManualInterventions)
}

func TestReleaseManualInterventionsDataSource_ReadSurfacesServiceError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	sdk := azdosdkmocks.NewMockReleaseClient(ctrl)
	clients := &client.AggregatedClient{ReleaseClient: sdk, Ctx: context.Background()}
	sdk.EXPECT().GetManualInterventions(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp := releaseRuntimeTestRead(t, NewReleaseManualInterventionsDataSource(), clients, &releaseManualInterventionsDataModel{
		ProjectID: types.StringValue("p"), ReleaseID: types.Int64Value(1),
	}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestReleaseManualInterventionDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewReleaseManualInterventionDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_release_manual_intervention", resp.TypeName)
}

func TestReleaseManualInterventionDataSource_Configure(t *testing.T) {
	releaseRuntimeTestConfigure(t, NewReleaseManualInterventionDataSource().(datasource.DataSourceWithConfigure))
}

func TestReleaseManualInterventionDataSource_ReadMapsTheIntervention(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	sdk := azdosdkmocks.NewMockReleaseClient(ctrl)
	clients := &client.AggregatedClient{ReleaseClient: sdk, Ctx: context.Background()}

	project, releaseID, interventionID := "Contoso Web", 12, 3
	task := uuid.New()
	api := releaseManualInterventionTestAPI(interventionID, task)
	sdk.EXPECT().
		GetManualIntervention(gomock.Any(), releaseapi.GetManualInterventionArgs{Project: &project, ReleaseId: &releaseID, ManualInterventionId: &interventionID}).
		Return(&api, nil)

	var out releaseManualInterventionDataModel
	resp := releaseRuntimeTestRead(t, NewReleaseManualInterventionDataSource(), clients, &releaseManualInterventionDataModel{
		ProjectID:            types.StringValue(project),
		ReleaseID:            types.Int64Value(int64(releaseID)),
		ManualInterventionID: types.Int64Value(int64(interventionID)),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)

	assert.Equal(t, "release-manual-intervention-Contoso Web-12-3", out.ID.ValueString())
	assert.Equal(t, "Manual Intervention", out.Name.ValueString())
	assert.Equal(t, "pending", out.Status.ValueString())
	assert.Equal(t, "Check the canary", out.Instructions.ValueString())
	assert.Equal(t, "Ada Lovelace", out.Approver.ValueString())
	assert.Equal(t, task.String(), out.TaskInstanceID.ValueString())
	assert.EqualValues(t, 4, out.ReleaseDefinitionID.ValueInt64())
	assert.Equal(t, "Stage1", out.ReleaseEnvironmentName.ValueString())
}

func TestReleaseManualInterventionDataSource_ReadSurfacesServiceError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	sdk := azdosdkmocks.NewMockReleaseClient(ctrl)
	clients := &client.AggregatedClient{ReleaseClient: sdk, Ctx: context.Background()}
	sdk.EXPECT().GetManualIntervention(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp := releaseRuntimeTestRead(t, NewReleaseManualInterventionDataSource(), clients, &releaseManualInterventionDataModel{
		ProjectID: types.StringValue("p"), ReleaseID: types.Int64Value(1), ManualInterventionID: types.Int64Value(2),
	}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}
