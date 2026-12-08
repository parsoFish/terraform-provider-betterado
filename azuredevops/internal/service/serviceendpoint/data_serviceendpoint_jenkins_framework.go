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
	_ datasource.DataSource                     = (*ServiceEndpointJenkinsDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*ServiceEndpointJenkinsDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*ServiceEndpointJenkinsDataSource)(nil)
)

// serviceEndpointJenkinsType is the Azure DevOps endpoint type of a Jenkins
// service connection.
const serviceEndpointJenkinsType = "Jenkins"

// NewServiceEndpointJenkinsDataSource is the constructor for the framework provider.
func NewServiceEndpointJenkinsDataSource() datasource.DataSource {
	return &ServiceEndpointJenkinsDataSource{}
}

// ServiceEndpointJenkinsDataSource is the terraform-plugin-framework implementation
// of the betterado_serviceendpoint_jenkins data source.
type ServiceEndpointJenkinsDataSource struct {
	client *client.AggregatedClient
}

type serviceEndpointJenkinsDataModel struct {
	ProjectID            types.String `tfsdk:"project_id"`
	ServiceEndpointID    types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointName  types.String `tfsdk:"service_endpoint_name"`
	Description          types.String `tfsdk:"description"`
	URL                  types.String `tfsdk:"url"`
	Username             types.String `tfsdk:"username"`
	AcceptUntrustedCerts types.Bool   `tfsdk:"accept_untrusted_certs"`
	Authorization        types.Map    `tfsdk:"authorization"`
}

func (d *ServiceEndpointJenkinsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_jenkins"
}

func (d *ServiceEndpointJenkinsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an existing Jenkins Service Connection within Azure DevOps. The password is never returned by the API and is not exposed.",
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
				Description: "The Jenkins server URL.",
			},
			"username": schema.StringAttribute{
				Computed:    true,
				Description: "The Jenkins user name.",
			},
			"accept_untrusted_certs": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the Jenkins clients accept self-signed SSL server certificates.",
			},
			"authorization": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Specifies the authorization scheme.",
			},
		},
	}
}

func (d *ServiceEndpointJenkinsDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return serviceEndpointLookupValidators()
}

func (d *ServiceEndpointJenkinsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *ServiceEndpointJenkinsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config serviceEndpointJenkinsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ep, err := lookupServiceEndpointOfType(ctx, d.client, config.ProjectID.ValueString(),
		config.ServiceEndpointID, config.ServiceEndpointName, serviceEndpointJenkinsType)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}

	// The service omits AcceptUntrustedCerts when it was never set: the
	// resource's default, false, applies.
	acceptUntrusted := false
	if raw := endpointDataValue(ep, "AcceptUntrustedCerts").ValueString(); raw != "" {
		parsed, parseErr := strconv.ParseBool(raw)
		if parseErr != nil {
			resp.Diagnostics.AddError("Error reading service endpoint",
				"the AcceptUntrustedCerts value "+strconv.Quote(raw)+" returned by the service is not a boolean")
			return
		}
		acceptUntrusted = parsed
	}

	config.ServiceEndpointID = types.StringValue(ep.Id.String())
	config.ServiceEndpointName = endpointString(ep.Name)
	config.Description = endpointString(ep.Description)
	config.URL = endpointString(ep.Url)
	config.Username = endpointAuthParam(ep, "username")
	config.AcceptUntrustedCerts = types.BoolValue(acceptUntrusted)
	config.Authorization = serviceEndpointAuthMap(ctx, ep)

	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
