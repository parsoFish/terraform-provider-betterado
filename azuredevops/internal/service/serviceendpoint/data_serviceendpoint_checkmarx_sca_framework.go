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
	_ datasource.DataSource                     = (*ServiceEndpointCheckMarxSCADataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*ServiceEndpointCheckMarxSCADataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*ServiceEndpointCheckMarxSCADataSource)(nil)
)

// serviceEndpointCheckMarxSCAType is the endpoint type contributed by the
// Checkmarx SCA marketplace extension.
const serviceEndpointCheckMarxSCAType = "SCA-Endpoint"

// NewServiceEndpointCheckMarxSCADataSource is the constructor for the framework provider.
func NewServiceEndpointCheckMarxSCADataSource() datasource.DataSource {
	return &ServiceEndpointCheckMarxSCADataSource{}
}

// ServiceEndpointCheckMarxSCADataSource is the terraform-plugin-framework implementation
// of the betterado_serviceendpoint_checkmarx_sca data source.
type ServiceEndpointCheckMarxSCADataSource struct {
	client *client.AggregatedClient
}

type serviceEndpointCheckMarxSCADataModel struct {
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointID   types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	ServerURL           types.String `tfsdk:"server_url"`
	AccessControlURL    types.String `tfsdk:"access_control_url"`
	WebAppURL           types.String `tfsdk:"web_app_url"`
	Account             types.String `tfsdk:"account"`
	Username            types.String `tfsdk:"username"`
	Team                types.String `tfsdk:"team"`
	Authorization       types.Map    `tfsdk:"authorization"`
}

func (d *ServiceEndpointCheckMarxSCADataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_checkmarx_sca"
}

func (d *ServiceEndpointCheckMarxSCADataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an existing Checkmarx SCA Service Connection within Azure DevOps. The password is never returned by the API and is not exposed.",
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
				Description: "The URL of the Checkmarx SCA server.",
			},
			"access_control_url": schema.StringAttribute{
				Computed:    true,
				Description: "The access control URL for Checkmarx SCA.",
			},
			"web_app_url": schema.StringAttribute{
				Computed:    true,
				Description: "The web application URL for Checkmarx SCA.",
			},
			"account": schema.StringAttribute{
				Computed:    true,
				Description: "The Checkmarx SCA account (tenant).",
			},
			"username": schema.StringAttribute{
				Computed:    true,
				Description: "The username used for authentication.",
			},
			"team": schema.StringAttribute{
				Computed:    true,
				Description: "The Checkmarx SCA team.",
			},
			"authorization": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Specifies the authorization scheme.",
			},
		},
	}
}

func (d *ServiceEndpointCheckMarxSCADataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return serviceEndpointLookupValidators()
}

func (d *ServiceEndpointCheckMarxSCADataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *ServiceEndpointCheckMarxSCADataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config serviceEndpointCheckMarxSCADataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ep, err := lookupServiceEndpointOfType(ctx, d.client, config.ProjectID.ValueString(),
		config.ServiceEndpointID, config.ServiceEndpointName, serviceEndpointCheckMarxSCAType)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}

	config.ServiceEndpointID = types.StringValue(ep.Id.String())
	config.ServiceEndpointName = endpointString(ep.Name)
	config.Description = endpointString(ep.Description)
	config.ServerURL = endpointString(ep.Url)
	config.AccessControlURL = endpointDataValue(ep, "dependencyAccessControlURL")
	config.WebAppURL = endpointDataValue(ep, "dependencyWebAppURL")
	config.Account = endpointDataValue(ep, "dependencyTenant")
	config.Team = endpointDataValue(ep, "teams")
	config.Username = endpointAuthParam(ep, "username")
	config.Authorization = serviceEndpointAuthMap(ctx, ep)

	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
