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
	_ datasource.DataSource                     = (*ServiceEndpointIncomingWebhookDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*ServiceEndpointIncomingWebhookDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*ServiceEndpointIncomingWebhookDataSource)(nil)
)

// serviceEndpointIncomingWebhookType is the Azure DevOps endpoint type of an
// Incoming WebHook service connection.
const serviceEndpointIncomingWebhookType = "incomingwebhook"

// NewServiceEndpointIncomingWebhookDataSource is the constructor for the framework provider.
func NewServiceEndpointIncomingWebhookDataSource() datasource.DataSource {
	return &ServiceEndpointIncomingWebhookDataSource{}
}

// ServiceEndpointIncomingWebhookDataSource is the terraform-plugin-framework implementation
// of the betterado_serviceendpoint_incomingwebhook data source.
type ServiceEndpointIncomingWebhookDataSource struct {
	client *client.AggregatedClient
}

type serviceEndpointIncomingWebhookDataModel struct {
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointID   types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	WebhookName         types.String `tfsdk:"webhook_name"`
	HTTPHeader          types.String `tfsdk:"http_header"`
	Authorization       types.Map    `tfsdk:"authorization"`
}

func (d *ServiceEndpointIncomingWebhookDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_incomingwebhook"
}

func (d *ServiceEndpointIncomingWebhookDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an existing Incoming WebHook Service Connection within Azure DevOps. The secret is never returned by the API and is not exposed.",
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
			"webhook_name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the WebHook.",
			},
			"http_header": schema.StringAttribute{
				Computed:    true,
				Description: "The http header name on which the checksum is sent, empty when none is set.",
			},
			"authorization": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Specifies the authorization scheme.",
			},
		},
	}
}

func (d *ServiceEndpointIncomingWebhookDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return serviceEndpointLookupValidators()
}

func (d *ServiceEndpointIncomingWebhookDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *ServiceEndpointIncomingWebhookDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config serviceEndpointIncomingWebhookDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ep, err := lookupServiceEndpointOfType(ctx, d.client, config.ProjectID.ValueString(),
		config.ServiceEndpointID, config.ServiceEndpointName, serviceEndpointIncomingWebhookType)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}

	config.ServiceEndpointID = types.StringValue(ep.Id.String())
	config.ServiceEndpointName = endpointString(ep.Name)
	config.Description = endpointString(ep.Description)
	config.WebhookName = endpointAuthParam(ep, "webhookname")
	config.HTTPHeader = endpointAuthParam(ep, "header")
	config.Authorization = serviceEndpointAuthMap(ctx, ep)

	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
