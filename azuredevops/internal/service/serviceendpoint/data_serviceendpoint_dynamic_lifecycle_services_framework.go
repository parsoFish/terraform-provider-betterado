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
	_ datasource.DataSource                     = (*ServiceEndpointDynamicsLifecycleServicesDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*ServiceEndpointDynamicsLifecycleServicesDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*ServiceEndpointDynamicsLifecycleServicesDataSource)(nil)
)

// serviceEndpointDynamicsLCSType is the endpoint type contributed by the
// Dynamics Lifecycle Services marketplace extension.
const serviceEndpointDynamicsLCSType = "lcsserviceendpoint"

// NewServiceEndpointDynamicsLifecycleServicesDataSource is the constructor for the framework provider.
func NewServiceEndpointDynamicsLifecycleServicesDataSource() datasource.DataSource {
	return &ServiceEndpointDynamicsLifecycleServicesDataSource{}
}

// ServiceEndpointDynamicsLifecycleServicesDataSource is the terraform-plugin-framework
// implementation of the betterado_serviceendpoint_dynamics_lifecycle_services data source.
type ServiceEndpointDynamicsLifecycleServicesDataSource struct {
	client *client.AggregatedClient
}

type serviceEndpointDynamicsLCSDataModel struct {
	ProjectID                    types.String `tfsdk:"project_id"`
	ServiceEndpointID            types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointName          types.String `tfsdk:"service_endpoint_name"`
	Description                  types.String `tfsdk:"description"`
	AuthorizationEndpoint        types.String `tfsdk:"authorization_endpoint"`
	LifecycleServicesAPIEndpoint types.String `tfsdk:"lifecycle_services_api_endpoint"`
	ClientID                     types.String `tfsdk:"client_id"`
	Username                     types.String `tfsdk:"username"`
	Authorization                types.Map    `tfsdk:"authorization"`
}

func (d *ServiceEndpointDynamicsLifecycleServicesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_dynamics_lifecycle_services"
}

func (d *ServiceEndpointDynamicsLifecycleServicesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an existing Microsoft Dynamics Lifecycle Services Service Connection within Azure DevOps. The password is never returned by the API and is not exposed.",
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
			"authorization_endpoint": schema.StringAttribute{
				Computed:    true,
				Description: "The authorization endpoint URL.",
			},
			"lifecycle_services_api_endpoint": schema.StringAttribute{
				Computed:    true,
				Description: "The Lifecycle Services API endpoint URL.",
			},
			"client_id": schema.StringAttribute{
				Computed:    true,
				Description: "The client ID (UUID) for the service principal.",
			},
			"username": schema.StringAttribute{
				Computed:    true,
				Description: "The username used for authentication.",
			},
			"authorization": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Specifies the authorization scheme.",
			},
		},
	}
}

func (d *ServiceEndpointDynamicsLifecycleServicesDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return serviceEndpointLookupValidators()
}

func (d *ServiceEndpointDynamicsLifecycleServicesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *ServiceEndpointDynamicsLifecycleServicesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config serviceEndpointDynamicsLCSDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ep, err := lookupServiceEndpointOfType(ctx, d.client, config.ProjectID.ValueString(),
		config.ServiceEndpointID, config.ServiceEndpointName, serviceEndpointDynamicsLCSType)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}

	config.ServiceEndpointID = types.StringValue(ep.Id.String())
	config.ServiceEndpointName = endpointString(ep.Name)
	config.Description = endpointString(ep.Description)
	config.AuthorizationEndpoint = endpointString(ep.Url)
	config.LifecycleServicesAPIEndpoint = endpointDataValue(ep, "apiurl")
	config.ClientID = endpointAuthParam(ep, "clientid")
	config.Username = endpointAuthParam(ep, "username")
	config.Authorization = serviceEndpointAuthMap(ctx, ep)

	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
