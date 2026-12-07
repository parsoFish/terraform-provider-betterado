//go:build all || data_release_deployments || data_release_environment || data_release_environment_tasks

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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func releaseTrackingDeploymentsConfig() *releaseDeploymentsDataModel {
	return &releaseDeploymentsDataModel{
		ID: types.StringNull(), ProjectID: types.StringValue("proj-1"),
		ReleaseDefinitionID: types.Int64Null(), DefinitionEnvironmentID: types.Int64Null(),
		CreatedBy: types.StringNull(), CreatedFor: types.StringNull(),
		DeploymentStatus: types.StringNull(), OperationStatus: types.StringNull(),
		LatestAttemptsOnly: types.BoolNull(), QueryOrder: types.StringNull(),
		SourceBranch: types.StringNull(), Top: types.Int64Null(),
	}
}

func releaseTrackingTime0(t *testing.T, s string) *azuredevops.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, s)
	require.NoError(t, err)
	return &azuredevops.Time{Time: parsed}
}

func releaseTrackingDeployment(t *testing.T, id int) releaseapi.Deployment {
	status := releaseapi.DeploymentStatusValues.Succeeded
	operation := releaseapi.DeploymentOperationStatusValues.PhaseSucceeded
	reason := releaseapi.DeploymentReasonValues.Manual
	return releaseapi.Deployment{
		Id: &id, Attempt: converter.Int(2), DefinitionEnvironmentId: converter.Int(11),
		DeploymentStatus: &status, OperationStatus: &operation, Reason: &reason,
		Release:            &releaseapi.ReleaseReference{Id: converter.Int(4), Name: converter.String("Release-4")},
		ReleaseDefinition:  &releaseapi.ReleaseDefinitionShallowReference{Id: converter.Int(7), Name: converter.String("def")},
		ReleaseEnvironment: &releaseapi.ReleaseEnvironmentShallowReference{Id: converter.Int(30), Name: converter.String("Stage1")},
		RequestedBy:        &webapi.IdentityRef{DisplayName: converter.String("Ada")},
		RequestedFor:       &webapi.IdentityRef{DisplayName: converter.String("Grace")},
		QueuedOn:           releaseTrackingTime0(t, "2026-12-01T10:00:00Z"),
		CompletedOn:        releaseTrackingTime0(t, "2026-12-01T10:05:00Z"),
	}
}

func TestReleaseDeploymentsDataSource_MapsFiltersAndFlattens(t *testing.T) {
	ctrl := gomock.NewController(t)
	rc := azdosdkmocks.NewMockReleaseClient(ctrl)
	var got releaseapi.GetDeploymentsArgs
	rc.EXPECT().GetDeployments(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args releaseapi.GetDeploymentsArgs) (*releaseapi.GetDeploymentsResponseValue, error) {
			got = args
			return &releaseapi.GetDeploymentsResponseValue{Value: []releaseapi.Deployment{releaseTrackingDeployment(t, 100)}}, nil
		},
	)
	ds := &releaseDeploymentsDataSource{client: releaseTrackingTestClient(nil, rc)}

	cfg := releaseTrackingDeploymentsConfig()
	cfg.ReleaseDefinitionID = types.Int64Value(7)
	cfg.DefinitionEnvironmentID = types.Int64Value(11)
	cfg.CreatedBy = types.StringValue("ada")
	cfg.CreatedFor = types.StringValue("grace")
	cfg.DeploymentStatus = types.StringValue("succeeded")
	cfg.OperationStatus = types.StringValue("phaseSucceeded")
	cfg.LatestAttemptsOnly = types.BoolValue(true)
	cfg.QueryOrder = types.StringValue("ascending")
	cfg.SourceBranch = types.StringValue("refs/heads/main")
	cfg.Top = types.Int64Value(5)
	resp := releaseTrackingRead(t, ds, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	assert.Equal(t, "proj-1", *got.Project)
	assert.Equal(t, 7, *got.DefinitionId)
	assert.Equal(t, 11, *got.DefinitionEnvironmentId)
	assert.Equal(t, "ada", *got.CreatedBy)
	assert.Equal(t, "grace", *got.CreatedFor)
	assert.Equal(t, releaseapi.DeploymentStatusValues.Succeeded, *got.DeploymentStatus)
	assert.Equal(t, releaseapi.DeploymentOperationStatusValues.PhaseSucceeded, *got.OperationStatus)
	assert.True(t, *got.LatestAttemptsOnly)
	assert.Equal(t, releaseapi.ReleaseQueryOrderValues.Ascending, *got.QueryOrder)
	assert.Equal(t, "refs/heads/main", *got.SourceBranch)
	assert.Equal(t, 5, *got.Top)

	var state releaseDeploymentsDataModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "release-deployments-proj-1", state.ID.ValueString())
	require.Len(t, state.Deployments, 1)
	d := state.Deployments[0]
	assert.EqualValues(t, 100, d.ID.ValueInt64())
	assert.EqualValues(t, 2, d.Attempt.ValueInt64())
	assert.EqualValues(t, 4, d.ReleaseID.ValueInt64())
	assert.Equal(t, "Release-4", d.ReleaseName.ValueString())
	assert.EqualValues(t, 7, d.ReleaseDefinitionID.ValueInt64())
	assert.Equal(t, "def", d.ReleaseDefinitionName.ValueString())
	assert.EqualValues(t, 11, d.DefinitionEnvironmentID.ValueInt64())
	assert.EqualValues(t, 30, d.ReleaseEnvironmentID.ValueInt64())
	assert.Equal(t, "Stage1", d.ReleaseEnvironmentName.ValueString())
	assert.Equal(t, "succeeded", d.DeploymentStatus.ValueString())
	assert.Equal(t, "phaseSucceeded", d.OperationStatus.ValueString())
	assert.Equal(t, "manual", d.Reason.ValueString())
	assert.Equal(t, "Ada", d.RequestedBy.ValueString())
	assert.Equal(t, "Grace", d.RequestedFor.ValueString())
	assert.Equal(t, "2026-12-01T10:00:00Z", d.QueuedOn.ValueString())
	assert.Equal(t, "2026-12-01T10:05:00Z", d.CompletedOn.ValueString())
	assert.True(t, d.StartedOn.IsNull(), "a timestamp the service did not send is null")
}

func TestReleaseDeploymentsDataSource_UnsetFiltersAreNotSent(t *testing.T) {
	ctrl := gomock.NewController(t)
	rc := azdosdkmocks.NewMockReleaseClient(ctrl)
	rc.EXPECT().GetDeployments(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args releaseapi.GetDeploymentsArgs) (*releaseapi.GetDeploymentsResponseValue, error) {
			assert.Equal(t, releaseapi.GetDeploymentsArgs{Project: args.Project}, args)
			return &releaseapi.GetDeploymentsResponseValue{}, nil
		},
	)
	ds := &releaseDeploymentsDataSource{client: releaseTrackingTestClient(nil, rc)}
	resp := releaseTrackingRead(t, ds, releaseTrackingDeploymentsConfig())
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	var state releaseDeploymentsDataModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.NotNil(t, state.Deployments)
	assert.Empty(t, state.Deployments)
}

func TestReleaseDeploymentsDataSource_FollowsContinuationTokens(t *testing.T) {
	ctrl := gomock.NewController(t)
	rc := azdosdkmocks.NewMockReleaseClient(ctrl)
	var tokens []*int
	rc.EXPECT().GetDeployments(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args releaseapi.GetDeploymentsArgs) (*releaseapi.GetDeploymentsResponseValue, error) {
			tokens = append(tokens, args.ContinuationToken)
			if args.ContinuationToken == nil {
				return &releaseapi.GetDeploymentsResponseValue{
					Value: []releaseapi.Deployment{releaseTrackingDeployment(t, 3)}, ContinuationToken: "2",
				}, nil
			}
			return &releaseapi.GetDeploymentsResponseValue{Value: []releaseapi.Deployment{releaseTrackingDeployment(t, 1)}}, nil
		},
	).Times(2)
	ds := &releaseDeploymentsDataSource{client: releaseTrackingTestClient(nil, rc)}
	resp := releaseTrackingRead(t, ds, releaseTrackingDeploymentsConfig())
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	require.Len(t, tokens, 2)
	assert.Nil(t, tokens[0])
	assert.Equal(t, 2, *tokens[1])
	var state releaseDeploymentsDataModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	require.Len(t, state.Deployments, 2)
	assert.EqualValues(t, 3, state.Deployments[0].ID.ValueInt64())
	assert.EqualValues(t, 1, state.Deployments[1].ID.ValueInt64())
}

func TestReleaseDeploymentsDataSource_TopReadsOnePage(t *testing.T) {
	ctrl := gomock.NewController(t)
	rc := azdosdkmocks.NewMockReleaseClient(ctrl)
	rc.EXPECT().GetDeployments(gomock.Any(), gomock.Any()).Return(&releaseapi.GetDeploymentsResponseValue{
		Value: []releaseapi.Deployment{releaseTrackingDeployment(t, 3)}, ContinuationToken: "2",
	}, nil).Times(1)
	ds := &releaseDeploymentsDataSource{client: releaseTrackingTestClient(nil, rc)}
	cfg := releaseTrackingDeploymentsConfig()
	cfg.Top = types.Int64Value(1)
	resp := releaseTrackingRead(t, ds, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
}

func TestReleaseDeploymentsDataSource_BadTokenAndRunawayPaging(t *testing.T) {
	ctrl := gomock.NewController(t)
	rc := azdosdkmocks.NewMockReleaseClient(ctrl)
	rc.EXPECT().GetDeployments(gomock.Any(), gomock.Any()).Return(&releaseapi.GetDeploymentsResponseValue{ContinuationToken: "abc"}, nil)
	ds := &releaseDeploymentsDataSource{client: releaseTrackingTestClient(nil, rc)}
	resp := releaseTrackingRead(t, ds, releaseTrackingDeploymentsConfig())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "not a number")

	rc = azdosdkmocks.NewMockReleaseClient(ctrl)
	rc.EXPECT().GetDeployments(gomock.Any(), gomock.Any()).Return(&releaseapi.GetDeploymentsResponseValue{ContinuationToken: "5"}, nil).Times(releaseDeploymentsMaxPages)
	ds = &releaseDeploymentsDataSource{client: releaseTrackingTestClient(nil, rc)}
	resp = releaseTrackingRead(t, ds, releaseTrackingDeploymentsConfig())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "more after")
}

func TestReleaseDeploymentsDataSource_ErrorIsReturned(t *testing.T) {
	ctrl := gomock.NewController(t)
	rc := azdosdkmocks.NewMockReleaseClient(ctrl)
	rc.EXPECT().GetDeployments(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	ds := &releaseDeploymentsDataSource{client: releaseTrackingTestClient(nil, rc)}
	resp := releaseTrackingRead(t, ds, releaseTrackingDeploymentsConfig())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

// TestReleaseDeploymentsDataSource_FilterValidators checks the enumerated filters accept what the service
// accepts and reject anything else.
func TestReleaseDeploymentsDataSource_FilterValidators(t *testing.T) {
	var schemaResp datasource.SchemaResponse
	(&releaseDeploymentsDataSource{}).Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	for name, accepted := range map[string][]string{
		"deployment_status": {"failed", "all", "notDeployed"},
		"operation_status":  {"queuedForAgent", "gateFailed"},
		"query_order":       {"ascending", "descending"},
	} {
		attr := schemaResp.Schema.Attributes[name]
		validators, ok := attr.(interface{ StringValidators() []validator.String })
		require.True(t, ok, name)
		for _, value := range append(accepted, "bogus") {
			rejected := validateReleaseTrackingString(t, validators.StringValidators(), value)
			if value == "bogus" {
				assert.True(t, rejected, "%s must reject %q", name, value)
			} else {
				assert.False(t, rejected, "%s must accept %q", name, value)
			}
		}
	}
}

func validateReleaseTrackingString(t *testing.T, validators []validator.String, value string) (rejected bool) {
	t.Helper()
	for _, v := range validators {
		var resp validator.StringResponse
		v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, &resp)
		if resp.Diagnostics.HasError() {
			return true
		}
	}
	return false
}

func releaseTrackingEnvironmentConfig() *releaseEnvironmentDataModel {
	return &releaseEnvironmentDataModel{
		ID: types.StringNull(), ProjectID: types.StringValue("proj-1"),
		ReleaseID: types.Int64Value(4), EnvironmentID: types.Int64Value(30),
		Name: types.StringNull(), Status: types.StringNull(), Rank: types.Int64Null(),
		DefinitionEnvironmentID: types.Int64Null(), ReleaseName: types.StringNull(),
		ReleaseDefinitionID: types.Int64Null(), ReleaseDefinitionName: types.StringNull(),
		TriggerReason: types.StringNull(), Owner: types.StringNull(), CreatedOn: types.StringNull(),
		ModifiedOn: types.StringNull(), ScheduledDeploymentTime: types.StringNull(),
		NextScheduledUTCTime: types.StringNull(), TimeToDeploy: types.Float64Null(),
	}
}

func TestReleaseEnvironmentDataSource_Flattens(t *testing.T) {
	ctrl := gomock.NewController(t)
	rc := azdosdkmocks.NewMockReleaseClient(ctrl)
	status := releaseapi.EnvironmentStatusValues.Succeeded
	stepStatus := releaseapi.DeploymentStatusValues.Succeeded
	operation := releaseapi.DeploymentOperationStatusValues.PhaseSucceeded
	reason := releaseapi.DeploymentReasonValues.Manual
	rc.EXPECT().GetReleaseEnvironment(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args releaseapi.GetReleaseEnvironmentArgs) (*releaseapi.ReleaseEnvironment, error) {
			assert.Equal(t, "proj-1", *args.Project)
			assert.Equal(t, 4, *args.ReleaseId)
			assert.Equal(t, 30, *args.EnvironmentId)
			timeToDeploy := 1.5
			return &releaseapi.ReleaseEnvironment{
				Id: converter.Int(30), Name: converter.String("Stage1"), Status: &status, Rank: converter.Int(1),
				DefinitionEnvironmentId: converter.Int(11),
				Release:                 &releaseapi.ReleaseShallowReference{Id: converter.Int(4), Name: converter.String("Release-4")},
				ReleaseDefinition:       &releaseapi.ReleaseDefinitionShallowReference{Id: converter.Int(7), Name: converter.String("def")},
				TriggerReason:           converter.String("Manual"),
				Owner:                   &webapi.IdentityRef{DisplayName: converter.String("Ada")},
				CreatedOn:               releaseTrackingTime0(t, "2026-12-01T09:00:00Z"),
				TimeToDeploy:            &timeToDeploy,
				DeploySteps: &[]releaseapi.DeploymentAttempt{{
					Id: converter.Int(50), DeploymentId: converter.Int(100), Attempt: converter.Int(1),
					Status: &stepStatus, OperationStatus: &operation, Reason: &reason, HasStarted: converter.Bool(true),
					RequestedBy: &webapi.IdentityRef{DisplayName: converter.String("Ada")},
					QueuedOn:    releaseTrackingTime0(t, "2026-12-01T10:00:00Z"),
				}},
			}, nil
		},
	)
	ds := &releaseEnvironmentDataSource{client: releaseTrackingTestClient(nil, rc)}
	resp := releaseTrackingRead(t, ds, releaseTrackingEnvironmentConfig())
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	var state releaseEnvironmentDataModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "release-environment-proj-1-4-30", state.ID.ValueString())
	assert.Equal(t, "Stage1", state.Name.ValueString())
	assert.Equal(t, "succeeded", state.Status.ValueString())
	assert.EqualValues(t, 1, state.Rank.ValueInt64())
	assert.EqualValues(t, 11, state.DefinitionEnvironmentID.ValueInt64())
	assert.Equal(t, "Release-4", state.ReleaseName.ValueString())
	assert.EqualValues(t, 7, state.ReleaseDefinitionID.ValueInt64())
	assert.Equal(t, "def", state.ReleaseDefinitionName.ValueString())
	assert.Equal(t, "Manual", state.TriggerReason.ValueString())
	assert.Equal(t, "Ada", state.Owner.ValueString())
	assert.Equal(t, "2026-12-01T09:00:00Z", state.CreatedOn.ValueString())
	assert.True(t, state.ModifiedOn.IsNull())
	assert.InDelta(t, 1.5, state.TimeToDeploy.ValueFloat64(), 0.0001)
	require.Len(t, state.DeploySteps, 1)
	step := state.DeploySteps[0]
	assert.EqualValues(t, 50, step.ID.ValueInt64())
	assert.EqualValues(t, 100, step.DeploymentID.ValueInt64())
	assert.EqualValues(t, 1, step.Attempt.ValueInt64())
	assert.Equal(t, "succeeded", step.Status.ValueString())
	assert.Equal(t, "phaseSucceeded", step.OperationStatus.ValueString())
	assert.Equal(t, "manual", step.Reason.ValueString())
	assert.True(t, step.HasStarted.ValueBool())
	assert.Equal(t, "Ada", step.RequestedBy.ValueString())
	assert.True(t, step.RequestedFor.IsNull())
}

func TestReleaseEnvironmentDataSource_ErrorsAndEmptyAnswer(t *testing.T) {
	ctrl := gomock.NewController(t)
	rc := azdosdkmocks.NewMockReleaseClient(ctrl)
	rc.EXPECT().GetReleaseEnvironment(gomock.Any(), gomock.Any()).Return(nil, releaseTrackingNotFound())
	ds := &releaseEnvironmentDataSource{client: releaseTrackingTestClient(nil, rc)}
	resp := releaseTrackingRead(t, ds, releaseTrackingEnvironmentConfig())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "does not exist")

	rc = azdosdkmocks.NewMockReleaseClient(ctrl)
	rc.EXPECT().GetReleaseEnvironment(gomock.Any(), gomock.Any()).Return(nil, nil)
	ds = &releaseEnvironmentDataSource{client: releaseTrackingTestClient(nil, rc)}
	resp = releaseTrackingRead(t, ds, releaseTrackingEnvironmentConfig())
	require.True(t, resp.Diagnostics.HasError())

	// An environment with no deploy steps reads as an empty list.
	rc = azdosdkmocks.NewMockReleaseClient(ctrl)
	rc.EXPECT().GetReleaseEnvironment(gomock.Any(), gomock.Any()).Return(&releaseapi.ReleaseEnvironment{Id: converter.Int(30)}, nil)
	ds = &releaseEnvironmentDataSource{client: releaseTrackingTestClient(nil, rc)}
	resp = releaseTrackingRead(t, ds, releaseTrackingEnvironmentConfig())
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	var state releaseEnvironmentDataModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.NotNil(t, state.DeploySteps)
	assert.Empty(t, state.DeploySteps)
	assert.True(t, state.Name.IsNull())
}

func releaseTrackingTasksConfig() *releaseEnvironmentTasksDataModel {
	return &releaseEnvironmentTasksDataModel{
		ID: types.StringNull(), ProjectID: types.StringValue("proj-1"),
		ReleaseID: types.Int64Value(4), EnvironmentID: types.Int64Value(30),
		DeployPhaseID: types.Int64Null(), AttemptID: types.Int64Null(),
	}
}

func TestReleaseEnvironmentTasksDataSource_FlattensAndPassesSelectors(t *testing.T) {
	taskDefinition := uuid.MustParse("28782b92-5e8e-4458-9751-a71cd1492bae")
	record := uuid.MustParse("11111111-2222-3333-4444-555555555555")
	status := releaseapi.TaskStatusValues.Succeeded
	lines := uint64(12)
	fake := &releaseTrackingFake{environmentTasks: func() ([]releaseapi.ReleaseTask, error) {
		return []releaseapi.ReleaseTask{
			{
				Id: converter.Int(8), Name: converter.String("Delay"), Rank: converter.Int(1), Status: &status,
				ResultCode: converter.String("Succeeded"), AgentName: converter.String("Hosted Agent"),
				StartTime: releaseTrackingTime0(t, "2026-12-01T10:00:00Z"), FinishTime: releaseTrackingTime0(t, "2026-12-01T10:01:00Z"),
				PercentComplete: converter.Int(100), LineCount: &lines, TimelineRecordId: &record,
				Task: &releaseapi.WorkflowTaskReference{Id: &taskDefinition, Name: converter.String("Delay"), Version: converter.String("1.0.1")},
			},
			{Id: converter.Int(9)},
		}, nil
	}}
	ds := &releaseEnvironmentTasksDataSource{client: releaseTrackingTestClient(fake, nil)}

	cfg := releaseTrackingTasksConfig()
	cfg.DeployPhaseID = types.Int64Value(6)
	cfg.AttemptID = types.Int64Value(2)
	resp := releaseTrackingRead(t, ds, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	require.Len(t, fake.tasksArgs, 1)
	assert.Equal(t, "proj-1", *fake.tasksArgs[0].Project)
	assert.Equal(t, 4, *fake.tasksArgs[0].ReleaseID)
	assert.Equal(t, 30, *fake.tasksArgs[0].EnvironmentID)
	assert.Equal(t, 6, *fake.tasksArgs[0].DeployPhaseID)
	assert.Equal(t, 2, *fake.tasksArgs[0].AttemptID)

	var state releaseEnvironmentTasksDataModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "release-environment-tasks-proj-1-4-30-phase-6-attempt-2", state.ID.ValueString())
	require.Len(t, state.Tasks, 2)
	task := state.Tasks[0]
	assert.EqualValues(t, 8, task.ID.ValueInt64())
	assert.Equal(t, "Delay", task.Name.ValueString())
	assert.Equal(t, "succeeded", task.Status.ValueString())
	assert.Equal(t, "Succeeded", task.ResultCode.ValueString())
	assert.Equal(t, "Hosted Agent", task.AgentName.ValueString())
	assert.Equal(t, "2026-12-01T10:00:00Z", task.StartTime.ValueString())
	assert.Equal(t, "2026-12-01T10:01:00Z", task.FinishTime.ValueString())
	assert.EqualValues(t, 100, task.PercentComplete.ValueInt64())
	assert.EqualValues(t, 12, task.LineCount.ValueInt64())
	assert.Equal(t, taskDefinition.String(), task.TaskID.ValueString())
	assert.Equal(t, "Delay", task.TaskName.ValueString())
	assert.Equal(t, "1.0.1", task.TaskVersion.ValueString())
	assert.Equal(t, record.String(), task.TimelineRecord.ValueString())
	assert.True(t, state.Tasks[1].Name.IsNull())
	assert.True(t, state.Tasks[1].TaskID.IsNull())
}

func TestReleaseEnvironmentTasksDataSource_DefaultsAndErrors(t *testing.T) {
	fake := &releaseTrackingFake{environmentTasks: func() ([]releaseapi.ReleaseTask, error) { return nil, nil }}
	ds := &releaseEnvironmentTasksDataSource{client: releaseTrackingTestClient(fake, nil)}
	resp := releaseTrackingRead(t, ds, releaseTrackingTasksConfig())
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	require.Len(t, fake.tasksArgs, 1)
	assert.Nil(t, fake.tasksArgs[0].DeployPhaseID)
	assert.Nil(t, fake.tasksArgs[0].AttemptID)
	var state releaseEnvironmentTasksDataModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "release-environment-tasks-proj-1-4-30", state.ID.ValueString())
	assert.NotNil(t, state.Tasks)
	assert.Empty(t, state.Tasks)

	fake.environmentTasks = func() ([]releaseapi.ReleaseTask, error) { return nil, releaseTrackingNotFound() }
	resp = releaseTrackingRead(t, ds, releaseTrackingTasksConfig())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "does not exist")
}
