package core

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/coreextras"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*ProjectSettingsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ProjectSettingsDataSource)(nil)
)

// ProjectSettingsDataSource is the terraform-plugin-framework implementation of
// data.betterado_project_settings.
type ProjectSettingsDataSource struct {
	client *client.AggregatedClient
}

// NewProjectSettingsDataSource returns a new datasource.DataSource.
func NewProjectSettingsDataSource() datasource.DataSource {
	return &ProjectSettingsDataSource{}
}

type projectSettingsDataModel struct {
	ID           types.String `tfsdk:"id"`
	ProjectID    types.String `tfsdk:"project_id"`
	AdminMessage types.String `tfsdk:"admin_message"`
}

func (d *ProjectSettingsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_project_settings"
}

func (d *ProjectSettingsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the settings of an Azure DevOps project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The id or name of the project.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"admin_message": schema.StringAttribute{
				Computed:    true,
				Description: "The message administrators show to everyone in the project.",
			},
		},
	}
}

func (d *ProjectSettingsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *ProjectSettingsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model projectSettingsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	settings, err := d.client.CoreExtrasClient.GetProjectSettings(d.client.Ctx, &coreextras.GetProjectSettingsArgs{
		Project: converter.String(model.ProjectID.ValueString()),
	})
	if err != nil {
		resp.Diagnostics.AddError("reading project settings", fmt.Sprintf("Error reading settings of project %q: %v", model.ProjectID.ValueString(), err))
		return
	}

	model.ID = types.StringValue(model.ProjectID.ValueString())
	model.AdminMessage = types.StringValue("")
	if settings != nil && settings.AdminMessage != nil {
		model.AdminMessage = types.StringValue(*settings.AdminMessage)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
