package pipelines

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	schemavalidator "github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adoPipelines "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelines"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = (*PipelineRunArtifactDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*PipelineRunArtifactDataSource)(nil)
)

// PipelineRunArtifactDataSource is the data source betterado_pipeline_run_artifact: one named
// artifact of a pipeline run. The signed download URL is a time-limited credential and is not exposed.
type PipelineRunArtifactDataSource struct {
	client *client.AggregatedClient
}

// NewPipelineRunArtifactDataSource returns the data source betterado_pipeline_run_artifact.
func NewPipelineRunArtifactDataSource() datasource.DataSource {
	return &PipelineRunArtifactDataSource{}
}

type pipelineRunArtifactModel struct {
	ID           types.String `tfsdk:"id"`
	ProjectID    types.String `tfsdk:"project_id"`
	PipelineID   types.Int64  `tfsdk:"pipeline_id"`
	RunID        types.Int64  `tfsdk:"run_id"`
	ArtifactName types.String `tfsdk:"artifact_name"`
	Name         types.String `tfsdk:"name"`
}

func (d *PipelineRunArtifactDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_pipeline_run_artifact"
}

func (d *PipelineRunArtifactDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attributes := pipelineRunProjectAttributes()
	attributes["id"] = schema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "The ID of the data source: `<project_id>/<pipeline_id>/<run_id>/<artifact_name>`.",
	}
	attributes["artifact_name"] = schema.StringAttribute{
		Required:            true,
		MarkdownDescription: "The name of the artifact to look up. The service has no list of a run's artifacts, so the name is required.",
		Validators:          []schemavalidator.String{stringvalidator.LengthAtLeast(1)},
	}
	attributes["name"] = schema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "The name of the artifact, as the service reports it.",
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads one artifact of a pipeline run by name " +
			"(`_apis/pipelines/{pipelineId}/runs/{runId}/artifacts`). Reading fails when the run has no artifact of that name.",
		Attributes: attributes,
	}
}

func (d *PipelineRunArtifactDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := pipelineAnalysisClientFromProviderData(req.ProviderData, &resp.Diagnostics); agg != nil {
		d.client = agg
	}
}

func (d *PipelineRunArtifactDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_pipeline_run_artifact data source Read: provider client not configured")
		return
	}
	var model pipelineRunArtifactModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := model.ProjectID.ValueString()
	pipelineID := int(model.PipelineID.ValueInt64())
	runID := int(model.RunID.ValueInt64())
	artifactName := model.ArtifactName.ValueString()
	artifact, err := d.client.PipelinesClient.GetArtifact(ctx, adoPipelines.GetArtifactArgs{
		Project:      &project,
		PipelineId:   &pipelineID,
		RunId:        &runID,
		ArtifactName: &artifactName,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading pipeline run artifact",
			fmt.Sprintf("reading artifact %q of pipeline %d run %d in project %q: %+v", artifactName, pipelineID, runID, project, err))
		return
	}
	if artifact == nil || artifact.Name == nil {
		resp.Diagnostics.AddError("Error reading pipeline run artifact",
			fmt.Sprintf("the service returned no artifact %q for pipeline %d run %d in project %q", artifactName, pipelineID, runID, project))
		return
	}

	model.ID = types.StringValue(project + "/" + strconv.Itoa(pipelineID) + "/" + strconv.Itoa(runID) + "/" + artifactName)
	model.Name = types.StringValue(*artifact.Name)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
