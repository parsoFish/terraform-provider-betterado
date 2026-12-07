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
	_ datasource.DataSource                     = (*ServiceEndpointCargoDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*ServiceEndpointCargoDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*ServiceEndpointCargoDataSource)(nil)
)

// ServiceEndpointCargoDataSource is the terraform-plugin-framework
// implementation of the betterado_serviceendpoint_cargo data source.
type ServiceEndpointCargoDataSource struct {
	client *client.AggregatedClient
}

// NewServiceEndpointCargoDataSource is the constructor for the framework provider.
func NewServiceEndpointCargoDataSource() datasource.DataSource {
	return &ServiceEndpointCargoDataSource{}
}

type serviceEndpointCargoDataModel struct {
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointID   types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	URL                 types.String `tfsdk:"url"`
	Username            types.String `tfsdk:"username"`
	Authorization       types.Map    `tfsdk:"authorization"`
}

func (d *ServiceEndpointCargoDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_cargo"
}

func (d *ServiceEndpointCargoDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dsschema.Schema{
		Description: "Use this data source to access information about an existing Cargo Service Connection. The password and the token are never returned by the service and are not exposed.",
		Attributes: se27DataAttributes(map[string]dsschema.Attribute{
			"url":      dsschema.StringAttribute{Computed: true, Description: "The URL of the Cargo registry."},
			"username": dsschema.StringAttribute{Computed: true, Description: "The user name; empty for a token based connection."},
		}),
	}
}

func (d *ServiceEndpointCargoDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return serviceEndpointLookupValidators()
}

func (d *ServiceEndpointCargoDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

func serviceEndpointCargoDataOps() se27DataOps[serviceEndpointCargoDataModel] {
	return se27DataOps[serviceEndpointCargoDataModel]{
		Type: serviceEndpointCargoType,
		Lookup: func(m serviceEndpointCargoDataModel) (string, types.String, types.String) {
			return m.ProjectID.ValueString(), m.ServiceEndpointID, m.ServiceEndpointName
		},
		Fill: func(m serviceEndpointCargoDataModel, ep *serviceendpoint.ServiceEndpoint) (serviceEndpointCargoDataModel, error) {
			m.ServiceEndpointID = types.StringValue(ep.Id.String())
			m.ServiceEndpointName = endpointString(ep.Name)
			m.Description = endpointString(ep.Description)
			m.URL = endpointString(ep.Url)
			m.Username = endpointAuthParam(ep, "username")
			m.Authorization = se27AuthMap(se27ResponseScheme(ep))
			return m, nil
		},
	}
}

func (d *ServiceEndpointCargoDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	serviceEndpointCargoDataOps().read(ctx, d.client, req, resp)
}
