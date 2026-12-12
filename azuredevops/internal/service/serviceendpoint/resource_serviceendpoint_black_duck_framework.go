package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// serviceEndpointBlackDuckType is the endpoint type contributed by the Black Duck marketplace extension.
const serviceEndpointBlackDuckType = "blackducksca"

// NewServiceEndpointBlackDuckResource returns the betterado_serviceendpoint_black_duck resource.
func NewServiceEndpointBlackDuckResource() resource.Resource {
	return newEndpointResource(serviceEndpointBlackDuckSpec())
}

// NewServiceEndpointBlackDuckDataSource returns the betterado_serviceendpoint_black_duck data source.
func NewServiceEndpointBlackDuckDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointBlackDuckSpec())
}

func serviceEndpointBlackDuckSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "black_duck",
		EndpointType:    serviceEndpointBlackDuckType,
		URLAttr:         "server_url",
		Description:     "Manages a Black Duck Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing Black Duck Service Connection within Azure DevOps. The API token is never returned by the API and is not exposed.",
		Attributes: map[string]rschema.Attribute{
			"server_url": rschema.StringAttribute{
				Required:    true,
				Description: "The URL of the Black Duck server.",
			},
			"api_token": rschema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "The API token for the Black Duck server.",
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"server_url": dschema.StringAttribute{
				Computed:    true,
				Description: "The URL of the Black Duck server.",
			},
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			return endpointWire{
				URL:    converter.String(plan.str("server_url").ValueString()),
				Scheme: "Token",
				Params: map[string]string{"apitoken": plan.str("api_token").ValueString()},
			}, nil
		},
	}
}
