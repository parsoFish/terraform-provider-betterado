package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource                     = (*ServiceEndpointGitHubEnterpriseCloudDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*ServiceEndpointGitHubEnterpriseCloudDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*ServiceEndpointGitHubEnterpriseCloudDataSource)(nil)
)

// NewServiceEndpointGitHubEnterpriseCloudDataSource is the constructor for the framework provider.
func NewServiceEndpointGitHubEnterpriseCloudDataSource() datasource.DataSource {
	return &ServiceEndpointGitHubEnterpriseCloudDataSource{}
}

// ServiceEndpointGitHubEnterpriseCloudDataSource is the terraform-plugin-framework implementation
// of the betterado_serviceendpoint_github_enterprise_cloud data source.
type ServiceEndpointGitHubEnterpriseCloudDataSource struct {
	client *client.AggregatedClient
}

type serviceEndpointGitHubEnterpriseCloudDataModel struct {
	ProjectID            types.String `tfsdk:"project_id"`
	ServiceEndpointID    types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointName  types.String `tfsdk:"service_endpoint_name"`
	Description          types.String `tfsdk:"description"`
	URL                  types.String `tfsdk:"url"`
	InstallationName     types.String `tfsdk:"installation_name"`
	OAuthConfigurationID types.String `tfsdk:"oauth_configuration_id"`
	Authorization        types.Map    `tfsdk:"authorization"`
}

func (d *ServiceEndpointGitHubEnterpriseCloudDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_github_enterprise_cloud"
}

func (d *ServiceEndpointGitHubEnterpriseCloudDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an existing GitHub Enterprise Cloud with data residency Service Connection within Azure DevOps.",
		Attributes: se28DataMerge(se28DataBase(), map[string]schema.Attribute{
			"url": schema.StringAttribute{
				Computed:    true,
				Description: "The URL of the GitHub Enterprise Cloud tenant.",
			},
			"installation_name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the GitHub organisation that has the Azure Pipelines GitHub App installed; empty for an OAuth endpoint.",
			},
			"oauth_configuration_id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the OAuth configuration; empty when the endpoint authorizes only through the app.",
			},
		}),
	}
}

func (d *ServiceEndpointGitHubEnterpriseCloudDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return serviceEndpointLookupValidators()
}

func (d *ServiceEndpointGitHubEnterpriseCloudDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *ServiceEndpointGitHubEnterpriseCloudDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config serviceEndpointGitHubEnterpriseCloudDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ep, err := lookupServiceEndpointOfType(ctx, d.client, config.ProjectID.ValueString(),
		config.ServiceEndpointID, config.ServiceEndpointName, serviceEndpointGitHubEnterpriseCloudType)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}

	config.ServiceEndpointID = types.StringValue(ep.Id.String())
	config.ServiceEndpointName = endpointString(ep.Name)
	config.Description = endpointString(ep.Description)
	config.URL = endpointString(ep.Url)
	config.InstallationName = endpointAuthParam(ep, "installationName")
	config.OAuthConfigurationID = endpointAuthParam(ep, "ConfigurationId")
	config.Authorization = serviceEndpointAuthMap(ctx, ep)

	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
