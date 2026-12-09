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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	// serviceEndpointDockerhostType is the endpoint type of a Docker Host service connection.
	serviceEndpointDockerhostType = "dockerhost"
	// serviceEndpointDockerhostScheme is the authorization scheme Docker Host connections use.
	serviceEndpointDockerhostScheme = "Certificate"
)

// NewServiceEndpointDockerhostResource returns the betterado_serviceendpoint_dockerhost resource.
func NewServiceEndpointDockerhostResource() resource.Resource {
	return newEndpointResource(serviceEndpointDockerhostSpec())
}

// NewServiceEndpointDockerhostDataSource returns the betterado_serviceendpoint_dockerhost data source.
func NewServiceEndpointDockerhostDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointDockerhostSpec())
}

func serviceEndpointDockerhostSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "dockerhost",
		EndpointType:    serviceEndpointDockerhostType,
		DataType:        serviceEndpointDockerhostType,
		Description:     "Manages a Docker Host Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing Docker Host Service Connection within Azure DevOps. The certificates and key are never returned by the service and are not exposed.",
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
				Description: "The URL of the Docker host.",
				Validators:  nonEmptyValidators(),
			},
			"ca_certificate": rschema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "The CA certificate, the contents of ca.pem. The service never returns it.",
				Validators:  nonEmptyValidators(),
			},
			"client_certificate": rschema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "The client certificate, the contents of cert.pem. The service never returns it.",
				Validators:  nonEmptyValidators(),
			},
			"client_key": rschema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "The client key, the contents of key.pem. The service never returns it.",
				Validators:  nonEmptyValidators(),
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"url": dschema.StringAttribute{
				Computed:    true,
				Description: "The URL of the Docker host.",
			},
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			return endpointWire{
				URL:    converter.String(plan.str("url").ValueString()),
				Scheme: serviceEndpointDockerhostScheme,
				Params: map[string]string{
					"cacert": plan.str("ca_certificate").ValueString(),
					"cert":   plan.str("client_certificate").ValueString(),
					"key":    plan.str("client_key").ValueString(),
				},
			}, nil
		},
	}
}
