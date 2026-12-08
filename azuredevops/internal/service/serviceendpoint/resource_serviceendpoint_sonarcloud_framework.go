package serviceendpoint

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	// serviceEndpointSonarCloudType is the Azure DevOps endpoint type of a
	// SonarCloud service connection, contributed by the SonarCloud marketplace
	// extension.
	serviceEndpointSonarCloudType = "sonarcloud"
	// serviceEndpointSonarCloudURL is the fixed address of the SonarCloud service.
	serviceEndpointSonarCloudURL = "https://sonarcloud.io"
	// serviceEndpointSonarCloudScheme is the authorization scheme of the connection.
	serviceEndpointSonarCloudScheme = "Token"
	// serviceEndpointSonarCloudDefaultDescription is the description applied when none is configured.
	serviceEndpointSonarCloudDefaultDescription = "Managed by Terraform"
	// serviceEndpointSonarCloudMaxDescription is the longest description the service accepts.
	serviceEndpointSonarCloudMaxDescription = 1024
)

var serviceEndpointSonarCloudNonBlankPattern = regexp.MustCompile(`\S`)

// NewServiceEndpointSonarCloudResource returns the betterado_serviceendpoint_sonarcloud resource.
func NewServiceEndpointSonarCloudResource() resource.Resource {
	return newEndpointResource(serviceEndpointSonarCloudSpec())
}

func serviceEndpointSonarCloudSpec() endpointSpec {
	return endpointSpec{
		TypeName:     "sonarcloud",
		EndpointType: serviceEndpointSonarCloudType,
		Description:  "Manages a SonarCloud Service Connection within Azure DevOps. The connection type is contributed by the SonarCloud marketplace extension, which must be installed in the organization.",
		Common: endpointCommon{ProjectIDCanonical: true, NameValidators: []validator.String{
			stringvalidator.RegexMatches(serviceEndpointSonarCloudNonBlankPattern, "must not be empty or only whitespace"),
		}, DescriptionValidators: []validator.String{
			stringvalidator.LengthAtMost(serviceEndpointSonarCloudMaxDescription),
		}},
		Style: endpointStyle{
			Subject:             "SonarCloud service endpoint",
			ParseProject:        projectForEveryOp(parseProjectAsAttributeError),
			ParseID:             sameForEveryOp(parseWithError("Invalid service endpoint ID in state")),
			NoIDDetail:          "The service returned no endpoint.",
			DeleteToleratesGone: true,
		},
		Attributes: map[string]rschema.Attribute{
			"token": rschema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "Authentication Token generated through SonarCloud (go to My Account > Security > Generate Tokens). The service never returns it, so an imported connection shows it as a change on the first plan.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(serviceEndpointSonarCloudNonBlankPattern, "must not be empty or only whitespace"),
				},
			},
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			return endpointWire{
				Scheme: serviceEndpointSonarCloudScheme,
				Params: map[string]string{
					"apitoken": plan.str("token").ValueString(),
				},
				URL: converter.String(serviceEndpointSonarCloudURL),
			}, nil
		},
	}
}
