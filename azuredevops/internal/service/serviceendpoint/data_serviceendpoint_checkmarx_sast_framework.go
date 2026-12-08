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
	_ datasource.DataSource                     = (*ServiceEndpointCheckMarxSASTDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*ServiceEndpointCheckMarxSASTDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*ServiceEndpointCheckMarxSASTDataSource)(nil)
)

// serviceEndpointCheckMarxSASTType is the endpoint type contributed by the Checkmarx SAST marketplace extension.
const serviceEndpointCheckMarxSASTType = "Checkmarx-Endpoint"

// NewServiceEndpointCheckMarxSASTDataSource is the constructor for the framework provider.
func NewServiceEndpointCheckMarxSASTDataSource() datasource.DataSource {
	return &ServiceEndpointCheckMarxSASTDataSource{}
}

// ServiceEndpointCheckMarxSASTDataSource is the terraform-plugin-framework implementation
// of the betterado_serviceendpoint_checkmarx_sast data source.
type ServiceEndpointCheckMarxSASTDataSource struct {
	client *client.AggregatedClient
}

type serviceEndpointCheckMarxSASTDataModel struct {
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointID   types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	ServerURL           types.String `tfsdk:"server_url"`
	Username            types.String `tfsdk:"username"`
	Team                types.String `tfsdk:"team"`
	Preset              types.String `tfsdk:"preset"`
	Authorization       types.Map    `tfsdk:"authorization"`
}

func (d *ServiceEndpointCheckMarxSASTDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_checkmarx_sast"
}

func (d *ServiceEndpointCheckMarxSASTDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an existing Checkmarx SAST Service Connection within Azure DevOps. The password is never returned by the API and is not exposed.",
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
				Description: "The URL of the Checkmarx SAST server.",
			},
			"username": schema.StringAttribute{
				Computed:    true,
				Description: "The username used for authentication.",
			},
			"team": schema.StringAttribute{
				Computed:    true,
				Description: "The Checkmarx team.",
			},
			"preset": schema.StringAttribute{
				Computed:    true,
				Description: "The Checkmarx preset.",
			},
			"authorization": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Specifies the authorization scheme.",
			},
		},
	}
}

func (d *ServiceEndpointCheckMarxSASTDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return serviceEndpointLookupValidators()
}

func (d *ServiceEndpointCheckMarxSASTDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *ServiceEndpointCheckMarxSASTDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config serviceEndpointCheckMarxSASTDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ep, err := lookupServiceEndpointOfType(ctx, d.client, config.ProjectID.ValueString(),
		config.ServiceEndpointID, config.ServiceEndpointName, serviceEndpointCheckMarxSASTType)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}

	config.ServiceEndpointID = types.StringValue(ep.Id.String())
	config.ServiceEndpointName = endpointString(ep.Name)
	config.Description = endpointString(ep.Description)
	config.ServerURL = endpointString(ep.Url)
	config.Username = endpointAuthParam(ep, "username")
	config.Team = endpointAuthParam(ep, "teams")
	config.Preset = endpointAuthParam(ep, "preset")
	config.Authorization = serviceEndpointAuthMap(ctx, ep)

	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
