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

// serviceEndpointSnykType is the Azure DevOps endpoint type of a Snyk service
// connection. The type is contributed by the Snyk marketplace extension.
const serviceEndpointSnykType = "SnykAuth"

// NewServiceEndpointSnykResource returns the betterado_serviceendpoint_snyk resource.
func NewServiceEndpointSnykResource() resource.Resource {
	return newEndpointResource(serviceEndpointSnykSpec())
}

// NewServiceEndpointSnykDataSource returns the betterado_serviceendpoint_snyk data source.
func NewServiceEndpointSnykDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointSnykSpec())
}

func serviceEndpointSnykSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "snyk",
		EndpointType:    serviceEndpointSnykType,
		URLAttr:         "server_url",
		Description:     "Manages a Snyk Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing Snyk Service Connection within Azure DevOps. The API token is never returned by the API and is not exposed.",
		Attributes: map[string]rschema.Attribute{
			"server_url": rschema.StringAttribute{
				Required:    true,
				Description: "The server URL.",
			},
			"api_token": rschema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "The Snyk API token (UUID).",
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"server_url": dschema.StringAttribute{
				Computed:    true,
				Description: "The server URL of the Snyk service connection.",
			},
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			return endpointWire{
				URL:    converter.String(plan.str("server_url").ValueString()),
				Scheme: "Token",
				Params: map[string]string{
					"apitoken": plan.str("api_token").ValueString(),
				},
			}, nil
		},
	}
}
