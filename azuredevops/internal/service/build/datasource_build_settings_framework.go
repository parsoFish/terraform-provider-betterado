package build

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &BuildSettingsDataSource{}
	_ datasource.DataSourceWithConfigure = &BuildSettingsDataSource{}
)

// BuildSettingsDataSource is the framework data source for betterado_build_settings.
type BuildSettingsDataSource struct {
	client *client.AggregatedClient
}

// NewBuildSettingsDataSource returns a new framework datasource.DataSource for betterado_build_settings.
func NewBuildSettingsDataSource() datasource.DataSource {
	return &BuildSettingsDataSource{}
}

func (d *BuildSettingsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_settings"
}

func (d *BuildSettingsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the build settings: the default and the maximum retention policy of builds and how long " +
			"deleted builds are kept. Without `project_id` the organisation-wide settings are read.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the project the settings were read for, or `organization` when no project is set.",
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID or name of the project to read the settings for. Without it the organisation-wide settings are read.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"days_to_keep_deleted_builds_before_destroy": schema.Int64Attribute{Computed: true, Description: buildSettingsDaysDescription},
			"default_retention_policy":                   buildSettingsDataSourcePolicyAttribute(buildSettingsDefaultDoc),
			"maximum_retention_policy":                   buildSettingsDataSourcePolicyAttribute(buildSettingsMaximumDoc),
		},
	}
}

func (d *BuildSettingsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("betterado_build_settings: expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.client = c
}

func (d *BuildSettingsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_settings Read: provider client not configured")
		return
	}
	var model buildSettingsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := buildSettingsProject(model.ProjectID)
	got, err := d.client.BuildClient.GetBuildSettings(ctx, build.GetBuildSettingsArgs{Project: project})
	if err != nil {
		resp.Diagnostics.AddError("Error reading build settings", err.Error())
		return
	}
	if got == nil {
		resp.Diagnostics.AddError("Error reading build settings", "the API returned no build settings")
		return
	}
	days, def, maxi, diags := buildSettingsFlatten(ctx, got)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(buildSettingsIDFor(project))
	model.DaysToKeepDeletedBuildsBeforeDestroy = days
	model.DefaultRetentionPolicy = def
	model.MaximumRetentionPolicy = maxi
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
