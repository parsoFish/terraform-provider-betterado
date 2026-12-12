package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// serviceEndpointIncomingWebhookType is the Azure DevOps endpoint type of an
// Incoming WebHook service connection.
const serviceEndpointIncomingWebhookType = "incomingwebhook"

// NewServiceEndpointIncomingWebhookResource returns the betterado_serviceendpoint_incomingwebhook resource.
func NewServiceEndpointIncomingWebhookResource() resource.Resource {
	return newEndpointResource(serviceEndpointIncomingWebhookSpec())
}

// NewServiceEndpointIncomingWebhookDataSource returns the betterado_serviceendpoint_incomingwebhook data source.
func NewServiceEndpointIncomingWebhookDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointIncomingWebhookSpec())
}

func serviceEndpointIncomingWebhookSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "incomingwebhook",
		EndpointType:    serviceEndpointIncomingWebhookType,
		Description:     "Manages an Incoming WebHook Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing Incoming WebHook Service Connection within Azure DevOps. The secret is never returned by the API and is not exposed.",
		Attributes: map[string]rschema.Attribute{
			"webhook_name": rschema.StringAttribute{
				Required:    true,
				Description: "The name of the WebHook.",
			},
			"secret": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Sensitive:   true,
				Default:     stringdefault.StaticString(""),
				Description: "Optional secret for the webhook. WebHook service will use this secret to calculate the payload checksum.",
			},
			"http_header": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "Optional http header name on which checksum will be sent.",
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"webhook_name": dschema.StringAttribute{
				Computed:    true,
				Description: "The name of the WebHook.",
			},
			"http_header": dschema.StringAttribute{
				Computed:    true,
				Description: "The http header name on which the checksum is sent, empty when none is set.",
			},
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			return endpointWire{
				Scheme: "None",
				Params: map[string]string{
					"webhookname": plan.str("webhook_name").ValueString(),
					"secret":      plan.str("secret").ValueString(),
					"header":      plan.str("http_header").ValueString(),
				},
				URL: converter.String("https://dev.azure.com"),
			}, nil
		},
		Refresh: func(_ context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			state = state.refreshedParam(ep, "webhook_name", "webhookname")
			state = state.refreshedParam(ep, "http_header", "header")

			return state, nil
		},
		ImportValues: map[string]attr.Value{
			"secret":      types.StringValue(""),
			"http_header": types.StringValue(""),
		},
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			return config.with("webhook_name", endpointAuthParam(ep, "webhookname")).with("http_header", endpointAuthParam(ep, "header")), nil
		},
	}
}
