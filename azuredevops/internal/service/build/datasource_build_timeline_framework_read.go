package build

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/buildstagetimeline"
)

func (d *BuildTimelineDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_timeline Read: provider client not configured")
		return
	}
	var model buildTimelineDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	timelineID, err := buildTimelineParseUUID("timeline_id", model.TimelineID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid timeline_id", err.Error())
		return
	}
	planID, err := buildTimelineParseUUID("plan_id", model.PlanID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid plan_id", err.Error())
		return
	}
	var changeID *int
	if !model.ChangeID.IsNull() {
		changeID = converter.Int(int(model.ChangeID.ValueInt64()))
	}
	project := model.ProjectID.ValueString()
	buildID := int(model.BuildID.ValueInt64())

	model.ID = types.StringValue(fmt.Sprintf("%s/%d", project, buildID))
	var timeline *build.Timeline
	if model.StageName.IsNull() {
		timeline, err = d.client.BuildClient.GetBuildTimeline(ctx, build.GetBuildTimelineArgs{
			Project: converter.String(project), BuildId: converter.Int(buildID),
			TimelineId: timelineID, ChangeId: changeID, PlanId: planID,
		})
	} else {
		model.ID = types.StringValue(fmt.Sprintf("%s/%d/%s", project, buildID, model.StageName.ValueString()))
		if d.client.BuildStageTimelineClient == nil {
			resp.Diagnostics.AddError("Client not configured", "betterado_build_timeline Read: the stage timeline client is not configured")
			return
		}
		timeline, err = d.client.BuildStageTimelineClient.GetStageTimeline(ctx, buildstagetimeline.GetStageTimelineArgs{
			Project: converter.String(project), BuildID: converter.Int(buildID), StageName: converter.String(model.StageName.ValueString()),
			TimelineID: timelineID, ChangeID: changeID, PlanID: planID,
		})
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading the build timeline", err.Error())
		return
	}
	if timeline == nil {
		resp.Diagnostics.AddError("Error reading the build timeline", fmt.Sprintf("the API returned no timeline for build %d", buildID))
		return
	}

	buildTimelineFlatten(timeline, &model)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func buildTimelineParseUUID(name string, value types.String) (*uuid.UUID, error) {
	if value.IsNull() || value.IsUnknown() {
		return nil, nil
	}
	id, err := uuid.Parse(value.ValueString())
	if err != nil {
		return nil, fmt.Errorf("%s %q is not a UUID: %w", name, value.ValueString(), err)
	}
	return &id, nil
}

// buildTimelineFlatten maps the API timeline onto the model. Records are never nil, so a timeline
// with no records reads as an empty list.
func buildTimelineFlatten(timeline *build.Timeline, model *buildTimelineDataSourceModel) {
	model.ResolvedTimelineID = build04UUID(timeline.Id)
	model.URL = types.StringPointerValue(timeline.Url)
	model.LastChangedBy = build04UUID(timeline.LastChangedBy)
	model.LastChangedOn = build04Time(timeline.LastChangedOn)
	model.LatestChangeID = build04Int64(timeline.ChangeId)
	model.Records = []buildTimelineRecordRow{}
	if timeline.Records == nil {
		return
	}
	for _, rec := range *timeline.Records {
		model.Records = append(model.Records, buildTimelineRecordFlatten(rec))
	}
}

func buildTimelineRecordFlatten(rec build.TimelineRecord) buildTimelineRecordRow {
	row := buildTimelineRecordRow{
		ID:               build04UUID(rec.Id),
		ParentID:         build04UUID(rec.ParentId),
		Type:             types.StringPointerValue(rec.Type),
		Name:             types.StringPointerValue(rec.Name),
		RefName:          types.StringPointerValue(rec.RefName),
		Identifier:       types.StringPointerValue(rec.Identifier),
		State:            build04StringOf(rec.State),
		Result:           build04StringOf(rec.Result),
		ResultCode:       types.StringPointerValue(rec.ResultCode),
		Order:            build04Int64(rec.Order),
		Attempt:          build04Int64(rec.Attempt),
		ChangeID:         build04Int64(rec.ChangeId),
		PercentComplete:  build04Int64(rec.PercentComplete),
		CurrentOperation: types.StringPointerValue(rec.CurrentOperation),
		StartTime:        build04Time(rec.StartTime),
		FinishTime:       build04Time(rec.FinishTime),
		LastModified:     build04Time(rec.LastModified),
		WorkerName:       types.StringPointerValue(rec.WorkerName),
		QueueID:          build04Int64(rec.QueueId),
		ErrorCount:       build04Int64(rec.ErrorCount),
		WarningCount:     build04Int64(rec.WarningCount),
		LogID:            types.Int64Null(),
		LogURL:           types.StringNull(),
		TaskID:           types.StringNull(),
		TaskName:         types.StringNull(),
		TaskVersion:      types.StringNull(),
		Issues:           []buildTimelineIssueRow{},
		PreviousAttempts: []buildTimelineAttemptRow{},
	}
	if rec.Log != nil {
		row.LogID = build04Int64(rec.Log.Id)
		row.LogURL = types.StringPointerValue(rec.Log.Url)
	}
	if rec.Task != nil {
		row.TaskID = build04UUID(rec.Task.Id)
		row.TaskName = types.StringPointerValue(rec.Task.Name)
		row.TaskVersion = types.StringPointerValue(rec.Task.Version)
	}
	if rec.Issues != nil {
		for _, issue := range *rec.Issues {
			row.Issues = append(row.Issues, buildTimelineIssueRow{
				Type:     build04StringOf(issue.Type),
				Category: types.StringPointerValue(issue.Category),
				Message:  types.StringPointerValue(issue.Message),
			})
		}
	}
	if rec.PreviousAttempts != nil {
		for _, attempt := range *rec.PreviousAttempts {
			row.PreviousAttempts = append(row.PreviousAttempts, buildTimelineAttemptRow{
				Attempt:    build04Int64(attempt.Attempt),
				RecordID:   build04UUID(attempt.RecordId),
				TimelineID: build04UUID(attempt.TimelineId),
			})
		}
	}
	return row
}
