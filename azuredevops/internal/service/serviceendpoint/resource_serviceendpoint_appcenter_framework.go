package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

const (
	// serviceEndpointAppCenterType is the endpoint type of a Visual Studio App Center connection.
	serviceEndpointAppCenterType = "vsmobilecenter"
	// serviceEndpointAppCenterDefaultURL is the App Center API address the service connection targets.
	serviceEndpointAppCenterDefaultURL = "https://api.appcenter.ms/v0.1"
	serviceEndpointAppCenterScheme     = "Token"
	serviceEndpointAppCenterTokenParam = "apitoken"
)

// NewServiceEndpointAppCenterResource returns the betterado_serviceendpoint_appcenter resource.
func NewServiceEndpointAppCenterResource() resource.Resource {
	return newEndpointResource(serviceEndpointAppCenterSpec())
}

// NewServiceEndpointAppCenterDataSource returns the betterado_serviceendpoint_appcenter data source.
func NewServiceEndpointAppCenterDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointAppCenterSpec())
}

func serviceEndpointAppCenterSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "appcenter",
		EndpointType:    serviceEndpointAppCenterType,
		Description:     "Manages a Visual Studio App Center Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing Visual Studio App Center Service Connection. The API token is never returned by the service and is not exposed.",
		Common:          modernCommon(),
		Style:           modernStyle(),
		Attributes: map[string]rschema.Attribute{
			"url": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(serviceEndpointAppCenterDefaultURL),
				Description: "The App Center API URL. Defaults to " + serviceEndpointAppCenterDefaultURL + ".",
				Validators: []validator.String{
					stringvalidator.RegexMatches(httpURLRegexp, "must be an http or https URL"),
				},
			},
			"api_token": rschema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "The App Center API token. Never returned by the service, so it is not read back or set on import.",
				Validators:  nonBlankValidators(),
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"url": dschema.StringAttribute{Computed: true, Description: "The App Center API URL."},
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			return modernWire(plan.str("url").ValueString(), serviceEndpointAppCenterScheme,
				map[string]string{serviceEndpointAppCenterTokenParam: plan.str("api_token").ValueString()}, nil), nil
		},
	}
}
