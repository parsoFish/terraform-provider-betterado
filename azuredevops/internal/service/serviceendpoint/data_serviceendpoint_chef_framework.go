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
	_ datasource.DataSource                     = (*ServiceEndpointChefDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*ServiceEndpointChefDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*ServiceEndpointChefDataSource)(nil)
)

// NewServiceEndpointChefDataSource is the constructor for the framework provider.
func NewServiceEndpointChefDataSource() datasource.DataSource {
	return &ServiceEndpointChefDataSource{}
}

// ServiceEndpointChefDataSource is the terraform-plugin-framework implementation
// of the betterado_serviceendpoint_chef data source.
type ServiceEndpointChefDataSource struct {
	client *client.AggregatedClient
}

type serviceEndpointChefDataModel struct {
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointID   types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	URL                 types.String `tfsdk:"url"`
	Username            types.String `tfsdk:"username"`
	Authorization       types.Map    `tfsdk:"authorization"`
}

func (d *ServiceEndpointChefDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_chef"
}

func (d *ServiceEndpointChefDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an existing Chef Service Connection within Azure DevOps. The client key is never returned by the service and is not exposed.",
		Attributes: se28DataMerge(se28DataBase(), map[string]schema.Attribute{
			"url": schema.StringAttribute{
				Computed:    true,
				Description: "The URL of the Chef server.",
			},
			"username": schema.StringAttribute{
				Computed:    true,
				Description: "The Chef node name (username).",
			},
		}),
	}
}

func (d *ServiceEndpointChefDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return serviceEndpointLookupValidators()
}

func (d *ServiceEndpointChefDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *ServiceEndpointChefDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config serviceEndpointChefDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ep, err := lookupServiceEndpointOfType(ctx, d.client, config.ProjectID.ValueString(),
		config.ServiceEndpointID, config.ServiceEndpointName, serviceEndpointChefType)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}

	config.ServiceEndpointID = types.StringValue(ep.Id.String())
	config.ServiceEndpointName = endpointString(ep.Name)
	config.Description = endpointString(ep.Description)
	config.URL = endpointString(ep.Url)
	config.Username = endpointAuthParam(ep, "username")
	config.Authorization = serviceEndpointAuthMap(ctx, ep)

	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
