package build

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// buildTimelineUUIDPattern matches the textual form of a UUID.
var buildTimelineUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &BuildTimelineDataSource{}
	_ datasource.DataSourceWithConfigure = &BuildTimelineDataSource{}
)

// BuildTimelineDataSource is the framework data source for betterado_build_timeline. It reads the
// timeline of a run: its stages, jobs and tasks with their state, result and timestamps, or the
// records of one stage.
type BuildTimelineDataSource struct {
	client *client.AggregatedClient
}

// NewBuildTimelineDataSource returns a new framework datasource.DataSource for betterado_build_timeline.
func NewBuildTimelineDataSource() datasource.DataSource {
	return &BuildTimelineDataSource{}
}

type buildTimelineDataSourceModel struct {
	ID                 types.String             `tfsdk:"id"`
	ProjectID          types.String             `tfsdk:"project_id"`
	BuildID            types.Int64              `tfsdk:"build_id"`
	TimelineID         types.String             `tfsdk:"timeline_id"`
	StageName          types.String             `tfsdk:"stage_name"`
	ChangeID           types.Int64              `tfsdk:"change_id"`
	PlanID             types.String             `tfsdk:"plan_id"`
	ResolvedTimelineID types.String             `tfsdk:"resolved_timeline_id"`
	URL                types.String             `tfsdk:"url"`
	LastChangedBy      types.String             `tfsdk:"last_changed_by"`
	LastChangedOn      types.String             `tfsdk:"last_changed_on"`
	LatestChangeID     types.Int64              `tfsdk:"latest_change_id"`
	Records            []buildTimelineRecordRow `tfsdk:"records"`
}

type buildTimelineRecordRow struct {
	ID               types.String              `tfsdk:"id"`
	ParentID         types.String              `tfsdk:"parent_id"`
	Type             types.String              `tfsdk:"type"`
	Name             types.String              `tfsdk:"name"`
	RefName          types.String              `tfsdk:"ref_name"`
	Identifier       types.String              `tfsdk:"identifier"`
	State            types.String              `tfsdk:"state"`
	Result           types.String              `tfsdk:"result"`
	ResultCode       types.String              `tfsdk:"result_code"`
	Order            types.Int64               `tfsdk:"order"`
	Attempt          types.Int64               `tfsdk:"attempt"`
	ChangeID         types.Int64               `tfsdk:"change_id"`
	PercentComplete  types.Int64               `tfsdk:"percent_complete"`
	CurrentOperation types.String              `tfsdk:"current_operation"`
	StartTime        types.String              `tfsdk:"start_time"`
	FinishTime       types.String              `tfsdk:"finish_time"`
	LastModified     types.String              `tfsdk:"last_modified"`
	WorkerName       types.String              `tfsdk:"worker_name"`
	QueueID          types.Int64               `tfsdk:"queue_id"`
	ErrorCount       types.Int64               `tfsdk:"error_count"`
	WarningCount     types.Int64               `tfsdk:"warning_count"`
	LogID            types.Int64               `tfsdk:"log_id"`
	LogURL           types.String              `tfsdk:"log_url"`
	TaskID           types.String              `tfsdk:"task_id"`
	TaskName         types.String              `tfsdk:"task_name"`
	TaskVersion      types.String              `tfsdk:"task_version"`
	Issues           []buildTimelineIssueRow   `tfsdk:"issues"`
	PreviousAttempts []buildTimelineAttemptRow `tfsdk:"previous_attempts"`
}

type buildTimelineIssueRow struct {
	Type     types.String `tfsdk:"type"`
	Category types.String `tfsdk:"category"`
	Message  types.String `tfsdk:"message"`
}

type buildTimelineAttemptRow struct {
	Attempt    types.Int64  `tfsdk:"attempt"`
	RecordID   types.String `tfsdk:"record_id"`
	TimelineID types.String `tfsdk:"timeline_id"`
}

func (d *BuildTimelineDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_timeline"
}

func (d *BuildTimelineDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	uuidValidator := []validator.String{validate.UUIDStringCanonical()}
	computedString := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: description}
	}
	computedInt := func(description string) schema.Int64Attribute {
		return schema.Int64Attribute{Computed: true, Description: description}
	}
	resp.Schema = schema.Schema{
		Description: "Reads the timeline of a run (a build): its stages, jobs and tasks with their state, result and " +
			"timestamps. Set `stage_name` to read the records of one stage only.",
		Attributes: map[string]schema.Attribute{
			"id": computedString("`<project_id>/<build_id>`, followed by `/<stage_name>` when a stage is read."),
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project the run belongs to.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"build_id": schema.Int64Attribute{
				Required:    true,
				Description: "The ID of the run.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"timeline_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID of the timeline to read. Without it the run's own timeline is read.",
				Validators:  uuidValidator,
			},
			"stage_name": schema.StringAttribute{
				Optional: true,
				Description: "The reference name of a stage (`ref_name` of a record of type `Stage`). Only the records of that stage are returned. " +
					"Served by Azure DevOps Services at API version 7.2.",
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"change_id": schema.Int64Attribute{
				Optional:    true,
				Description: "Only the records changed after this change ID are returned.",
				Validators:  []validator.Int64{int64validator.AtLeast(0)},
			},
			"plan_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID of the orchestration plan the timeline belongs to.",
				Validators:  uuidValidator,
			},
			"resolved_timeline_id": computedString("The ID of the timeline that was read."),
			"url":                  computedString("The REST URL of the timeline."),
			"last_changed_by":      computedString("The ID of the process or person that last changed the timeline."),
			"last_changed_on":      computedString("When the timeline was last changed (RFC 3339)."),
			"latest_change_id":     computedInt("The change ID of the timeline, to pass as `change_id` on a later read."),
			"records": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The records of the timeline: stages, phases, jobs and tasks, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                computedString("The ID of the record."),
						"parent_id":         computedString("The ID of the parent record. Empty for a stage."),
						"type":              computedString("The record type: `Stage`, `Phase`, `Job`, `Task` or `Checkpoint`."),
						"name":              computedString("The name of the record."),
						"ref_name":          computedString("The reference name of the record. For a stage this is the name `stage_name` takes."),
						"identifier":        computedString("The identifier that is consistent across attempts."),
						"state":             computedString("The state: `pending`, `inProgress` or `completed`."),
						"result":            computedString("The result, once the record completed: `succeeded`, `succeededWithIssues`, `failed`, `canceled`, `skipped` or `abandoned`."),
						"result_code":       computedString("The result code."),
						"order":             computedInt("The ordinal of the record relative to its siblings."),
						"attempt":           computedInt("The attempt number of the record."),
						"change_id":         computedInt("The change ID of the record."),
						"percent_complete":  computedInt("The current completion percentage."),
						"current_operation": computedString("A string that describes the current operation."),
						"start_time":        computedString("When the record started (RFC 3339)."),
						"finish_time":       computedString("When the record finished (RFC 3339)."),
						"last_modified":     computedString("When the record was last modified (RFC 3339)."),
						"worker_name":       computedString("The name of the agent that ran the operation."),
						"queue_id":          computedInt("The ID of the queue the operation ran on."),
						"error_count":       computedInt("The number of errors the operation produced."),
						"warning_count":     computedInt("The number of warnings the operation produced."),
						"log_id":            computedInt("The ID of the log the operation produced."),
						"log_url":           computedString("The URL of the log the operation produced."),
						"task_id":           computedString("The ID of the task definition a task record ran."),
						"task_name":         computedString("The name of the task definition a task record ran."),
						"task_version":      computedString("The version of the task definition a task record ran."),
						"issues": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The errors and warnings the operation produced.",
							NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
								"type":     computedString("`error` or `warning`."),
								"category": computedString("The category of the issue."),
								"message":  computedString("The description of the issue."),
							}},
						},
						"previous_attempts": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The earlier attempts of the record.",
							NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
								"attempt":     computedInt("The attempt number."),
								"record_id":   computedString("The ID of the record that represents the attempt."),
								"timeline_id": computedString("The ID of the timeline that owns that record."),
							}},
						},
					},
				},
			},
		},
	}
}

func (d *BuildTimelineDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("betterado_build_timeline: expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.client = c
}
