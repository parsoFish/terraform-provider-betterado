package serviceendpoint

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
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
	// serviceEndpointSonarCloudMaxDescription is the longest description the service accepts.
	serviceEndpointSonarCloudMaxDescription = 1024
)

var serviceEndpointSonarCloudNonBlankPattern = regexp.MustCompile(`\S`)

// NewServiceEndpointSonarCloudResource returns the betterado_serviceendpoint_sonarcloud resource.
func NewServiceEndpointSonarCloudResource() resource.Resource {
	return newEndpointResource(serviceEndpointSonarCloudSpec())
}

// NewServiceEndpointSonarCloudDataSource returns the betterado_serviceendpoint_sonarcloud data source.
func NewServiceEndpointSonarCloudDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointSonarCloudSpec())
}

func serviceEndpointSonarCloudSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "sonarcloud",
		EndpointType:    serviceEndpointSonarCloudType,
		Description:     "Manages a SonarCloud Service Connection within Azure DevOps. The connection type is contributed by the SonarCloud marketplace extension, which must be installed in the organization.",
		DataDescription: "Use this data source to access information about an existing SonarCloud Service Connection.",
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
			DataLegacyLookup:    true, DataNoValidators: true, DataFillsEverything: true, DataNoAuthorization: true,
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
		DataAttributes: map[string]dschema.Attribute{
			"service_endpoint_id": dschema.StringAttribute{
				Optional:    true,
				Validators:  []validator.String{validate.UUIDStringOrEmpty()},
				Computed:    true,
				Description: "The service endpoint ID.",
			},
			"service_endpoint_name": dschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The service endpoint name.",
			},
			"url": dschema.StringAttribute{
				Computed:    true,
				Description: "The URL of the SonarCloud service connection.",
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
		DataFill: func(ctx context.Context, base endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			attrTypes := serviceEndpointSonarCloudSpec().dataAttrTypes()
			config, diags := modelOf[serviceEndpointSonarCloudDataModel](ctx, attrTypes, base)
			if diags.HasError() {
				return base, diags
			}
			config.ServiceEndpointID = types.StringValue(ep.Id.String())
			if ep.Name != nil {
				config.ServiceEndpointName = types.StringValue(*ep.Name)
			}
			config.Description = endpointString(ep.Description)
			config.URL = endpointString(ep.Url)
			values, d := valuesOf(ctx, attrTypes, config)
			diags.Append(d...)
			return values, diags
		},
	}
}

// serviceEndpointSonarCloudDataModel is the data source state model.
type serviceEndpointSonarCloudDataModel struct {
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointID   types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	URL                 types.String `tfsdk:"url"`
}
