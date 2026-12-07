package build

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/buildrunextras"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &BuildPipelineAnalysisDataSource{}
	_ datasource.DataSourceWithConfigure = &BuildPipelineAnalysisDataSource{}
)

// BuildPipelineAnalysisDataSource is the framework data source for betterado_build_pipeline_analysis.
// It reads the pipeline failure analysis of one build from the 7.2-preview pipeline analyzer routes
// and returns what the service sent as JSON text, because the service does not document the shape.
type BuildPipelineAnalysisDataSource struct {
	client *client.AggregatedClient
}

// NewBuildPipelineAnalysisDataSource returns a new framework datasource.DataSource for betterado_build_pipeline_analysis.
func NewBuildPipelineAnalysisDataSource() datasource.DataSource {
	return &BuildPipelineAnalysisDataSource{}
}

type buildPipelineAnalysisModel struct {
	ID             types.String `tfsdk:"id"`
	ProjectID      types.String `tfsdk:"project_id"`
	BuildID        types.Int64  `tfsdk:"build_id"`
	AnalysisJSON   types.String `tfsdk:"analysis_json"`
	AnalysisResult types.String `tfsdk:"analysis_result_json"`
}

func (d *BuildPipelineAnalysisDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_pipeline_analysis"
}

func (d *BuildPipelineAnalysisDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the pipeline failure analysis of a build (pipeline run). The service offers it only when pipeline failure " +
			"analysis is enabled for the project and organization (API version 7.2); otherwise the read fails with the service's message. " +
			"Decode the JSON attributes with `jsondecode`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<project_id>/<build_id>`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project the build ran in.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"build_id": schema.Int64Attribute{
				Required:    true,
				Description: "The ID of the build (run).",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"analysis_json": schema.StringAttribute{
				Computed:    true,
				Description: "The analysis of the build as the service returned it, JSON text. Null when the service has none for the build.",
			},
			"analysis_result_json": schema.StringAttribute{
				Computed:    true,
				Description: "The stored analysis result of the build as the service returned it, JSON text. Null when the service has none for the build.",
			},
		},
	}
}

func (d *BuildPipelineAnalysisDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := build05Client(req.ProviderData, "betterado_build_pipeline_analysis")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *BuildPipelineAnalysisDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.BuildRunExtrasClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_pipeline_analysis Read: provider client not configured")
		return
	}
	var model buildPipelineAnalysisModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := model.ProjectID.ValueString()
	buildID := int(model.BuildID.ValueInt64())
	args := buildrunextras.GetPipelineAnalysisArgs{Project: converter.String(project), BuildID: converter.Int(buildID)}

	analysis, analysisErr := d.client.BuildRunExtrasClient.GetPipelineAnalysis(ctx, args)
	result, resultErr := d.client.BuildRunExtrasClient.GetPipelineAnalysisResult(ctx, args)
	for _, err := range []error{analysisErr, resultErr} {
		if err != nil && !utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Error reading the pipeline analysis", err.Error())
			return
		}
	}
	if analysisErr != nil && resultErr != nil {
		resp.Diagnostics.AddError("Pipeline analysis not available",
			fmt.Sprintf("The service has no pipeline analysis for build %d in project %q: %s", buildID, project, analysisErr))
		return
	}

	model.ID = types.StringValue(fmt.Sprintf("%s/%d", project, buildID))
	model.AnalysisJSON = types.StringNull()
	model.AnalysisResult = types.StringNull()
	if analysisErr == nil {
		model.AnalysisJSON = types.StringValue(analysis)
	}
	if resultErr == nil {
		model.AnalysisResult = types.StringValue(result)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
