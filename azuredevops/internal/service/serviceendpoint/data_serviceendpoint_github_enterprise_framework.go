package serviceendpoint

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource                     = (*ServiceEndpointGitHubEnterpriseDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*ServiceEndpointGitHubEnterpriseDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*ServiceEndpointGitHubEnterpriseDataSource)(nil)
)

// NewServiceEndpointGitHubEnterpriseDataSource is the constructor for the framework provider.
func NewServiceEndpointGitHubEnterpriseDataSource() datasource.DataSource {
	return &ServiceEndpointGitHubEnterpriseDataSource{}
}

// ServiceEndpointGitHubEnterpriseDataSource is the terraform-plugin-framework implementation
// of the betterado_serviceendpoint_github_enterprise data source.
type ServiceEndpointGitHubEnterpriseDataSource struct {
	client *client.AggregatedClient
}

type serviceEndpointGitHubEnterpriseDataModel struct {
	ProjectID            types.String `tfsdk:"project_id"`
	ServiceEndpointID    types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointName  types.String `tfsdk:"service_endpoint_name"`
	Description          types.String `tfsdk:"description"`
	URL                  types.String `tfsdk:"url"`
	AcceptUntrustedCerts types.Bool   `tfsdk:"accept_untrusted_certs"`
	OAuthConfigurationID types.String `tfsdk:"oauth_configuration_id"`
	Username             types.String `tfsdk:"username"`
	Authorization        types.Map    `tfsdk:"authorization"`
}

func (d *ServiceEndpointGitHubEnterpriseDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_github_enterprise"
}

func (d *ServiceEndpointGitHubEnterpriseDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an existing GitHub Enterprise Service Connection within Azure DevOps. The personal access token and the password are never returned by the API and are not exposed.",
		Attributes: map[string]schema.Attribute{
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The project ID or project name.",
			},
			"service_endpoint_id": schema.StringAttribute{
				Optional:    true,
				Validators:  []validator.String{validate.UUIDStringOrEmpty()},
				Computed:    true,
				Description: "The service endpoint ID. Exactly one of service_endpoint_id or service_endpoint_name must be set.",
			},
			"service_endpoint_name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The service endpoint name. Exactly one of service_endpoint_id or service_endpoint_name must be set.",
			},
			"description": schema.StringAttribute{
				Computed:    true,
				Description: "The Service Endpoint description.",
			},
			"url": schema.StringAttribute{
				Computed:    true,
				Description: "The GitHub Enterprise server URL.",
			},
			"accept_untrusted_certs": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether untrusted TLS certificates of the server are accepted.",
			},
			"oauth_configuration_id": schema.StringAttribute{
				Computed:    true,
				Description: "The OAuth2 configuration ID, when the connection authenticates with OAuth.",
			},
			"username": schema.StringAttribute{
				Computed:    true,
				Description: "The user name, when the connection authenticates with a username and password.",
			},
			"authorization": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Specifies the authorization scheme.",
			},
		},
	}
}

func (d *ServiceEndpointGitHubEnterpriseDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return serviceEndpointLookupValidators()
}

func (d *ServiceEndpointGitHubEnterpriseDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *ServiceEndpointGitHubEnterpriseDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config serviceEndpointGitHubEnterpriseDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ep, err := lookupServiceEndpointOfType(ctx, d.client, config.ProjectID.ValueString(),
		config.ServiceEndpointID, config.ServiceEndpointName, serviceEndpointGitHubEnterpriseType)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}

	config.ServiceEndpointID = types.StringValue(ep.Id.String())
	config.ServiceEndpointName = endpointString(ep.Name)
	config.Description = endpointString(ep.Description)
	config.URL = endpointString(ep.Url)
	config.AcceptUntrustedCerts = types.BoolValue(strings.EqualFold(endpointDataValue(ep, seGHEAcceptUntrustedCertsKey).ValueString(), "true"))
	config.OAuthConfigurationID = endpointAuthParam(ep, "ConfigurationId")
	config.Username = endpointAuthParam(ep, "username")
	config.Authorization = serviceEndpointAuthMap(ctx, ep)

	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
