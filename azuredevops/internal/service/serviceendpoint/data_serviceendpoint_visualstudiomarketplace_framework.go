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
	_ datasource.DataSource                     = (*ServiceEndpointVisualStudioMarketplaceDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*ServiceEndpointVisualStudioMarketplaceDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*ServiceEndpointVisualStudioMarketplaceDataSource)(nil)
)

// serviceEndpointVisualStudioMarketplaceType is the endpoint type contributed by the Visual Studio Marketplace publishing extension.
const serviceEndpointVisualStudioMarketplaceType = "TFSMarketplacePublishing"

// NewServiceEndpointVisualStudioMarketplaceDataSource is the constructor for the framework provider.
func NewServiceEndpointVisualStudioMarketplaceDataSource() datasource.DataSource {
	return &ServiceEndpointVisualStudioMarketplaceDataSource{}
}

// ServiceEndpointVisualStudioMarketplaceDataSource is the terraform-plugin-framework implementation
// of the betterado_serviceendpoint_visualstudiomarketplace data source.
type ServiceEndpointVisualStudioMarketplaceDataSource struct {
	client *client.AggregatedClient
}

type serviceEndpointVisualStudioMarketplaceDataModel struct {
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointID   types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	URL                 types.String `tfsdk:"url"`
	Authorization       types.Map    `tfsdk:"authorization"`
}

func (d *ServiceEndpointVisualStudioMarketplaceDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_visualstudiomarketplace"
}

func (d *ServiceEndpointVisualStudioMarketplaceDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an existing Visual Studio Marketplace Service Connection within Azure DevOps. The token and the password are never returned by the API and are not exposed.",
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
				Description: "The Visual Studio Marketplace URL.",
			},
			"authorization": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Specifies the authorization scheme.",
			},
		},
	}
}

func (d *ServiceEndpointVisualStudioMarketplaceDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return serviceEndpointLookupValidators()
}

func (d *ServiceEndpointVisualStudioMarketplaceDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *ServiceEndpointVisualStudioMarketplaceDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config serviceEndpointVisualStudioMarketplaceDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ep, err := lookupServiceEndpointOfType(ctx, d.client, config.ProjectID.ValueString(),
		config.ServiceEndpointID, config.ServiceEndpointName, serviceEndpointVisualStudioMarketplaceType)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}

	config.ServiceEndpointID = types.StringValue(ep.Id.String())
	config.ServiceEndpointName = endpointString(ep.Name)
	config.Description = endpointString(ep.Description)
	config.URL = endpointString(ep.Url)
	config.Authorization = serviceEndpointAuthMap(ctx, ep)

	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
