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
	_ datasource.DataSource                     = (*ServiceEndpointGenericGitDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*ServiceEndpointGenericGitDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*ServiceEndpointGenericGitDataSource)(nil)
)

// serviceEndpointGenericGitType is the Azure DevOps endpoint type of a Generic Git service connection.
const serviceEndpointGenericGitType = "git"

// serviceEndpointGenericGitAccessKey is the endpoint data key holding enable_pipelines_access.
const serviceEndpointGenericGitAccessKey = "accessExternalGitServer"

// NewServiceEndpointGenericGitDataSource is the constructor for the framework provider.
func NewServiceEndpointGenericGitDataSource() datasource.DataSource {
	return &ServiceEndpointGenericGitDataSource{}
}

// ServiceEndpointGenericGitDataSource is the terraform-plugin-framework implementation
// of the betterado_serviceendpoint_generic_git data source.
type ServiceEndpointGenericGitDataSource struct {
	client *client.AggregatedClient
}

type serviceEndpointGenericGitDataModel struct {
	ProjectID             types.String `tfsdk:"project_id"`
	ServiceEndpointID     types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointName   types.String `tfsdk:"service_endpoint_name"`
	Description           types.String `tfsdk:"description"`
	RepositoryURL         types.String `tfsdk:"repository_url"`
	Username              types.String `tfsdk:"username"`
	EnablePipelinesAccess types.Bool   `tfsdk:"enable_pipelines_access"`
	Authorization         types.Map    `tfsdk:"authorization"`
}

func (d *ServiceEndpointGenericGitDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_generic_git"
}

func (d *ServiceEndpointGenericGitDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an existing Generic Git Service Connection within Azure DevOps. The password is never returned by the API and is not exposed.",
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
			"repository_url": schema.StringAttribute{
				Computed:    true,
				Description: "The server URL of the Generic Git service connection.",
			},
			"username": schema.StringAttribute{
				Computed:    true,
				Description: "The username of the Generic Git service connection.",
			},
			"enable_pipelines_access": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether Azure Pipelines may access this git server.",
			},
			"authorization": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Specifies the authorization scheme.",
			},
		},
	}
}

func (d *ServiceEndpointGenericGitDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return serviceEndpointLookupValidators()
}

func (d *ServiceEndpointGenericGitDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *ServiceEndpointGenericGitDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config serviceEndpointGenericGitDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ep, err := lookupServiceEndpointOfType(ctx, d.client, config.ProjectID.ValueString(),
		config.ServiceEndpointID, config.ServiceEndpointName, serviceEndpointGenericGitType)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}

	config.ServiceEndpointID = types.StringValue(ep.Id.String())
	config.ServiceEndpointName = endpointString(ep.Name)
	config.Description = endpointString(ep.Description)
	config.RepositoryURL = endpointString(ep.Url)
	config.Username = endpointAuthParam(ep, "username")
	// An endpoint that never recorded the flag grants access, as the resource's default does.
	access := endpointDataValue(ep, serviceEndpointGenericGitAccessKey).ValueString()
	config.EnablePipelinesAccess = types.BoolValue(access == "" || access == "true" || access == "True" || access == "1")
	config.Authorization = serviceEndpointAuthMap(ctx, ep)

	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
