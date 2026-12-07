package orgsettingsreads

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*EntraAppInfoDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*EntraAppInfoDataSource)(nil)
)

// NewEntraAppInfoDataSource is the constructor for the framework provider.
func NewEntraAppInfoDataSource() datasource.DataSource {
	return &EntraAppInfoDataSource{}
}

// EntraAppInfoDataSource is the terraform-plugin-framework implementation of
// the betterado_entra_app_info data source: what the service says about the
// Microsoft Entra application used for delegated authorization.
type EntraAppInfoDataSource struct {
	client *client.AggregatedClient
}

type orgSettingsReadsEntraAppInfoModel struct {
	ID         types.String `tfsdk:"id"`
	InfoJSON   types.String `tfsdk:"info_json"`
	Properties types.Map    `tfsdk:"properties"`
}

func (d *EntraAppInfoDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_entra_app_info"
}

func (d *EntraAppInfoDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to read what Azure DevOps says about the Microsoft Entra application used for delegated authorization. The route is served only by Azure DevOps Services at API version 7.2 and only for an organisation connected to a Microsoft Entra tenant; for any other organisation the read fails with the service's answer.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The organisation URL the information was read from.",
			},
			"info_json": schema.StringAttribute{
				Computed:    true,
				Description: "The answer of the service as JSON.",
			},
			"properties": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The members of the answer that are a string, a number or a boolean, as text; nested members are only in `info_json`.",
			},
		},
	}
}

func (d *EntraAppInfoDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = orgSettingsReadsConfigure(req, resp)
}

func (d *EntraAppInfoDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.OrgSettingsReadsClient == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}

	info, err := d.client.OrgSettingsReadsClient.GetEntraAppInfo(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error reading the Entra app info", err.Error())
		return
	}
	if info == nil {
		resp.Diagnostics.AddError("No Entra app info", "The service answered without any Entra app info for the organisation.")
		return
	}

	properties, diags := types.MapValueFrom(ctx, types.StringType, info.Properties)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state := orgSettingsReadsEntraAppInfoModel{
		ID:         types.StringValue(d.client.OrganizationURL),
		InfoJSON:   types.StringValue(info.JSON),
		Properties: properties,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
