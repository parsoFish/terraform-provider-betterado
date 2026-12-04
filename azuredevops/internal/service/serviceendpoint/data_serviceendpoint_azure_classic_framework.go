package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource                     = (*ServiceEndpointAzureClassicDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*ServiceEndpointAzureClassicDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*ServiceEndpointAzureClassicDataSource)(nil)
)

// ServiceEndpointAzureClassicDataSource is the terraform-plugin-framework
// implementation of the betterado_serviceendpoint_azure_classic data source.
type ServiceEndpointAzureClassicDataSource struct {
	client *client.AggregatedClient
}

// NewServiceEndpointAzureClassicDataSource is the constructor for the framework provider.
func NewServiceEndpointAzureClassicDataSource() datasource.DataSource {
	return &ServiceEndpointAzureClassicDataSource{}
}

type serviceEndpointAzureClassicDataModel struct {
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointID   types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	Environment         types.String `tfsdk:"environment"`
	URL                 types.String `tfsdk:"url"`
	SubscriptionID      types.String `tfsdk:"subscription_id"`
	SubscriptionName    types.String `tfsdk:"subscription_name"`
	Username            types.String `tfsdk:"username"`
	Authorization       types.Map    `tfsdk:"authorization"`
}

func (d *ServiceEndpointAzureClassicDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_azure_classic"
}

func (d *ServiceEndpointAzureClassicDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dsschema.Schema{
		Description: "Use this data source to access information about an existing Azure Classic Service Connection. The password and the certificate are never returned by the service and are not exposed.",
		Attributes: se27DataAttributes(map[string]dsschema.Attribute{
			"environment":       dsschema.StringAttribute{Computed: true, Description: "The Azure environment of the subscription."},
			"url":               dsschema.StringAttribute{Computed: true, Description: "The management endpoint URL."},
			"subscription_id":   dsschema.StringAttribute{Computed: true, Description: "The ID of the Azure subscription."},
			"subscription_name": dsschema.StringAttribute{Computed: true, Description: "The name of the Azure subscription."},
			"username":          dsschema.StringAttribute{Computed: true, Description: "The user name; empty for a certificate based connection."},
		}),
	}
}

func (d *ServiceEndpointAzureClassicDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return serviceEndpointLookupValidators()
}

func (d *ServiceEndpointAzureClassicDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

func serviceEndpointAzureClassicDataOps() se27DataOps[serviceEndpointAzureClassicDataModel] {
	return se27DataOps[serviceEndpointAzureClassicDataModel]{
		Type: serviceEndpointAzureClassicType,
		// The service does not validate classic credentials on create, and lists an
		// endpoint it could not validate only when asked.
		IncludeFailed: true,
		Lookup: func(m serviceEndpointAzureClassicDataModel) (string, types.String, types.String) {
			return m.ProjectID.ValueString(), m.ServiceEndpointID, m.ServiceEndpointName
		},
		Fill: func(m serviceEndpointAzureClassicDataModel, ep *serviceendpoint.ServiceEndpoint) (serviceEndpointAzureClassicDataModel, error) {
			m.ServiceEndpointID = types.StringValue(ep.Id.String())
			m.ServiceEndpointName = endpointString(ep.Name)
			m.Description = endpointString(ep.Description)
			m.URL = endpointString(ep.Url)
			m.Environment = endpointDataValue(ep, serviceEndpointAzureClassicDataEnv)
			m.SubscriptionID = endpointDataValue(ep, serviceEndpointAzureClassicDataSubID)
			m.SubscriptionName = endpointDataValue(ep, serviceEndpointAzureClassicDataSubName)
			m.Username = endpointAuthParam(ep, serviceEndpointAzureClassicParamUsername)
			m.Authorization = se27AuthMap(se27ResponseScheme(ep))
			return m, nil
		},
	}
}

func (d *ServiceEndpointAzureClassicDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	serviceEndpointAzureClassicDataOps().read(ctx, d.client, req, resp)
}
