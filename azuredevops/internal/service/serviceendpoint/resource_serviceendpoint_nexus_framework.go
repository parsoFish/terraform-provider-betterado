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

// serviceEndpointNexusType is the endpoint type contributed by the Nexus IQ
// marketplace extension.
const serviceEndpointNexusType = "NexusIqServiceConnection"

// NewServiceEndpointNexusResource returns the betterado_serviceendpoint_nexus resource.
func NewServiceEndpointNexusResource() resource.Resource {
	return newEndpointResource(serviceEndpointNexusSpec())
}

// NewServiceEndpointNexusDataSource returns the betterado_serviceendpoint_nexus data source.
func NewServiceEndpointNexusDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointNexusSpec())
}

func serviceEndpointNexusSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "nexus",
		EndpointType:    serviceEndpointNexusType,
		Description:     "Manages a Nexus IQ Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing Nexus IQ Service Connection within Azure DevOps. The password is never returned by the API and is not exposed.",
		Attributes: map[string]rschema.Attribute{
			"url": rschema.StringAttribute{
				Required:    true,
				Description: "Url for the Nexus Repository.",
			},
			"username": rschema.StringAttribute{
				Required:    true,
				Description: "The Nexus user name.",
			},
			"password": rschema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "The Nexus password.",
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"url": dschema.StringAttribute{
				Computed:    true,
				Description: "The URL of the Nexus IQ server.",
			},
			"username": dschema.StringAttribute{
				Computed:    true,
				Description: "The Nexus user name.",
			},
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			return endpointWire{
				URL:    converter.String(plan.str("url").ValueString()),
				Scheme: "UsernamePassword",
				Params: map[string]string{
					"username": plan.str("username").ValueString(),
					"password": plan.str("password").ValueString(),
				},
			}, nil
		},
		Refresh: func(_ context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			state = state.refreshedParam(ep, "username", "username")

			return state, nil
		},
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			return config.with("username", endpointAuthParam(ep, "username")), nil
		},
	}
}
