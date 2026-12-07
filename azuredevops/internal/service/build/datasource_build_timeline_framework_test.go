//go:build all || build

package build

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	build04TimelineID = uuid.MustParse("81613a78-e815-4add-b83d-f972ad2de6d3")
	build04StageID    = uuid.MustParse("96ac2280-8cb4-5df5-99de-dd2da759617d")
	build04JobID      = uuid.MustParse("12f1170f-54f2-53f3-20dd-22fc7dff55f9")
	build04TaskID     = uuid.MustParse("5b1e7f9b-2f6f-4d3a-9c5b-5a2c3a6f8d11")
)

// build04Timeline is a timeline of one stage with a job that ran one task and issued a warning.
func build04Timeline() *build.Timeline {
	at := func(h int) *azuredevops.Time {
		return &azuredevops.Time{Time: time.Date(2026, 7, 3, h, 0, 0, 0, time.UTC)}
	}
	order, attempt, change, errs, warns, logID, queue := 1, 1, 11, 0, 1, 9, 1917
	stage, job, task := "Stage", "Job", "Task"
	state, result := build.TimelineRecordStateValues.Completed, build.TaskResultValues.Succeeded
	issueType := build.IssueTypeValues.Warning
	return &build.Timeline{
		Id: &build04TimelineID, ChangeId: &change, Url: new(string),
		LastChangedBy: &build04TimelineID, LastChangedOn: at(7),
		Records: &[]build.TimelineRecord{
			{Id: &build04StageID, Type: &stage, Name: build04StringPtr("Build"), RefName: build04StringPtr("build"), State: &state, Result: &result, Order: &order},
			{
				Id: &build04JobID, ParentId: &build04StageID, Type: &job, Name: build04StringPtr("Job"), RefName: build04StringPtr("__default"),
				State: &state, Result: &result, Order: &order, Attempt: &attempt, ChangeId: &change, ErrorCount: &errs, WarningCount: &warns,
				StartTime: at(6), FinishTime: at(7), LastModified: &azuredevops.Time{}, WorkerName: build04StringPtr("Azure Pipelines 1"), QueueId: &queue,
				Log:    &build.BuildLogReference{Id: &logID, Url: build04StringPtr("https://example.invalid/logs/9")},
				Issues: &[]build.Issue{{Type: &issueType, Category: build04StringPtr("General"), Message: build04StringPtr("careful")}},
				PreviousAttempts: &[]build.TimelineAttempt{
					{Attempt: build04Int(0), RecordId: &build04JobID, TimelineId: &build04TimelineID},
				},
			},
			{
				Id: &build04TaskID, ParentId: &build04JobID, Type: &task, Name: build04StringPtr("Hello"),
				Task: &build.TaskReference{Id: &build04TaskID, Name: build04StringPtr("CmdLine"), Version: build04StringPtr("2.250.1")},
			},
		},
	}
}

func build04StringPtr(s string) *string { return &s }

func build04TimelineConfig() buildTimelineDataSourceModel {
	return buildTimelineDataSourceModel{
		ID: types.StringNull(), ProjectID: types.StringValue("proj"), BuildID: types.Int64Value(129),
		TimelineID: types.StringNull(), StageName: types.StringNull(), ChangeID: types.Int64Null(), PlanID: types.StringNull(),
		ResolvedTimelineID: types.StringNull(), URL: types.StringNull(), LastChangedBy: types.StringNull(),
		LastChangedOn: types.StringNull(), LatestChangeID: types.Int64Null(),
	}
}

func build04TimelineRead(t *testing.T, c *client.AggregatedClient, cfg buildTimelineDataSourceModel) (buildTimelineDataSourceModel, bool) {
	t.Helper()
	resp := build04DataSourceRead(t, &BuildTimelineDataSource{client: c}, &cfg)
	if resp.Diagnostics.HasError() {
		return buildTimelineDataSourceModel{}, false
	}
	var out buildTimelineDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &out).HasError())
	return out, true
}

func TestBuildTimelineDataSource_ReadsTheRecordsOfARun(t *testing.T) {
	env := build04NewEnv(t)
	env.mock.EXPECT().GetBuildTimeline(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.GetBuildTimelineArgs) (*build.Timeline, error) {
			assert.Equal(t, "proj", *args.Project)
			assert.Equal(t, 129, *args.BuildId)
			assert.Nil(t, args.TimelineId)
			assert.Nil(t, args.ChangeId)
			return build04Timeline(), nil
		},
	)

	got, ok := build04TimelineRead(t, env.client, build04TimelineConfig())
	require.True(t, ok)
	assert.Equal(t, "proj/129", got.ID.ValueString())
	assert.Equal(t, build04TimelineID.String(), got.ResolvedTimelineID.ValueString())
	assert.Equal(t, int64(11), got.LatestChangeID.ValueInt64())
	assert.Equal(t, "2026-07-03T07:00:00Z", got.LastChangedOn.ValueString())
	require.Len(t, got.Records, 3)

	stage, job, task := got.Records[0], got.Records[1], got.Records[2]
	assert.Equal(t, "Stage", stage.Type.ValueString())
	assert.Equal(t, "build", stage.RefName.ValueString())
	assert.True(t, stage.ParentID.IsNull())
	assert.Equal(t, "completed", stage.State.ValueString())
	assert.Equal(t, "succeeded", stage.Result.ValueString())

	assert.Equal(t, build04StageID.String(), job.ParentID.ValueString())
	assert.Equal(t, "2026-07-03T06:00:00Z", job.StartTime.ValueString())
	assert.True(t, job.LastModified.IsNull(), "the service's zero time is no time")
	assert.Equal(t, int64(9), job.LogID.ValueInt64())
	assert.Equal(t, "Azure Pipelines 1", job.WorkerName.ValueString())
	assert.Equal(t, int64(1), job.WarningCount.ValueInt64())
	require.Len(t, job.Issues, 1)
	assert.Equal(t, "warning", job.Issues[0].Type.ValueString())
	assert.Equal(t, "careful", job.Issues[0].Message.ValueString())
	require.Len(t, job.PreviousAttempts, 1)
	assert.Equal(t, build04JobID.String(), job.PreviousAttempts[0].RecordID.ValueString())

	assert.Equal(t, "CmdLine", task.TaskName.ValueString())
	assert.Equal(t, "2.250.1", task.TaskVersion.ValueString())
	assert.True(t, task.LogID.IsNull())
	assert.NotNil(t, task.Issues, "no issues read as an empty list")
	assert.Empty(t, task.Issues)
}

func TestBuildTimelineDataSource_PassesTheFilters(t *testing.T) {
	env := build04NewEnv(t)
	env.mock.EXPECT().GetBuildTimeline(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.GetBuildTimelineArgs) (*build.Timeline, error) {
			assert.Equal(t, build04TimelineID, *args.TimelineId)
			assert.Equal(t, build04StageID, *args.PlanId)
			assert.Equal(t, 7, *args.ChangeId)
			return &build.Timeline{}, nil
		},
	)
	cfg := build04TimelineConfig()
	cfg.TimelineID = types.StringValue(build04TimelineID.String())
	cfg.PlanID = types.StringValue(build04StageID.String())
	cfg.ChangeID = types.Int64Value(7)

	got, ok := build04TimelineRead(t, env.client, cfg)
	require.True(t, ok)
	assert.NotNil(t, got.Records)
	assert.Empty(t, got.Records, "a timeline with no records reads as an empty list")
}

func TestBuildTimelineDataSource_ReadsOneStage(t *testing.T) {
	env := build04NewEnv(t) // the run's own timeline route must not be called
	fake := &build04StageTimelineFake{timeline: build04Timeline()}
	env.client.BuildStageTimelineClient = fake
	cfg := build04TimelineConfig()
	cfg.StageName = types.StringValue("build")
	cfg.TimelineID = types.StringValue(build04TimelineID.String())

	got, ok := build04TimelineRead(t, env.client, cfg)
	require.True(t, ok)
	assert.Equal(t, "proj/129/build", got.ID.ValueString())
	assert.Equal(t, 1, fake.calls)
	assert.Equal(t, "build", *fake.got.StageName)
	assert.Equal(t, "proj", *fake.got.Project)
	assert.Equal(t, 129, *fake.got.BuildID)
	assert.Equal(t, build04TimelineID, *fake.got.TimelineID)
	assert.Len(t, got.Records, 3)
}

func TestBuildTimelineDataSource_ReturnsErrors(t *testing.T) {
	env := build04NewEnv(t)
	env.mock.EXPECT().GetBuildTimeline(gomock.Any(), gomock.Any()).Return(nil, build04NotFound())
	_, ok := build04TimelineRead(t, env.client, build04TimelineConfig())
	assert.False(t, ok, "a build that is not there is an error, not an empty timeline")

	env.mock.EXPECT().GetBuildTimeline(gomock.Any(), gomock.Any()).Return(nil, nil)
	_, ok = build04TimelineRead(t, env.client, build04TimelineConfig())
	assert.False(t, ok, "no timeline in the response is an error")

	env.client.BuildStageTimelineClient = &build04StageTimelineFake{err: errors.New("boom")}
	cfg := build04TimelineConfig()
	cfg.StageName = types.StringValue("build")
	_, ok = build04TimelineRead(t, env.client, cfg)
	assert.False(t, ok)

	cfg = build04TimelineConfig()
	cfg.TimelineID = types.StringValue("not-a-uuid")
	_, ok = build04TimelineRead(t, env.client, cfg)
	assert.False(t, ok, "a timeline_id that is not a UUID is rejected before any call")
}

func TestBuildTimelineDataSource_Schema(t *testing.T) {
	s := build04DataSourceSchema(t, NewBuildTimelineDataSource())
	assert.True(t, s.Attributes["project_id"].IsRequired())
	assert.True(t, s.Attributes["build_id"].IsRequired())
	for _, name := range []string{"timeline_id", "stage_name", "change_id", "plan_id"} {
		assert.True(t, s.Attributes[name].IsOptional(), name)
		assert.False(t, s.Attributes[name].IsComputed(), name)
	}
	assert.True(t, s.Attributes["records"].IsComputed())
}
