package release

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource              = &releaseOrgPipelineSettingsDataSource{}
	_ datasource.DataSourceWithConfigure = &releaseOrgPipelineSettingsDataSource{}
)

// releaseOrgPipelineSettingsDataSource is the terraform-plugin-framework data source
// for betterado_release_organization_pipeline_settings.
type releaseOrgPipelineSettingsDataSource struct {
	client *client.AggregatedClient
}

// NewReleaseOrganizationPipelineSettingsDataSource returns a new data source.
func NewReleaseOrganizationPipelineSettingsDataSource() datasource.DataSource {
	return &releaseOrgPipelineSettingsDataSource{}
}

func (d *releaseOrgPipelineSettingsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_organization_pipeline_settings"
}

func (d *releaseOrgPipelineSettingsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the release pipeline settings of the Azure DevOps organization.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The id of the settings: always `" + releaseOrgPipelineSettingsID + "`.",
			},
			"org_enforce_job_auth_scope": schema.BoolAttribute{
				Computed: true,
				Description: "Whether the scope of access of all release pipelines in the organization is reduced to the " +
					"current project.",
			},
			"has_manage_pipeline_policies_permission": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the caller may manage the pipeline policies of the organization.",
			},
		},
	}
}

func (d *releaseOrgPipelineSettingsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *releaseOrgPipelineSettingsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_organization_pipeline_settings data source Read: provider client not configured")
		return
	}
	got, err := d.client.ReleaseOrgSettingsClient.GetOrgPipelineReleaseSettings(ctx)
	if err != nil {
		resp.Diagnostics.AddError("reading organization release pipeline settings", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, releaseOrgPipelineSettingsFlatten(got))...)
}
