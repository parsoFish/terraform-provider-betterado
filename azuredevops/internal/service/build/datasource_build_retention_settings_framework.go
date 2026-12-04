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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &BuildRetentionSettingsDataSource{}
	_ datasource.DataSourceWithConfigure = &BuildRetentionSettingsDataSource{}
)

// BuildRetentionSettingsDataSource is the framework data source for betterado_build_retention_settings.
type BuildRetentionSettingsDataSource struct {
	client *client.AggregatedClient
}

// NewBuildRetentionSettingsDataSource returns a new framework datasource.DataSource for betterado_build_retention_settings.
func NewBuildRetentionSettingsDataSource() datasource.DataSource {
	return &BuildRetentionSettingsDataSource{}
}

func (d *BuildRetentionSettingsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_retention_settings"
}

func (d *BuildRetentionSettingsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := map[string]schema.Attribute{
		"id": schema.StringAttribute{Computed: true, Description: "The ID of the project the settings belong to."},
		"project_id": schema.StringAttribute{
			Required:    true,
			Description: "The ID or name of the project.",
			Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
		},
	}
	for _, rule := range buildRetentionSettingsRules {
		attrs[rule.name] = schema.Int64Attribute{
			Computed:    true,
			Description: fmt.Sprintf("%s, in %s.", rule.what, rule.unit),
		}
		for _, bound := range []string{"min", "max"} {
			attrs[rule.name+"_"+bound] = schema.Int64Attribute{
				Computed:    true,
				Description: fmt.Sprintf("The %simum the organisation's policy allows for `%s`.", bound, rule.name),
			}
		}
	}
	resp.Schema = schema.Schema{
		Description: "Reads the build retention settings of a project and the bounds the organisation's policy puts on them.",
		Attributes:  attrs,
	}
}

func (d *BuildRetentionSettingsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("betterado_build_retention_settings: expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.client = c
}

func (d *BuildRetentionSettingsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_retention_settings Read: provider client not configured")
		return
	}
	var model buildRetentionSettingsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := d.client.BuildClient.GetRetentionSettings(ctx, build.GetRetentionSettingsArgs{
		Project: converter.String(model.ProjectID.ValueString()),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading build retention settings", err.Error())
		return
	}
	if got == nil {
		resp.Diagnostics.AddError("Error reading build retention settings", "the API returned no retention settings")
		return
	}
	model.ID = types.StringValue(model.ProjectID.ValueString())
	buildRetentionSettingsFlatten(got, &model)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
