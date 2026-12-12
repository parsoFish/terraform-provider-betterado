package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// serviceEndpointSonarQubeType is the endpoint type contributed by the
// SonarQube marketplace extension.
const serviceEndpointSonarQubeType = "sonarqube"

// NewServiceEndpointSonarQubeResource returns the betterado_serviceendpoint_sonarqube resource.
func NewServiceEndpointSonarQubeResource() resource.Resource {
	return newEndpointResource(serviceEndpointSonarQubeSpec())
}

// NewServiceEndpointSonarQubeDataSource returns the betterado_serviceendpoint_sonarqube data source.
func NewServiceEndpointSonarQubeDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointSonarQubeSpec())
}

func serviceEndpointSonarQubeSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "sonarqube",
		EndpointType:    serviceEndpointSonarQubeType,
		Description:     "Manages a SonarQube Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing SonarQube Service Connection within Azure DevOps. The token is never returned by the API and is not exposed.",
		Attributes: map[string]rschema.Attribute{
			"url": rschema.StringAttribute{
				Required:    true,
				Description: "Url for the SonarQube Server.",
			},
			"token": rschema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "Authentication Token generated through SonarQube (go to My Account > Security > Generate Tokens).",
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"url": dschema.StringAttribute{
				Computed:    true,
				Description: "Url for the SonarQube Server.",
			},
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			return endpointWire{
				URL:    converter.String(plan.str("url").ValueString()),
				Scheme: "UsernamePassword",
				Params: map[string]string{
					"username": plan.str("token").ValueString(),
				},
			}, nil
		},
		ImportValues: map[string]attr.Value{"token": types.StringValue("")},
	}
}
