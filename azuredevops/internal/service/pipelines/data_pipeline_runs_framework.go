package pipelines

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adoPipelines "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelines"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*PipelineRunsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*PipelineRunsDataSource)(nil)
)

// PipelineRunsDataSource is the terraform-plugin-framework data source for
// betterado_pipeline_runs: the runs of one pipeline.
type PipelineRunsDataSource struct {
	client *client.AggregatedClient
}

// NewPipelineRunsDataSource returns a new datasource.DataSource for betterado_pipeline_runs.
func NewPipelineRunsDataSource() datasource.DataSource {
	return &PipelineRunsDataSource{}
}

// pipelineRunsDataModel is the tfsdk state model of the data source.
type pipelineRunsDataModel struct {
	ID         types.String       `tfsdk:"id"`
	ProjectID  types.String       `tfsdk:"project_id"`
	PipelineID types.Int64        `tfsdk:"pipeline_id"`
	Runs       []pipelineRunsItem `tfsdk:"runs"`
}

// pipelineRunsItem is one entry of `runs`.
type pipelineRunsItem struct {
	ID           types.Int64  `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	State        types.String `tfsdk:"state"`
	Result       types.String `tfsdk:"result"`
	CreatedDate  types.String `tfsdk:"created_date"`
	FinishedDate types.String `tfsdk:"finished_date"`
}

func (d *PipelineRunsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_pipeline_runs"
}

func (d *PipelineRunsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the runs of a Pipelines v2 pipeline (`_apis/pipelines/{id}/runs`), in the order the service returns them. The service returns at most 10000 runs.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "`<project_id>/<pipeline_id>`.",
			},
			"project_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The ID or name of the project the pipeline belongs to.",
			},
			"pipeline_id": schema.Int64Attribute{
				Required:            true,
				MarkdownDescription: "The integer ID of the pipeline whose runs are listed.",
			},
			"runs": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The runs of the pipeline.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.Int64Attribute{
							Computed:            true,
							MarkdownDescription: "The integer ID of the run.",
						},
						"name": schema.StringAttribute{
							Computed:            true,
							MarkdownDescription: "The name (run number) of the run.",
						},
						"state": schema.StringAttribute{
							Computed:            true,
							MarkdownDescription: "The state of the run. One of: `unknown`, `inProgress`, `canceling`, `completed`.",
						},
						"result": schema.StringAttribute{
							Computed:            true,
							MarkdownDescription: "The result of the run. One of: `unknown`, `succeeded`, `failed`, `canceled`. Empty if the run has not completed.",
						},
						"created_date": schema.StringAttribute{
							Computed:            true,
							MarkdownDescription: "The creation date/time of the run in RFC3339 format.",
						},
						"finished_date": schema.StringAttribute{
							Computed:            true,
							MarkdownDescription: "The finish date/time of the run in RFC3339 format. Empty if the run has not finished.",
						},
					},
				},
			},
		},
	}
}

func (d *PipelineRunsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	d.client = agg
}

func (d *PipelineRunsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_pipeline_runs data source Read: provider client not configured")
		return
	}

	var model pipelineRunsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := model.ProjectID.ValueString()
	pipelineID := int(model.PipelineID.ValueInt64())

	runs, err := d.client.PipelinesClient.ListRuns(ctx, adoPipelines.ListRunsArgs{
		Project:    &project,
		PipelineId: &pipelineID,
	})
	if err != nil {
		resp.Diagnostics.AddError(
			"Error listing pipeline runs",
			fmt.Sprintf("listing the runs of pipeline %d in project %q: %+v", pipelineID, project, err),
		)
		return
	}

	var items []adoPipelines.Run
	if runs != nil {
		items = *runs
	}
	model.ID = types.StringValue(project + "/" + strconv.Itoa(pipelineID))
	model.Runs = flattenPipelineRunsItems(items)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// flattenPipelineRunsItems maps the API runs to state entries, keeping the service's order.
func flattenPipelineRunsItems(in []adoPipelines.Run) []pipelineRunsItem {
	out := make([]pipelineRunsItem, 0, len(in))
	for _, r := range in {
		item := pipelineRunsItem{
			ID:           types.Int64Value(0),
			Name:         types.StringValue(""),
			State:        types.StringValue(""),
			Result:       types.StringValue(""),
			CreatedDate:  types.StringValue(""),
			FinishedDate: types.StringValue(""),
		}
		if r.Id != nil {
			item.ID = types.Int64Value(int64(*r.Id))
		}
		if r.Name != nil {
			item.Name = types.StringValue(*r.Name)
		}
		if r.State != nil {
			item.State = types.StringValue(string(*r.State))
		}
		if r.Result != nil {
			item.Result = types.StringValue(string(*r.Result))
		}
		if r.CreatedDate != nil && !r.CreatedDate.Time.IsZero() {
			item.CreatedDate = types.StringValue(r.CreatedDate.Time.UTC().Format(time.RFC3339))
		}
		if r.FinishedDate != nil && !r.FinishedDate.Time.IsZero() {
			item.FinishedDate = types.StringValue(r.FinishedDate.Time.UTC().Format(time.RFC3339))
		}
		out = append(out, item)
	}
	return out
}
