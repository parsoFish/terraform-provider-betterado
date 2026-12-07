package pipelines

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adoPipelines "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelines"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = (*PipelineRunLogDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*PipelineRunLogDataSource)(nil)
)

// PipelineRunLogDataSource is the data source betterado_pipeline_run_log: the metadata of one log of
// a pipeline run. The log text itself is not exposed.
type PipelineRunLogDataSource struct {
	client *client.AggregatedClient
}

// NewPipelineRunLogDataSource returns the data source betterado_pipeline_run_log.
func NewPipelineRunLogDataSource() datasource.DataSource {
	return &PipelineRunLogDataSource{}
}

type pipelineRunLogModel struct {
	ID            types.String `tfsdk:"id"`
	ProjectID     types.String `tfsdk:"project_id"`
	PipelineID    types.Int64  `tfsdk:"pipeline_id"`
	RunID         types.Int64  `tfsdk:"run_id"`
	LogID         types.Int64  `tfsdk:"log_id"`
	CreatedOn     types.String `tfsdk:"created_on"`
	LastChangedOn types.String `tfsdk:"last_changed_on"`
	LineCount     types.Int64  `tfsdk:"line_count"`
}

func (d *PipelineRunLogDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_pipeline_run_log"
}

func (d *PipelineRunLogDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attributes := pipelineRunProjectAttributes()
	attributes["id"] = schema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "The ID of the data source: `<project_id>/<pipeline_id>/<run_id>/<log_id>`.",
	}
	attributes["log_id"] = schema.Int64Attribute{
		Required:            true,
		MarkdownDescription: "The ID of the log, as listed by `betterado_pipeline_run_logs`.",
	}
	for name, attribute := range pipelineRunLogEntryAttributes() {
		if name != "id" {
			attributes[name] = attribute
		}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads the metadata (timestamps, line count) of one log of a pipeline run " +
			"(`_apis/pipelines/{pipelineId}/runs/{runId}/logs/{logId}`).",
		Attributes: attributes,
	}
}

func (d *PipelineRunLogDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := pipelineAnalysisClientFromProviderData(req.ProviderData, &resp.Diagnostics); agg != nil {
		d.client = agg
	}
}

func (d *PipelineRunLogDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_pipeline_run_log data source Read: provider client not configured")
		return
	}
	var model pipelineRunLogModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := model.ProjectID.ValueString()
	pipelineID := int(model.PipelineID.ValueInt64())
	runID := int(model.RunID.ValueInt64())
	logID := int(model.LogID.ValueInt64())
	log, err := d.client.PipelinesClient.GetLog(ctx, adoPipelines.GetLogArgs{
		Project:    &project,
		PipelineId: &pipelineID,
		RunId:      &runID,
		LogId:      &logID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading pipeline run log",
			fmt.Sprintf("reading log %d of pipeline %d run %d in project %q: %+v", logID, pipelineID, runID, project, err))
		return
	}
	if log == nil {
		resp.Diagnostics.AddError("Error reading pipeline run log",
			fmt.Sprintf("the service returned no log %d for pipeline %d run %d in project %q", logID, pipelineID, runID, project))
		return
	}

	fields, err := pipelineRunLogFieldsOf(*log)
	if err != nil {
		resp.Diagnostics.AddError("Unreadable pipeline run log", err.Error())
		return
	}
	model.ID = types.StringValue(project + "/" + strconv.Itoa(pipelineID) + "/" + strconv.Itoa(runID) + "/" + strconv.Itoa(logID))
	model.CreatedOn = fields.createdOn
	model.LastChangedOn = fields.lastChangedOn
	model.LineCount = fields.lineCount
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
