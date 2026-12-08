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
	_ datasource.DataSource                     = (*ServiceEndpointGcpTerraformDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*ServiceEndpointGcpTerraformDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*ServiceEndpointGcpTerraformDataSource)(nil)
)

// serviceEndpointGcpTerraformType is the Azure DevOps endpoint type of a GCP Terraform service connection.
const serviceEndpointGcpTerraformType = "GoogleCloudServiceEndpoint"

// NewServiceEndpointGcpTerraformDataSource is the constructor for the framework provider.
func NewServiceEndpointGcpTerraformDataSource() datasource.DataSource {
	return &ServiceEndpointGcpTerraformDataSource{}
}

// ServiceEndpointGcpTerraformDataSource is the terraform-plugin-framework implementation
// of the betterado_serviceendpoint_gcp_terraform data source.
type ServiceEndpointGcpTerraformDataSource struct {
	client *client.AggregatedClient
}

type serviceEndpointGcpTerraformDataModel struct {
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointID   types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	TokenURI            types.String `tfsdk:"token_uri"`
	GcpProjectID        types.String `tfsdk:"gcp_project_id"`
	ClientEmail         types.String `tfsdk:"client_email"`
	Scope               types.String `tfsdk:"scope"`
	Authorization       types.Map    `tfsdk:"authorization"`
}

func (d *ServiceEndpointGcpTerraformDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_gcp_terraform"
}

func (d *ServiceEndpointGcpTerraformDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an existing GCP Terraform Service Connection within Azure DevOps. The private key is never returned by the API and is not exposed.",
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
			"token_uri": schema.StringAttribute{
				Computed:    true,
				Description: "The token uri field in the JSON key file used for creating the JSON Web Token.",
			},
			"gcp_project_id": schema.StringAttribute{
				Computed:    true,
				Description: "GCP project ID.",
			},
			"client_email": schema.StringAttribute{
				Computed:    true,
				Description: "The client email field in the JSON key file used for creating the JSON Web Token.",
			},
			"scope": schema.StringAttribute{
				Computed:    true,
				Description: "Scope provided to the connection.",
			},
			"authorization": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Specifies the authorization scheme.",
			},
		},
	}
}

func (d *ServiceEndpointGcpTerraformDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return serviceEndpointLookupValidators()
}

func (d *ServiceEndpointGcpTerraformDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *ServiceEndpointGcpTerraformDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config serviceEndpointGcpTerraformDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ep, err := lookupServiceEndpointOfType(ctx, d.client, config.ProjectID.ValueString(),
		config.ServiceEndpointID, config.ServiceEndpointName, serviceEndpointGcpTerraformType)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}

	config.ServiceEndpointID = types.StringValue(ep.Id.String())
	config.ServiceEndpointName = endpointString(ep.Name)
	config.Description = endpointString(ep.Description)
	config.TokenURI = endpointAuthParam(ep, "Audience")
	config.GcpProjectID = endpointDataValue(ep, "project")
	config.ClientEmail = endpointAuthParam(ep, "Issuer")
	config.Scope = endpointAuthParam(ep, "Scope")
	config.Authorization = serviceEndpointAuthMap(ctx, ep)

	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
