package pipelines

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adoPipelines "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelines"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = (*PipelineRunLogsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*PipelineRunLogsDataSource)(nil)
)

// PipelineRunLogsDataSource is the data source betterado_pipeline_run_logs: the metadata of the logs
// of one pipeline run. The log text itself is not exposed.
type PipelineRunLogsDataSource struct {
	client *client.AggregatedClient
}

// NewPipelineRunLogsDataSource returns the data source betterado_pipeline_run_logs.
func NewPipelineRunLogsDataSource() datasource.DataSource {
	return &PipelineRunLogsDataSource{}
}

type pipelineRunLogsModel struct {
	ID         types.String `tfsdk:"id"`
	ProjectID  types.String `tfsdk:"project_id"`
	PipelineID types.Int64  `tfsdk:"pipeline_id"`
	RunID      types.Int64  `tfsdk:"run_id"`
	Logs       types.List   `tfsdk:"logs"`
}

var pipelineRunLogEntryType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"id":              types.Int64Type,
	"created_on":      types.StringType,
	"last_changed_on": types.StringType,
	"line_count":      types.Int64Type,
}}

// pipelineRunProjectAttributes are the project input shared by the run data sources.
func pipelineRunProjectAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"project_id": schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "The ID or name of the project the pipeline belongs to.",
		},
		"pipeline_id": schema.Int64Attribute{
			Required:            true,
			MarkdownDescription: "The integer ID of the pipeline.",
		},
		"run_id": schema.Int64Attribute{
			Required:            true,
			MarkdownDescription: "The integer ID of the pipeline run.",
		},
	}
}

func (d *PipelineRunLogsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_pipeline_run_logs"
}

func (d *PipelineRunLogsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attributes := pipelineRunProjectAttributes()
	attributes["id"] = schema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "The ID of the data source: `<project_id>/<pipeline_id>/<run_id>`.",
	}
	attributes["logs"] = schema.ListNestedAttribute{
		Computed:            true,
		MarkdownDescription: "The logs of the run, in the order the service returns them. Empty while the run has produced none.",
		NestedObject:        schema.NestedAttributeObject{Attributes: pipelineRunLogEntryAttributes()},
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads the metadata (ID, timestamps, line count) of the logs of a pipeline run " +
			"(`_apis/pipelines/{pipelineId}/runs/{runId}/logs`).",
		Attributes: attributes,
	}
}

// pipelineRunLogEntryAttributes are the computed attributes of one log.
func pipelineRunLogEntryAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":              schema.Int64Attribute{Computed: true, MarkdownDescription: "The ID of the log."},
		"created_on":      schema.StringAttribute{Computed: true, MarkdownDescription: "When the log was created, RFC3339."},
		"last_changed_on": schema.StringAttribute{Computed: true, MarkdownDescription: "When the log last changed, RFC3339."},
		"line_count":      schema.Int64Attribute{Computed: true, MarkdownDescription: "The number of lines in the log."},
	}
}

func (d *PipelineRunLogsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := pipelineAnalysisClientFromProviderData(req.ProviderData, &resp.Diagnostics); agg != nil {
		d.client = agg
	}
}

func (d *PipelineRunLogsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_pipeline_run_logs data source Read: provider client not configured")
		return
	}
	var model pipelineRunLogsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := model.ProjectID.ValueString()
	pipelineID := int(model.PipelineID.ValueInt64())
	runID := int(model.RunID.ValueInt64())
	collection, err := d.client.PipelinesClient.ListLogs(ctx, adoPipelines.ListLogsArgs{
		Project:    &project,
		PipelineId: &pipelineID,
		RunId:      &runID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading pipeline run logs",
			fmt.Sprintf("reading the logs of pipeline %d run %d in project %q: %+v", pipelineID, runID, project, err))
		return
	}

	var logs []adoPipelines.Log
	if collection != nil && collection.Logs != nil {
		logs = *collection.Logs
	}
	list, diags := flattenPipelineRunLogs(logs)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(project + "/" + strconv.Itoa(pipelineID) + "/" + strconv.Itoa(runID))
	model.Logs = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// pipelineRunLogFields are the state values of one log.
type pipelineRunLogFields struct {
	id            types.Int64
	createdOn     types.String
	lastChangedOn types.String
	lineCount     types.Int64
}

// pipelineRunLogFieldsOf reads one log; a field the service leaves out is empty (id and line count 0).
// A line count beyond int64 is an error rather than a wrapped value.
func pipelineRunLogFieldsOf(log adoPipelines.Log) (pipelineRunLogFields, error) {
	fields := pipelineRunLogFields{
		id:            types.Int64Value(0),
		createdOn:     types.StringValue(""),
		lastChangedOn: types.StringValue(""),
		lineCount:     types.Int64Value(0),
	}
	if log.Id != nil {
		fields.id = types.Int64Value(int64(*log.Id))
	}
	if log.CreatedOn != nil && !log.CreatedOn.Time.IsZero() {
		fields.createdOn = types.StringValue(log.CreatedOn.Time.UTC().Format(time.RFC3339))
	}
	if log.LastChangedOn != nil && !log.LastChangedOn.Time.IsZero() {
		fields.lastChangedOn = types.StringValue(log.LastChangedOn.Time.UTC().Format(time.RFC3339))
	}
	if log.LineCount != nil {
		if *log.LineCount > math.MaxInt64 {
			return pipelineRunLogFields{}, fmt.Errorf("line count %d of log does not fit an int64", *log.LineCount)
		}
		fields.lineCount = types.Int64Value(int64(*log.LineCount))
	}
	return fields, nil
}

// flattenPipelineRunLogs turns the service's logs into the state list.
func flattenPipelineRunLogs(logs []adoPipelines.Log) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	elements := make([]attr.Value, 0, len(logs))
	for _, log := range logs {
		fields, err := pipelineRunLogFieldsOf(log)
		if err != nil {
			diags.AddError("Unreadable pipeline run log", err.Error())
			return types.ListNull(pipelineRunLogEntryType), diags
		}
		object, d := types.ObjectValue(pipelineRunLogEntryType.AttrTypes, map[string]attr.Value{
			"id":              fields.id,
			"created_on":      fields.createdOn,
			"last_changed_on": fields.lastChangedOn,
			"line_count":      fields.lineCount,
		})
		diags.Append(d...)
		elements = append(elements, object)
	}
	if diags.HasError() {
		return types.ListNull(pipelineRunLogEntryType), diags
	}
	list, d := types.ListValue(pipelineRunLogEntryType, elements)
	diags.Append(d...)
	return list, diags
}
