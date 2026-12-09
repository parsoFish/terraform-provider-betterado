package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	// serviceEndpointChefType is the endpoint type of a Chef service connection.
	serviceEndpointChefType = "chef"
	// serviceEndpointChefScheme is the authorization scheme Chef connections use.
	serviceEndpointChefScheme = "UsernamePassword"
)

// NewServiceEndpointChefResource returns the betterado_serviceendpoint_chef resource.
func NewServiceEndpointChefResource() resource.Resource {
	return newEndpointResource(serviceEndpointChefSpec())
}

// NewServiceEndpointChefDataSource returns the betterado_serviceendpoint_chef data source.
func NewServiceEndpointChefDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointChefSpec())
}

func serviceEndpointChefSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "chef",
		EndpointType:    serviceEndpointChefType,
		DataType:        serviceEndpointChefType,
		Description:     "Manages a Chef Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing Chef Service Connection within Azure DevOps. The client key is never returned by the service and is not exposed.",
		Common:          endpointCommon{NameValidators: []validator.String{stringvalidator.LengthAtLeast(1)}, AuthorizationDescription: "Specifies the authorization scheme."},
		Style: endpointStyle{
			ParseProject:        projectForEveryOp(parseProjectAsProjectID("Invalid service endpoint")),
			ParseID:             parseIDWithOperation,
			NoIDDetail:          "creating service endpoint: the service returned no endpoint ID",
			DeleteToleratesGone: true,
			WrapAPIErrors:       true,
		},
		Attributes: map[string]rschema.Attribute{
			"url": rschema.StringAttribute{
				Required:    true,
				Description: "The URL of the Chef server.",
				Validators:  nonEmptyValidators(),
			},
			"username": rschema.StringAttribute{
				Required:    true,
				Description: "The Chef node name (username).",
				Validators:  nonEmptyValidators(),
			},
			"password": rschema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "The Chef client key, the contents of the .pem file. The service never returns it.",
				Validators:  nonEmptyValidators(),
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"url": dschema.StringAttribute{
				Computed:    true,
				Description: "The URL of the Chef server.",
			},
			"username": dschema.StringAttribute{
				Computed:    true,
				Description: "The Chef node name (username).",
			},
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			return endpointWire{
				URL:    converter.String(plan.str("url").ValueString()),
				Scheme: serviceEndpointChefScheme,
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
