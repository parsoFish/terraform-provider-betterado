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
	_ datasource.DataSource                     = (*ServiceEndpointAppCenterDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*ServiceEndpointAppCenterDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*ServiceEndpointAppCenterDataSource)(nil)
)

// ServiceEndpointAppCenterDataSource is the terraform-plugin-framework
// implementation of the betterado_serviceendpoint_appcenter data source.
type ServiceEndpointAppCenterDataSource struct {
	client *client.AggregatedClient
}

// NewServiceEndpointAppCenterDataSource is the constructor for the framework provider.
func NewServiceEndpointAppCenterDataSource() datasource.DataSource {
	return &ServiceEndpointAppCenterDataSource{}
}

type serviceEndpointAppCenterDataModel struct {
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointID   types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	URL                 types.String `tfsdk:"url"`
	Authorization       types.Map    `tfsdk:"authorization"`
}

func (d *ServiceEndpointAppCenterDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_appcenter"
}

func (d *ServiceEndpointAppCenterDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dsschema.Schema{
		Description: "Use this data source to access information about an existing Visual Studio App Center Service Connection. The API token is never returned by the service and is not exposed.",
		Attributes: se27DataAttributes(map[string]dsschema.Attribute{
			"url": dsschema.StringAttribute{Computed: true, Description: "The App Center API URL."},
		}),
	}
}

func (d *ServiceEndpointAppCenterDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return serviceEndpointLookupValidators()
}

func (d *ServiceEndpointAppCenterDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

func serviceEndpointAppCenterDataOps() se27DataOps[serviceEndpointAppCenterDataModel] {
	return se27DataOps[serviceEndpointAppCenterDataModel]{
		Type: serviceEndpointAppCenterType,
		Lookup: func(m serviceEndpointAppCenterDataModel) (string, types.String, types.String) {
			return m.ProjectID.ValueString(), m.ServiceEndpointID, m.ServiceEndpointName
		},
		Fill: func(m serviceEndpointAppCenterDataModel, ep *serviceendpoint.ServiceEndpoint) (serviceEndpointAppCenterDataModel, error) {
			m.ServiceEndpointID = types.StringValue(ep.Id.String())
			m.ServiceEndpointName = endpointString(ep.Name)
			m.Description = endpointString(ep.Description)
			m.URL = endpointString(ep.Url)
			m.Authorization = se27AuthMap(se27ResponseScheme(ep))
			return m, nil
		},
	}
}

func (d *ServiceEndpointAppCenterDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	serviceEndpointAppCenterDataOps().read(ctx, d.client, req, resp)
}
