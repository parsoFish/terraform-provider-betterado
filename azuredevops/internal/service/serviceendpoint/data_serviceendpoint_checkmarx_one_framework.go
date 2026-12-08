package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource                     = (*ServiceEndpointCheckMarxOneDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*ServiceEndpointCheckMarxOneDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*ServiceEndpointCheckMarxOneDataSource)(nil)
)

// serviceEndpointCheckMarxOneType is the endpoint type contributed by the Checkmarx One marketplace extension.
const serviceEndpointCheckMarxOneType = "CheckmarxASTService"

// NewServiceEndpointCheckMarxOneDataSource is the constructor for the framework provider.
func NewServiceEndpointCheckMarxOneDataSource() datasource.DataSource {
	return &ServiceEndpointCheckMarxOneDataSource{}
}

// ServiceEndpointCheckMarxOneDataSource is the terraform-plugin-framework implementation
// of the betterado_serviceendpoint_checkmarx_one data source.
type ServiceEndpointCheckMarxOneDataSource struct {
	client *client.AggregatedClient
}

type serviceEndpointCheckMarxOneDataModel struct {
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointID   types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	ServerURL           types.String `tfsdk:"server_url"`
	ClientID            types.String `tfsdk:"client_id"`
	AuthorizationURL    types.String `tfsdk:"authorization_url"`
	Authorization       types.Map    `tfsdk:"authorization"`
}

func (d *ServiceEndpointCheckMarxOneDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_checkmarx_one"
}

func (d *ServiceEndpointCheckMarxOneDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an existing Checkmarx One Service Connection within Azure DevOps. The API key and the client secret are never returned by the API and are not exposed.",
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
			"server_url": schema.StringAttribute{
				Computed:    true,
				Description: "The URL of the Checkmarx One server.",
			},
			"client_id": schema.StringAttribute{
				Computed:    true,
				Description: "The OAuth client ID. Empty for a connection that authenticates with an API key.",
			},
			"authorization_url": schema.StringAttribute{
				Computed:    true,
				Description: "The OAuth authorization URL. Empty for a connection that authenticates with an API key.",
			},
			"authorization": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Specifies the authorization scheme.",
			},
		},
	}
}

func (d *ServiceEndpointCheckMarxOneDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return serviceEndpointLookupValidators()
}

func (d *ServiceEndpointCheckMarxOneDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *ServiceEndpointCheckMarxOneDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config serviceEndpointCheckMarxOneDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ep, err := lookupServiceEndpointOfType(ctx, d.client, config.ProjectID.ValueString(),
		config.ServiceEndpointID, config.ServiceEndpointName, serviceEndpointCheckMarxOneType)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}

	config.ServiceEndpointID = types.StringValue(ep.Id.String())
	config.ServiceEndpointName = endpointString(ep.Name)
	config.Description = endpointString(ep.Description)
	config.ServerURL = endpointString(ep.Url)
	config.ClientID = endpointAuthParam(ep, "username")
	config.AuthorizationURL = endpointAuthParam(ep, "authURL")
	config.Authorization = serviceEndpointAuthMap(ctx, ep)

	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
