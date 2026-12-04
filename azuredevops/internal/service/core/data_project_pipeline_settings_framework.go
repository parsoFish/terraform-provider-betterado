package core

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*ProjectPipelineSettingsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ProjectPipelineSettingsDataSource)(nil)
)

// ProjectPipelineSettingsDataSource is the terraform-plugin-framework implementation of
// data.betterado_project_pipeline_settings: the effective pipeline general settings of a
// project, whoever manages them.
type ProjectPipelineSettingsDataSource struct {
	client *client.AggregatedClient
}

// NewProjectPipelineSettingsDataSource returns a new datasource.DataSource.
func NewProjectPipelineSettingsDataSource() datasource.DataSource {
	return &ProjectPipelineSettingsDataSource{}
}

func (d *ProjectPipelineSettingsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_project_pipeline_settings"
}

func (d *ProjectPipelineSettingsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed:    true,
			Description: "The project id.",
		},
		"project_id": schema.StringAttribute{
			Required:    true,
			Description: "The UUID of the project.",
			Validators: []validator.String{
				stringvalidator.RegexMatches(
					regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`),
					"must be a valid UUID",
				),
			},
		},
	}
	for _, f := range projectPipelineSettingsFields {
		attrs[f.name] = schema.BoolAttribute{
			Computed:    true,
			Description: f.description,
		}
	}
	resp.Schema = schema.Schema{
		Description: "Reads the pipeline general settings of an Azure DevOps project. A setting the service does not report is null.",
		Attributes:  attrs,
	}
}

func (d *ProjectPipelineSettingsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *ProjectPipelineSettingsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model projectPipelineSettingsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID := model.ProjectID.ValueString()

	settings, err := d.client.BuildClient.GetBuildGeneralSettings(d.client.Ctx, build.GetBuildGeneralSettingsArgs{
		Project: converter.String(projectID),
	})
	if err != nil {
		resp.Diagnostics.AddError("reading project pipeline settings", err.Error())
		return
	}

	model.ID = types.StringValue(projectID)
	for _, f := range projectPipelineSettingsFields {
		*f.model(&model) = types.BoolNull()
	}
	projectPipelineSettingsFlatten(settings, &model, false)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
