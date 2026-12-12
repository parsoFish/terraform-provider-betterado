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

// serviceEndpointDynamicsLCSType is the endpoint type contributed by the
// Dynamics Lifecycle Services marketplace extension.
const serviceEndpointDynamicsLCSType = "lcsserviceendpoint"

// NewServiceEndpointDynamicsLifecycleServicesResource returns the betterado_serviceendpoint_dynamics_lifecycle_services resource.
func NewServiceEndpointDynamicsLifecycleServicesResource() resource.Resource {
	return newEndpointResource(serviceEndpointDynamicsLifecycleServicesSpec())
}

// NewServiceEndpointDynamicsLifecycleServicesDataSource returns the betterado_serviceendpoint_dynamics_lifecycle_services data source.
func NewServiceEndpointDynamicsLifecycleServicesDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointDynamicsLifecycleServicesSpec())
}

func serviceEndpointDynamicsLifecycleServicesSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "dynamics_lifecycle_services",
		EndpointType:    serviceEndpointDynamicsLCSType,
		URLAttr:         "authorization_endpoint",
		Description:     "Manages a Microsoft Dynamics Lifecycle Services Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing Microsoft Dynamics Lifecycle Services Service Connection within Azure DevOps. The password is never returned by the API and is not exposed.",
		Attributes: map[string]rschema.Attribute{
			"authorization_endpoint": rschema.StringAttribute{
				Required:    true,
				Description: "The authorization endpoint URL.",
			},
			"lifecycle_services_api_endpoint": rschema.StringAttribute{
				Required:    true,
				Description: "The Lifecycle Services API endpoint URL.",
			},
			"client_id": rschema.StringAttribute{
				Required:    true,
				Description: "The client ID (UUID) for the service principal.",
			},
			"username": rschema.StringAttribute{
				Required:    true,
				Description: "The username for authentication.",
			},
			"password": rschema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "The password for authentication.",
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"authorization_endpoint": dschema.StringAttribute{
				Computed:    true,
				Description: "The authorization endpoint URL.",
			},
			"lifecycle_services_api_endpoint": dschema.StringAttribute{
				Computed:    true,
				Description: "The Lifecycle Services API endpoint URL.",
			},
			"client_id": dschema.StringAttribute{
				Computed:    true,
				Description: "The client ID (UUID) for the service principal.",
			},
			"username": dschema.StringAttribute{
				Computed:    true,
				Description: "The username used for authentication.",
			},
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			return endpointWire{
				URL:    converter.String(plan.str("authorization_endpoint").ValueString()),
				Scheme: "UsernamePassword",
				Params: map[string]string{
					"clientid": plan.str("client_id").ValueString(),
					"username": plan.str("username").ValueString(),
					"password": plan.str("password").ValueString(),
				},
				Data: map[string]string{
					"apiurl": plan.str("lifecycle_services_api_endpoint").ValueString(),
				},
			}, nil
		},
		Refresh: func(_ context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			state = state.refreshedParam(ep, "client_id", "clientid")
			state = state.refreshedParam(ep, "username", "username")
			state = state.refreshedData(ep, "lifecycle_services_api_endpoint", "apiurl")

			return state, nil
		},
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			return config.with("lifecycle_services_api_endpoint", endpointDataValue(ep, "apiurl")).with("client_id", endpointAuthParam(ep, "clientid")).with("username", endpointAuthParam(ep, "username")), nil
		},
	}
}
