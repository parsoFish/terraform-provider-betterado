package serviceendpoint

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource                     = (*ServiceEndpointSubversionDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*ServiceEndpointSubversionDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*ServiceEndpointSubversionDataSource)(nil)
)

// NewServiceEndpointSubversionDataSource is the constructor for the framework provider.
func NewServiceEndpointSubversionDataSource() datasource.DataSource {
	return &ServiceEndpointSubversionDataSource{}
}

// ServiceEndpointSubversionDataSource is the terraform-plugin-framework
// implementation of the betterado_serviceendpoint_subversion data source.
type ServiceEndpointSubversionDataSource struct {
	client *client.AggregatedClient
}

type serviceEndpointSubversionDataModel struct {
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointID   types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	URL                 types.String `tfsdk:"url"`
	AcceptUntrustedCert types.Bool   `tfsdk:"accept_untrusted_certs"`
	RealmName           types.String `tfsdk:"realm_name"`
	Username            types.String `tfsdk:"username"`
	Authorization       types.Map    `tfsdk:"authorization"`
}

func (d *ServiceEndpointSubversionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_subversion"
}

func (d *ServiceEndpointSubversionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an existing Subversion Service Connection within Azure DevOps. The password and token are never returned by the API and are not exposed.",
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
				Description: "The Subversion repository URL.",
			},
			"accept_untrusted_certs": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether self-signed SSL server certificates are accepted.",
			},
			"realm_name": schema.StringAttribute{
				Computed:    true,
				Description: "The realm name.",
			},
			"username": schema.StringAttribute{
				Computed:    true,
				Description: "The username used for authentication.",
			},
			"authorization": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Specifies the authorization scheme (`UsernamePassword`).",
			},
		},
	}
}

func (d *ServiceEndpointSubversionDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return serviceEndpointLookupValidators()
}

func (d *ServiceEndpointSubversionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *ServiceEndpointSubversionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config serviceEndpointSubversionDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ep, err := lookupServiceEndpointOfType(ctx, d.client, config.ProjectID.ValueString(),
		config.ServiceEndpointID, config.ServiceEndpointName, serviceEndpointSubversionType)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}

	config.ServiceEndpointID = types.StringValue(ep.Id.String())
	config.ServiceEndpointName = endpointString(ep.Name)
	config.Description = endpointString(ep.Description)
	config.URL = endpointString(ep.Url)
	config.AcceptUntrustedCert = types.BoolValue(strings.EqualFold(endpointDataValue(ep, serviceEndpointSubversionAcceptKey).ValueString(), "true"))
	config.RealmName = endpointDataValue(ep, serviceEndpointSubversionRealmKey)
	config.Username = endpointAuthParam(ep, "username")
	config.Authorization = serviceEndpointAuthMap(ctx, ep)

	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
