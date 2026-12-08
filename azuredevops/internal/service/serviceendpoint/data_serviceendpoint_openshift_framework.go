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
	_ datasource.DataSource                     = (*ServiceEndpointOpenshiftDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*ServiceEndpointOpenshiftDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*ServiceEndpointOpenshiftDataSource)(nil)
)

// serviceEndpointOpenshiftType is the endpoint type contributed by the OpenShift
// marketplace extension.
const serviceEndpointOpenshiftType = "openshift"

// NewServiceEndpointOpenshiftDataSource is the constructor for the framework provider.
func NewServiceEndpointOpenshiftDataSource() datasource.DataSource {
	return &ServiceEndpointOpenshiftDataSource{}
}

// ServiceEndpointOpenshiftDataSource is the terraform-plugin-framework implementation
// of the betterado_serviceendpoint_openshift data source.
type ServiceEndpointOpenshiftDataSource struct {
	client *client.AggregatedClient
}

type serviceEndpointOpenshiftDataModel struct {
	ProjectID                types.String `tfsdk:"project_id"`
	ServiceEndpointID        types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointName      types.String `tfsdk:"service_endpoint_name"`
	Description              types.String `tfsdk:"description"`
	ServerURL                types.String `tfsdk:"server_url"`
	AcceptUntrustedCerts     types.Bool   `tfsdk:"accept_untrusted_certs"`
	CertificateAuthorityFile types.String `tfsdk:"certificate_authority_file"`
	Username                 types.String `tfsdk:"username"`
	Authorization            types.Map    `tfsdk:"authorization"`
}

func (d *ServiceEndpointOpenshiftDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_openshift"
}

func (d *ServiceEndpointOpenshiftDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an existing OpenShift Service Connection within Azure DevOps. The password, token and kubeconfig are never returned by the API and are not exposed.",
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
				Description: "The OpenShift server URL.",
			},
			"accept_untrusted_certs": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether untrusted certificates are accepted.",
			},
			"certificate_authority_file": schema.StringAttribute{
				Computed:    true,
				Description: "The certificate authority file path.",
			},
			"username": schema.StringAttribute{
				Computed:    true,
				Description: "The username of a basic authentication endpoint; empty for other authorization schemes.",
			},
			"authorization": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Specifies the authorization scheme.",
			},
		},
	}
}

func (d *ServiceEndpointOpenshiftDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return serviceEndpointLookupValidators()
}

func (d *ServiceEndpointOpenshiftDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *ServiceEndpointOpenshiftDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config serviceEndpointOpenshiftDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ep, err := lookupServiceEndpointOfType(ctx, d.client, config.ProjectID.ValueString(),
		config.ServiceEndpointID, config.ServiceEndpointName, serviceEndpointOpenshiftType)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}

	config.ServiceEndpointID = types.StringValue(ep.Id.String())
	config.ServiceEndpointName = endpointString(ep.Name)
	config.Description = endpointString(ep.Description)
	config.ServerURL = endpointString(ep.Url)
	untrusted := false
	if raw := endpointAuthParam(ep, "acceptUntrustedCerts").ValueString(); raw != "" {
		parsed, parseErr := strconv.ParseBool(raw)
		if parseErr != nil {
			resp.Diagnostics.AddError("Error reading service endpoint",
				fmt.Sprintf("service endpoint %s returned the unexpected acceptUntrustedCerts value %q: %s", ep.Id, raw, parseErr))
			return
		}
		untrusted = parsed
	}
	config.AcceptUntrustedCerts = types.BoolValue(untrusted)
	config.CertificateAuthorityFile = endpointAuthParam(ep, "certificateAuthorityFile")
	config.Username = endpointAuthParam(ep, "username")
	config.Authorization = serviceEndpointAuthMap(ctx, ep)

	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
