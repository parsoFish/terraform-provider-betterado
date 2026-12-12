package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// serviceEndpointGenericType is the Azure DevOps endpoint type of a Generic service connection.
const serviceEndpointGenericType = "generic"

// NewServiceEndpointGenericResource returns the betterado_serviceendpoint_generic resource.
func NewServiceEndpointGenericResource() resource.Resource {
	return newEndpointResource(serviceEndpointGenericSpec())
}

// NewServiceEndpointGenericDataSource returns the betterado_serviceendpoint_generic data source.
func NewServiceEndpointGenericDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointGenericSpec())
}

func serviceEndpointGenericSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "generic",
		EndpointType:    serviceEndpointGenericType,
		URLAttr:         "server_url",
		Description:     "Manages a Generic Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing Generic Service Connection within Azure DevOps. The password is never returned by the API and is not exposed.",
		Attributes: map[string]rschema.Attribute{
			"server_url": rschema.StringAttribute{
				Required:    true,
				Description: "The server URL of the generic service connection.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"username": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "The username to use for the generic service connection.",
			},
			"password": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Sensitive:   true,
				Default:     stringdefault.StaticString(""),
				Description: "The password or token key to use for the generic service connection.",
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"server_url": dschema.StringAttribute{
				Computed:    true,
				Description: "The server URL of the generic service connection.",
			},
			"username": dschema.StringAttribute{
				Computed:    true,
				Description: "The username of the generic service connection.",
			},
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			return endpointWire{
				URL:    converter.String(plan.str("server_url").ValueString()),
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
		ImportValues: map[string]attr.Value{
			"username": types.StringValue(""),
			"password": types.StringValue(""),
		},
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			return config.with("username", endpointAuthParam(ep, "username")), nil
		},
	}
}
