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
	_ datasource.DataSource                     = (*ServiceEndpointAwsDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*ServiceEndpointAwsDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*ServiceEndpointAwsDataSource)(nil)
)

// serviceEndpointAwsType is the endpoint type contributed by the AWS Toolkit
// for Azure DevOps extension, as the service lists it.
const serviceEndpointAwsType = "AWS"

// NewServiceEndpointAwsDataSource is the constructor for the framework provider.
func NewServiceEndpointAwsDataSource() datasource.DataSource {
	return &ServiceEndpointAwsDataSource{}
}

// ServiceEndpointAwsDataSource is the terraform-plugin-framework implementation
// of the betterado_serviceendpoint_aws data source.
type ServiceEndpointAwsDataSource struct {
	client *client.AggregatedClient
}

type serviceEndpointAwsDataModel struct {
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointID   types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	AccessKeyID         types.String `tfsdk:"access_key_id"`
	RoleToAssume        types.String `tfsdk:"role_to_assume"`
	RoleSessionName     types.String `tfsdk:"role_session_name"`
	ExternalID          types.String `tfsdk:"external_id"`
	UseOIDC             types.Bool   `tfsdk:"use_oidc"`
	Authorization       types.Map    `tfsdk:"authorization"`
}

func (d *ServiceEndpointAwsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_aws"
}

func (d *ServiceEndpointAwsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an existing AWS Service Connection within Azure DevOps. The secret access key and session token are never returned by the API and are not exposed.",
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
			"access_key_id": schema.StringAttribute{
				Computed:    true,
				Description: "The AWS access key ID for signing programmatic requests.",
			},
			"role_to_assume": schema.StringAttribute{
				Computed:    true,
				Description: "The Amazon Resource Name (ARN) of the role to assume.",
			},
			"role_session_name": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier for the assumed role session.",
			},
			"external_id": schema.StringAttribute{
				Computed:    true,
				Description: "A unique identifier that is used by third parties when assuming roles in their customers' accounts.",
			},
			"use_oidc": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether credentials are obtained with an OIDC token from Azure DevOps.",
			},
			"authorization": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Specifies the authorization scheme.",
			},
		},
	}
}

func (d *ServiceEndpointAwsDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return serviceEndpointLookupValidators()
}

func (d *ServiceEndpointAwsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *ServiceEndpointAwsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config serviceEndpointAwsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ep, err := lookupServiceEndpointOfType(ctx, d.client, config.ProjectID.ValueString(),
		config.ServiceEndpointID, config.ServiceEndpointName, serviceEndpointAwsType)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}

	config.ServiceEndpointID = types.StringValue(ep.Id.String())
	config.ServiceEndpointName = endpointString(ep.Name)
	config.Description = endpointString(ep.Description)
	config.AccessKeyID = endpointAuthParam(ep, "username")
	config.RoleToAssume = endpointAuthParam(ep, "assumeRoleArn")
	config.RoleSessionName = endpointAuthParam(ep, "roleSessionName")
	config.ExternalID = endpointAuthParam(ep, "externalId")
	// useOIDC is a boolean the service stores as a string; absent or unparsable means false.
	useOIDC, parseErr := strconv.ParseBool(endpointAuthParam(ep, "useOIDC").ValueString())
	config.UseOIDC = types.BoolValue(parseErr == nil && useOIDC)
	config.Authorization = serviceEndpointAuthMap(ctx, ep)

	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
