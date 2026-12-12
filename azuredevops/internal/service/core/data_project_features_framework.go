package core

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*ProjectFeaturesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ProjectFeaturesDataSource)(nil)
)

// ProjectFeaturesDataSource is the terraform-plugin-framework implementation of
// data.betterado_project_features: it reads the state of a project's features
// without managing them.
type ProjectFeaturesDataSource struct {
	client *client.AggregatedClient
}

// NewProjectFeaturesDataSource returns a new datasource.DataSource for
// data.betterado_project_features.
func NewProjectFeaturesDataSource() datasource.DataSource {
	return &ProjectFeaturesDataSource{}
}

// projectFeaturesDataModel is the Terraform state model for
// data.betterado_project_features.
type projectFeaturesDataModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	Features  types.Map    `tfsdk:"features"`
}

func (d *ProjectFeaturesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_project_features"
}

func (d *ProjectFeaturesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads whether each Azure DevOps feature (boards, repositories, pipelines, testplans, artifacts) is enabled on a project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The project id.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The id (a UUID) of the project to read the feature states of.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"features": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The state, `enabled` or `disabled`, of each feature the service reports for the project, keyed by `boards`, `repositories`, `pipelines`, `testplans` and `artifacts`.",
			},
		},
	}
}

func (d *ProjectFeaturesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *ProjectFeaturesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model projectFeaturesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	states, err := getProjectFeatureStates(ctx, d.client.FeatureManagementClient, projectID)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("project not found",
				fmt.Sprintf("Project %q does not exist", projectID))
			return
		}
		resp.Diagnostics.AddError("reading project feature states", err.Error())
		return
	}

	features := make(map[string]string, len(*states))
	for k, v := range *states {
		features[string(k)] = string(v)
	}
	featuresVal, diags := types.MapValueFrom(ctx, types.StringType, features)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(projectID)
	model.Features = featuresVal
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
