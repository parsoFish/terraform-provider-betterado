package release

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releasesettings"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource              = &releaseSettingsDataSource{}
	_ datasource.DataSourceWithConfigure = &releaseSettingsDataSource{}
)

// releaseSettingsDataSource is the terraform-plugin-framework data source for
// betterado_release_settings.
type releaseSettingsDataSource struct {
	client *client.AggregatedClient
}

// NewReleaseSettingsDataSource returns a new framework data source for betterado_release_settings.
func NewReleaseSettingsDataSource() datasource.DataSource {
	return &releaseSettingsDataSource{}
}

func (d *releaseSettingsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_settings"
}

func releaseSettingsPolicyDataSchema(description string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Computed:    true,
		Description: description,
		Attributes: map[string]schema.Attribute{
			"days_to_keep":     schema.Int64Attribute{Computed: true, Description: "The number of days to keep a release in an environment."},
			"releases_to_keep": schema.Int64Attribute{Computed: true, Description: "The number of releases to keep in an environment."},
			"retain_build":     schema.BoolAttribute{Computed: true, Description: "Whether the build of a retained release is retained as well."},
		},
	}
}

func (d *releaseSettingsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the release retention and compliance settings of an Azure DevOps project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The project the settings belong to (the same as project_id).",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project the settings belong to.",
			},
			"retention": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "Release retention settings of the project.",
				Attributes: map[string]schema.Attribute{
					"days_to_keep_deleted_releases": schema.Int64Attribute{
						Computed:    true,
						Description: "The number of days a deleted release is kept before it is destroyed.",
					},
					"default_environment_retention_policy": releaseSettingsPolicyDataSchema(
						"The retention policy a new release definition environment starts with.",
					),
					"maximum_environment_retention_policy": releaseSettingsPolicyDataSchema(
						"The upper bound of the retention policy of any release definition environment.",
					),
				},
			},
			"compliance": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "Release compliance settings of the project.",
				Attributes: map[string]schema.Attribute{
					"check_for_credentials_and_other_secrets": schema.BoolAttribute{
						Computed:    true,
						Description: "Whether release definitions are scanned for credentials and other secrets.",
					},
				},
			},
		},
	}
}

func (d *releaseSettingsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return
	}
	d.client = c
}

func (d *releaseSettingsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_settings data source Read: provider client not configured")
		return
	}
	var model releaseSettingsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	settings, err := d.client.ReleaseSettingsClient.GetReleaseSettings(ctx, releasesettings.GetReleaseSettingsArgs{Project: &projectID})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading release settings of project %q: %s", projectID, err))
		return
	}
	model.ID = model.ProjectID
	resp.Diagnostics.Append(releaseSettingsFromAPI(&model, settings)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
