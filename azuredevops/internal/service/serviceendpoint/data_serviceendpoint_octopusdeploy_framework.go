package serviceendpoint

import (
	"context"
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
	_ datasource.DataSource                     = (*ServiceEndpointOctopusDeployDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*ServiceEndpointOctopusDeployDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*ServiceEndpointOctopusDeployDataSource)(nil)
)

// serviceEndpointOctopusDeployType is the endpoint type contributed by the
// Octopus Deploy marketplace extension.
const serviceEndpointOctopusDeployType = "OctopusEndpoint"

// NewServiceEndpointOctopusDeployDataSource is the constructor for the framework provider.
func NewServiceEndpointOctopusDeployDataSource() datasource.DataSource {
	return &ServiceEndpointOctopusDeployDataSource{}
}

// ServiceEndpointOctopusDeployDataSource is the terraform-plugin-framework implementation
// of the betterado_serviceendpoint_octopusdeploy data source.
type ServiceEndpointOctopusDeployDataSource struct {
	client *client.AggregatedClient
}

type serviceEndpointOctopusDeployDataModel struct {
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointID   types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	URL                 types.String `tfsdk:"url"`
	IgnoreSSLError      types.Bool   `tfsdk:"ignore_ssl_error"`
	Authorization       types.Map    `tfsdk:"authorization"`
}

func (d *ServiceEndpointOctopusDeployDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_octopusdeploy"
}

func (d *ServiceEndpointOctopusDeployDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an existing Octopus Deploy Service Connection within Azure DevOps. The API key is never returned by the API and is not exposed.",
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
				Description: "The Octopus Deploy server URL.",
			},
			"ignore_ssl_error": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether SSL errors are ignored.",
			},
			"authorization": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Specifies the authorization scheme.",
			},
		},
	}
}

func (d *ServiceEndpointOctopusDeployDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return serviceEndpointLookupValidators()
}

func (d *ServiceEndpointOctopusDeployDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *ServiceEndpointOctopusDeployDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config serviceEndpointOctopusDeployDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ep, err := lookupServiceEndpointOfType(ctx, d.client, config.ProjectID.ValueString(),
		config.ServiceEndpointID, config.ServiceEndpointName, serviceEndpointOctopusDeployType)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}

	ignoreSSL := false
	if raw := endpointDataValue(ep, "ignoreSslErrors").ValueString(); raw != "" {
		parsed, parseErr := strconv.ParseBool(raw)
		if parseErr != nil {
			resp.Diagnostics.AddError("Error reading service endpoint",
				"the ignoreSslErrors value "+strconv.Quote(raw)+" is not a boolean: "+parseErr.Error())
			return
		}
		ignoreSSL = parsed
	}

	config.ServiceEndpointID = types.StringValue(ep.Id.String())
	config.ServiceEndpointName = endpointString(ep.Name)
	config.Description = endpointString(ep.Description)
	config.URL = endpointString(ep.Url)
	config.IgnoreSSLError = types.BoolValue(ignoreSSL)
	config.Authorization = serviceEndpointAuthMap(ctx, ep)

	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
