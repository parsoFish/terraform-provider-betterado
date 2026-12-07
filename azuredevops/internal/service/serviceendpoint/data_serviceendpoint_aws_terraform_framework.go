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
	_ datasource.DataSource                     = (*ServiceEndpointAwsTerraformDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*ServiceEndpointAwsTerraformDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*ServiceEndpointAwsTerraformDataSource)(nil)
)

// ServiceEndpointAwsTerraformDataSource is the terraform-plugin-framework
// implementation of the betterado_serviceendpoint_aws_terraform data source.
type ServiceEndpointAwsTerraformDataSource struct {
	client *client.AggregatedClient
}

// NewServiceEndpointAwsTerraformDataSource is the constructor for the framework provider.
func NewServiceEndpointAwsTerraformDataSource() datasource.DataSource {
	return &ServiceEndpointAwsTerraformDataSource{}
}

type serviceEndpointAwsTerraformDataModel struct {
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointID   types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	URL                 types.String `tfsdk:"url"`
	AccessKeyID         types.String `tfsdk:"access_key_id"`
	Region              types.String `tfsdk:"region"`
	Authorization       types.Map    `tfsdk:"authorization"`
}

func (d *ServiceEndpointAwsTerraformDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_aws_terraform"
}

func (d *ServiceEndpointAwsTerraformDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dsschema.Schema{
		Description: "Use this data source to access information about an existing AWS for Terraform Service Connection. The secret access key is never returned by the service and is not exposed.",
		Attributes: se27DataAttributes(map[string]dsschema.Attribute{
			"url":           dsschema.StringAttribute{Computed: true, Description: "The URL of the endpoint."},
			"access_key_id": dsschema.StringAttribute{Computed: true, Description: "The AWS access key ID."},
			"region":        dsschema.StringAttribute{Computed: true, Description: "The AWS region used for signing requests."},
		}),
	}
}

func (d *ServiceEndpointAwsTerraformDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return serviceEndpointLookupValidators()
}

func (d *ServiceEndpointAwsTerraformDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

func serviceEndpointAwsTerraformDataOps() se27DataOps[serviceEndpointAwsTerraformDataModel] {
	return se27DataOps[serviceEndpointAwsTerraformDataModel]{
		Type: serviceEndpointAwsTerraformType,
		Lookup: func(m serviceEndpointAwsTerraformDataModel) (string, types.String, types.String) {
			return m.ProjectID.ValueString(), m.ServiceEndpointID, m.ServiceEndpointName
		},
		Fill: func(m serviceEndpointAwsTerraformDataModel, ep *serviceendpoint.ServiceEndpoint) (serviceEndpointAwsTerraformDataModel, error) {
			m.ServiceEndpointID = types.StringValue(ep.Id.String())
			m.ServiceEndpointName = endpointString(ep.Name)
			m.Description = endpointString(ep.Description)
			m.URL = endpointString(ep.Url)
			m.AccessKeyID = endpointAuthParam(ep, "username")
			m.Region = endpointAuthParam(ep, "region")
			m.Authorization = se27AuthMap(se27ResponseScheme(ep))
			return m, nil
		},
	}
}

func (d *ServiceEndpointAwsTerraformDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	serviceEndpointAwsTerraformDataOps().read(ctx, d.client, req, resp)
}
