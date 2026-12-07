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
	_ datasource.DataSource                     = (*ServiceEndpointAzureDevOpsDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*ServiceEndpointAzureDevOpsDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*ServiceEndpointAzureDevOpsDataSource)(nil)
)

// serviceEndpointAzureDevOpsType is the endpoint type created by betterado_serviceendpoint_azuredevops.
const serviceEndpointAzureDevOpsType = "AZDOAPI"

// NewServiceEndpointAzureDevOpsDataSource is the constructor for the framework provider.
func NewServiceEndpointAzureDevOpsDataSource() datasource.DataSource {
	return &ServiceEndpointAzureDevOpsDataSource{}
}

// ServiceEndpointAzureDevOpsDataSource is the terraform-plugin-framework implementation
// of the betterado_serviceendpoint_azuredevops data source.
type ServiceEndpointAzureDevOpsDataSource struct {
	client *client.AggregatedClient
}

type serviceEndpointAzureDevOpsDataModel struct {
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointID   types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	OrgURL              types.String `tfsdk:"org_url"`
	ReleaseAPIURL       types.String `tfsdk:"release_api_url"`
	Authorization       types.Map    `tfsdk:"authorization"`
}

func (d *ServiceEndpointAzureDevOpsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_azuredevops"
}

func (d *ServiceEndpointAzureDevOpsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description:        "Use this data source to access information about an existing Azure DevOps Service Connection within Azure DevOps. The personal access token is never returned by the API and is not exposed.",
		DeprecationMessage: "This data source reads the type the deprecated betterado_serviceendpoint_azuredevops resource creates; the resource is a duplicate of betterado_serviceendpoint_runpipeline and will be removed in the future.",
		Attributes: map[string]schema.Attribute{
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The project ID or project name.",
			},
			"service_endpoint_id": schema.StringAttribute{
				Optional:    true,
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
			"org_url": schema.StringAttribute{
				Computed:    true,
				Description: "The Organization Url.",
			},
			"release_api_url": schema.StringAttribute{
				Computed:    true,
				Description: "The Release API Url.",
			},
			"authorization": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Specifies the authorization scheme.",
			},
		},
	}
}

func (d *ServiceEndpointAzureDevOpsDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return serviceEndpointLookupValidators()
}

func (d *ServiceEndpointAzureDevOpsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *ServiceEndpointAzureDevOpsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config serviceEndpointAzureDevOpsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ep, err := lookupServiceEndpointOfType(ctx, d.client, config.ProjectID.ValueString(),
		config.ServiceEndpointID, config.ServiceEndpointName, serviceEndpointAzureDevOpsType)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}

	config.ServiceEndpointID = types.StringValue(ep.Id.String())
	config.ServiceEndpointName = endpointString(ep.Name)
	config.Description = endpointString(ep.Description)
	config.OrgURL = endpointString(ep.Url)
	config.ReleaseAPIURL = endpointDataValue(ep, "releaseUrl")
	config.Authorization = serviceEndpointAuthMap(ctx, ep)

	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
