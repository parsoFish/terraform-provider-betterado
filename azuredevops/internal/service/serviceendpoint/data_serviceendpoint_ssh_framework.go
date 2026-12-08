package serviceendpoint

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource                     = (*ServiceEndpointSSHDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*ServiceEndpointSSHDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*ServiceEndpointSSHDataSource)(nil)
)

// serviceEndpointSSHType is the built-in SSH service endpoint type.
const serviceEndpointSSHType = "ssh"

// NewServiceEndpointSSHDataSource is the constructor for the framework provider.
func NewServiceEndpointSSHDataSource() datasource.DataSource {
	return &ServiceEndpointSSHDataSource{}
}

// ServiceEndpointSSHDataSource is the terraform-plugin-framework implementation
// of the betterado_serviceendpoint_ssh data source.
type ServiceEndpointSSHDataSource struct {
	client *client.AggregatedClient
}

type serviceEndpointSSHDataModel struct {
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointID   types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	Host                types.String `tfsdk:"host"`
	Port                types.Int64  `tfsdk:"port"`
	Username            types.String `tfsdk:"username"`
	Authorization       types.Map    `tfsdk:"authorization"`
}

func (d *ServiceEndpointSSHDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_ssh"
}

func (d *ServiceEndpointSSHDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an existing SSH Service Connection within Azure DevOps. The password and private key are never returned by the API and are not exposed.",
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
			"host": schema.StringAttribute{
				Computed:    true,
				Description: "The SSH host.",
			},
			"port": schema.Int64Attribute{
				Computed:    true,
				Description: "The SSH port.",
			},
			"username": schema.StringAttribute{
				Computed:    true,
				Description: "The SSH username.",
			},
			"authorization": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Specifies the authorization scheme.",
			},
		},
	}
}

func (d *ServiceEndpointSSHDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return serviceEndpointLookupValidators()
}

func (d *ServiceEndpointSSHDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *ServiceEndpointSSHDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config serviceEndpointSSHDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ep, err := lookupServiceEndpointOfType(ctx, d.client, config.ProjectID.ValueString(),
		config.ServiceEndpointID, config.ServiceEndpointName, serviceEndpointSSHType)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}

	config.ServiceEndpointID = types.StringValue(ep.Id.String())
	config.ServiceEndpointName = endpointString(ep.Name)
	config.Description = endpointString(ep.Description)
	config.Host = endpointDataValue(ep, "Host")
	config.Username = endpointAuthParam(ep, "username")
	config.Authorization = serviceEndpointAuthMap(ctx, ep)

	config.Port = types.Int64Null()
	if raw := endpointDataValue(ep, "Port").ValueString(); raw != "" {
		port, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			resp.Diagnostics.AddError("Error reading service endpoint",
				fmt.Sprintf("service endpoint %s has a port %q that is not a number: %v", ep.Id, raw, err))
			return
		}
		config.Port = types.Int64Value(port)
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
