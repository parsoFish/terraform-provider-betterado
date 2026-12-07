package release

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releasetracking"
)

var _ datasource.DataSource = &releaseEnvironmentTasksDataSource{}

// releaseEnvironmentTasksDataSource is the data source for betterado_release_environment_tasks.
type releaseEnvironmentTasksDataSource struct {
	client *client.AggregatedClient
}

// NewReleaseEnvironmentTasksDataSource returns the data source for betterado_release_environment_tasks.
func NewReleaseEnvironmentTasksDataSource() datasource.DataSource {
	return &releaseEnvironmentTasksDataSource{}
}

// releaseEnvironmentTaskItem is one task of the listing.
type releaseEnvironmentTaskItem struct {
	ID              types.Int64  `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	Rank            types.Int64  `tfsdk:"rank"`
	Status          types.String `tfsdk:"status"`
	ResultCode      types.String `tfsdk:"result_code"`
	AgentName       types.String `tfsdk:"agent_name"`
	StartTime       types.String `tfsdk:"start_time"`
	FinishTime      types.String `tfsdk:"finish_time"`
	PercentComplete types.Int64  `tfsdk:"percent_complete"`
	LineCount       types.Int64  `tfsdk:"line_count"`
	TaskID          types.String `tfsdk:"task_id"`
	TaskName        types.String `tfsdk:"task_name"`
	TaskVersion     types.String `tfsdk:"task_version"`
	TimelineRecord  types.String `tfsdk:"timeline_record_id"`
}

type releaseEnvironmentTasksDataModel struct {
	ID            types.String                 `tfsdk:"id"`
	ProjectID     types.String                 `tfsdk:"project_id"`
	ReleaseID     types.Int64                  `tfsdk:"release_id"`
	EnvironmentID types.Int64                  `tfsdk:"environment_id"`
	DeployPhaseID types.Int64                  `tfsdk:"deploy_phase_id"`
	AttemptID     types.Int64                  `tfsdk:"attempt_id"`
	Tasks         []releaseEnvironmentTaskItem `tfsdk:"tasks"`
}

func (d *releaseEnvironmentTasksDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_environment_tasks"
}

func (d *releaseEnvironmentTasksDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computedString := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: description}
	}
	computedInt := func(description string) schema.Int64Attribute {
		return schema.Int64Attribute{Computed: true, Description: description}
	}
	atLeastOne := []validator.Int64{int64validator.AtLeast(1)}
	resp.Schema = schema.Schema{
		Description: "Lists the tasks that ran in a stage (environment) of a release, or in one of its deploy phases, from Azure DevOps. " +
			"Release tasks are runtime state: Terraform cannot create them.",
		Attributes: map[string]schema.Attribute{
			"id":         schema.StringAttribute{Computed: true, Description: "A stable ID for this data source."},
			"project_id": schema.StringAttribute{Required: true, Description: "The ID of the project."},
			"release_id": schema.Int64Attribute{Required: true, Description: "The numeric ID of the release."},
			"environment_id": schema.Int64Attribute{
				Required:    true,
				Description: "The numeric ID of the stage in the release (not the ID of the stage in the release definition).",
			},
			"deploy_phase_id": schema.Int64Attribute{
				Optional:    true,
				Description: "The ID of a deploy phase of the stage. When set, only the tasks of that phase are listed.",
				Validators:  atLeastOne,
			},
			"attempt_id": schema.Int64Attribute{
				Optional:    true,
				Description: "The deployment attempt of the stage to list the tasks of. The service defaults to the latest attempt.",
				Validators:  atLeastOne,
			},
			"tasks": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The tasks, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                 computedInt("The ID of the task in the release."),
						"name":               computedString("The name of the task."),
						"rank":               computedInt("The rank (order) of the task."),
						"status":             computedString("The status of the task."),
						"result_code":        computedString("The result code of the task."),
						"agent_name":         computedString("The name of the agent the task ran on."),
						"start_time":         computedString("When the task started (RFC 3339)."),
						"finish_time":        computedString("When the task finished (RFC 3339)."),
						"percent_complete":   computedInt("How far the task has run, in percent."),
						"line_count":         computedInt("The number of lines in the task's log."),
						"task_id":            computedString("The ID of the task definition the task runs."),
						"task_name":          computedString("The name of the task definition."),
						"task_version":       computedString("The version of the task definition."),
						"timeline_record_id": computedString("The ID of the task's timeline record."),
					},
				},
			},
		},
	}
}

func (d *releaseEnvironmentTasksDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := releaseTrackingConfigure(req, resp); c != nil {
		d.client = c
	}
}

func (d *releaseEnvironmentTasksDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		releaseTrackingNotConfigured(&resp.Diagnostics, "betterado_release_environment_tasks")
		return
	}
	var model releaseEnvironmentTasksDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	releaseID := int(model.ReleaseID.ValueInt64())
	environmentID := int(model.EnvironmentID.ValueInt64())
	args := releasetracking.GetEnvironmentTasksArgs{Project: &projectID, ReleaseID: &releaseID, EnvironmentID: &environmentID}
	if !model.DeployPhaseID.IsNull() {
		v := int(model.DeployPhaseID.ValueInt64())
		args.DeployPhaseID = &v
	}
	if !model.AttemptID.IsNull() {
		v := int(model.AttemptID.ValueInt64())
		args.AttemptID = &v
	}
	tasks, err := d.client.ReleaseTrackingClient.GetEnvironmentTasks(d.client.Ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading the tasks of environment %d of release %d (project: %s): %+v", environmentID, releaseID, projectID, err))
		return
	}

	items := make([]releaseEnvironmentTaskItem, 0, len(tasks))
	for i := range tasks {
		items = append(items, flattenReleaseEnvironmentTask(&tasks[i]))
	}
	model.Tasks = items
	model.ID = types.StringValue(releaseEnvironmentTasksID(projectID, releaseID, environmentID, model))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// releaseEnvironmentTasksID names the listing by everything that selects it.
func releaseEnvironmentTasksID(projectID string, releaseID, environmentID int, model releaseEnvironmentTasksDataModel) string {
	id := fmt.Sprintf("release-environment-tasks-%s-%d-%d", projectID, releaseID, environmentID)
	if !model.DeployPhaseID.IsNull() {
		id += fmt.Sprintf("-phase-%d", model.DeployPhaseID.ValueInt64())
	}
	if !model.AttemptID.IsNull() {
		id += fmt.Sprintf("-attempt-%d", model.AttemptID.ValueInt64())
	}
	return id
}

func flattenReleaseEnvironmentTask(task *releaseapi.ReleaseTask) releaseEnvironmentTaskItem {
	item := releaseEnvironmentTaskItem{
		ID:              releaseTrackingInt(task.Id),
		Name:            releaseTrackingString(task.Name),
		Rank:            releaseTrackingInt(task.Rank),
		Status:          releaseTrackingEnum(task.Status),
		ResultCode:      releaseTrackingString(task.ResultCode),
		AgentName:       releaseTrackingString(task.AgentName),
		StartTime:       releaseTrackingTime(task.StartTime),
		FinishTime:      releaseTrackingTime(task.FinishTime),
		PercentComplete: releaseTrackingInt(task.PercentComplete),
		LineCount:       types.Int64Null(),
		TaskID:          types.StringNull(),
		TaskName:        types.StringNull(),
		TaskVersion:     types.StringNull(),
		TimelineRecord:  types.StringNull(),
	}
	if task.LineCount != nil {
		item.LineCount = types.Int64Value(int64(*task.LineCount))
	}
	if task.Task != nil {
		if task.Task.Id != nil {
			item.TaskID = types.StringValue(task.Task.Id.String())
		}
		item.TaskName = releaseTrackingString(task.Task.Name)
		item.TaskVersion = releaseTrackingString(task.Task.Version)
	}
	if task.TimelineRecordId != nil {
		item.TimelineRecord = types.StringValue(task.TimelineRecordId.String())
	}
	return item
}
