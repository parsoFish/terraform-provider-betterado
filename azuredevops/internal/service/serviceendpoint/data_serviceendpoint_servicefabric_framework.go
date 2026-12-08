package serviceendpoint

import (
	"context"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource                     = (*ServiceEndpointServiceFabricDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*ServiceEndpointServiceFabricDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*ServiceEndpointServiceFabricDataSource)(nil)
)

// serviceEndpointServiceFabricType is the Azure DevOps endpoint type of a Service Fabric service connection.
const serviceEndpointServiceFabricType = "servicefabric"

// NewServiceEndpointServiceFabricDataSource is the constructor for the framework provider.
func NewServiceEndpointServiceFabricDataSource() datasource.DataSource {
	return &ServiceEndpointServiceFabricDataSource{}
}

// ServiceEndpointServiceFabricDataSource is the terraform-plugin-framework implementation
// of the betterado_serviceendpoint_servicefabric data source.
type ServiceEndpointServiceFabricDataSource struct {
	client *client.AggregatedClient
}

type serviceEndpointServiceFabricDataModel struct {
	ProjectID                   types.String `tfsdk:"project_id"`
	ServiceEndpointID           types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointName         types.String `tfsdk:"service_endpoint_name"`
	Description                 types.String `tfsdk:"description"`
	ClusterEndpoint             types.String `tfsdk:"cluster_endpoint"`
	Authorization               types.Map    `tfsdk:"authorization"`
	ServerCertificateLookup     types.String `tfsdk:"server_certificate_lookup"`
	ServerCertificateThumbprint types.String `tfsdk:"server_certificate_thumbprint"`
	ServerCertificateCommonName types.String `tfsdk:"server_certificate_common_name"`
	Username                    types.String `tfsdk:"username"`
	Unsecured                   types.Bool   `tfsdk:"unsecured"`
	ClusterSPN                  types.String `tfsdk:"cluster_spn"`
}

func (d *ServiceEndpointServiceFabricDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_servicefabric"
}

func (d *ServiceEndpointServiceFabricDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an existing Service Fabric Service Connection within Azure DevOps. Certificates and passwords are never returned by the API and are not exposed.",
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
			"cluster_endpoint": schema.StringAttribute{
				Computed:    true,
				Description: "Client connection endpoint for the cluster.",
			},
			"authorization": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Specifies the authorization scheme (Certificate, UsernamePassword or None).",
			},
			"server_certificate_lookup": schema.StringAttribute{
				Computed:    true,
				Description: "How the cluster's server certificate is looked up (Thumbprint or CommonName); empty for the None scheme.",
			},
			"server_certificate_thumbprint": schema.StringAttribute{
				Computed:    true,
				Description: "The thumbprint(s) of the cluster's certificate(s).",
			},
			"server_certificate_common_name": schema.StringAttribute{
				Computed:    true,
				Description: "The common name(s) of the cluster's certificate(s).",
			},
			"username": schema.StringAttribute{
				Computed:    true,
				Description: "The Azure Active Directory account of the UsernamePassword scheme.",
			},
			"unsecured": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the None scheme skips using windows security for authentication.",
			},
			"cluster_spn": schema.StringAttribute{
				Computed:    true,
				Description: "Fully qualified domain SPN for the gMSA account of the None scheme.",
			},
		},
	}
}

// seServiceFabricParamValue returns an authorization parameter as a string, empty when absent.
func seServiceFabricParamValue(ep *serviceendpoint.ServiceEndpoint, name string) types.String {
	v, _ := seServiceFabricAuthParam(ep, name)
	return types.StringValue(v)
}

func (d *ServiceEndpointServiceFabricDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return serviceEndpointLookupValidators()
}

func (d *ServiceEndpointServiceFabricDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *ServiceEndpointServiceFabricDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config serviceEndpointServiceFabricDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ep, err := lookupServiceEndpointOfType(ctx, d.client, config.ProjectID.ValueString(),
		config.ServiceEndpointID, config.ServiceEndpointName, serviceEndpointServiceFabricType)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}

	config.ServiceEndpointID = types.StringValue(ep.Id.String())
	config.ServiceEndpointName = endpointString(ep.Name)
	config.Description = endpointString(ep.Description)
	config.ClusterEndpoint = endpointString(ep.Url)
	config.Authorization = serviceEndpointAuthMap(ctx, ep)
	config.ServerCertificateLookup = seServiceFabricParamValue(ep, "certLookup")
	config.ServerCertificateThumbprint = seServiceFabricParamValue(ep, "servercertthumbprint")
	config.ServerCertificateCommonName = seServiceFabricParamValue(ep, "servercertcommonname")
	config.Username = seServiceFabricParamValue(ep, "username")
	config.ClusterSPN = seServiceFabricParamValue(ep, "ClusterSpn")
	unsecured, err := strconv.ParseBool(seServiceFabricParamValue(ep, "Unsecured").ValueString())
	if err != nil {
		// absent or malformed: the service connection is not unsecured
		unsecured = false
	}
	config.Unsecured = types.BoolValue(unsecured)

	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
