package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// serviceEndpointAzureServiceBusType is the Azure DevOps endpoint type of an Azure Service Bus service connection.
const serviceEndpointAzureServiceBusType = "AzureServiceBus"

// NewServiceEndpointAzureServiceBusResource returns the betterado_serviceendpoint_azure_service_bus resource.
func NewServiceEndpointAzureServiceBusResource() resource.Resource {
	return newEndpointResource(serviceEndpointAzureServiceBusSpec())
}

// NewServiceEndpointAzureServiceBusDataSource returns the betterado_serviceendpoint_azure_service_bus data source.
func NewServiceEndpointAzureServiceBusDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointAzureServiceBusSpec())
}

func serviceEndpointAzureServiceBusSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "azure_service_bus",
		EndpointType:    serviceEndpointAzureServiceBusType,
		Description:     "Manages an Azure Service Bus service endpoint within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing Azure Service Bus Service Connection within Azure DevOps. The connection string is never returned by the API and is not exposed.",
		Common:          endpointCommon{Undescribed: true},
		Style:           endpointStyle{WriteFromResponse: true, ProviderDataSummary: "Unexpected provider data type"},
		Attributes: map[string]rschema.Attribute{
			"connection_string": rschema.StringAttribute{
				Required:  true,
				Sensitive: true,
			},
			"queue_name": rschema.StringAttribute{
				Required: true,
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"queue_name": dschema.StringAttribute{
				Computed:    true,
				Description: "The name of the Service Bus queue.",
			},
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			return endpointWire{
				Scheme: "None",
				Params: map[string]string{
					"serviceBusConnectionString": plan.str("connection_string").ValueString(),
				},
				Data: map[string]string{
					"serviceBusQueueName": plan.str("queue_name").ValueString(),
				},
				URL: converter.String("https://management.core.windows.net/"),
			}, nil
		},
		Refresh: func(_ context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			state = state.refreshedData(ep, "queue_name", "serviceBusQueueName")

			return state, nil
		},
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			return config.with("queue_name", endpointDataValue(ep, "serviceBusQueueName")), nil
		},
	}
}
