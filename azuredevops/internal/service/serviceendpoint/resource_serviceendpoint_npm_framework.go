package serviceendpoint

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	// serviceEndpointNpmType is the service endpoint type the npm service
	// connection is stored as.
	serviceEndpointNpmType = "externalnpmregistry"

	serviceEndpointNpmSchemeToken    = "Token"
	serviceEndpointNpmSchemeBasic    = "UsernamePassword"
	serviceEndpointNpmDefaultDesc    = "Managed by Terraform"
	serviceEndpointNpmMaxDescription = 1024
)

var (
	serviceEndpointNpmURLRegexp      = regexp.MustCompile(`^https?://[^\s/]+\S*$`)
	serviceEndpointNpmNonBlankRegexp = regexp.MustCompile(`\S`)
)

// NewServiceEndpointNpmResource returns the betterado_serviceendpoint_npm resource.
func NewServiceEndpointNpmResource() resource.Resource {
	return newEndpointResource(serviceEndpointNpmSpec())
}

// NewServiceEndpointNpmDataSource returns the betterado_serviceendpoint_npm data source.
func NewServiceEndpointNpmDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointNpmSpec())
}

func serviceEndpointNpmSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "npm",
		EndpointType:    serviceEndpointNpmType,
		DataType:        serviceEndpointNpmType,
		Description:     "Manages an npm Service Connection within Azure DevOps. Authenticate with either an access token (`access_token`) or a user name and password (`username` and `password`), not both.",
		DataDescription: "Use this data source to access information about an existing npm Service Connection.",
		Common: endpointCommon{
			ProjectIDCanonical:       true,
			NameValidators:           []validator.String{stringvalidator.RegexMatches(serviceEndpointNpmNonBlankRegexp, "must not be blank")},
			DescriptionValidators:    []validator.String{stringvalidator.LengthAtMost(serviceEndpointNpmMaxDescription)},
			AuthorizationDescription: "Specifies the authorization scheme.",
		},
		Style: modernStyle(),
		Attributes: map[string]rschema.Attribute{
			"url": rschema.StringAttribute{
				Required:    true,
				Description: "Url for the npm registry.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(serviceEndpointNpmURLRegexp, "must be an http or https URL"),
				},
			},
			"access_token": rschema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The access token for the npm registry (Token scheme). Conflicts with username and password.",
				Validators:  []validator.String{stringvalidator.RegexMatches(serviceEndpointNpmNonBlankRegexp, "must not be blank")},
			},
			"username": rschema.StringAttribute{
				Optional:    true,
				Description: "The user name for the npm registry (UsernamePassword scheme). Requires password.",
				Validators:  []validator.String{stringvalidator.RegexMatches(serviceEndpointNpmNonBlankRegexp, "must not be blank")},
			},
			"password": rschema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The password for the npm registry (UsernamePassword scheme). Requires username.",
				Validators:  []validator.String{stringvalidator.RegexMatches(serviceEndpointNpmNonBlankRegexp, "must not be blank")},
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"description": dschema.StringAttribute{
				Computed:    true,
				Description: "The service endpoint description.",
			},
			"url": dschema.StringAttribute{
				Computed:    true,
				Description: "The npm registry URL.",
			},
		},
		ConfigValidators: func() []resource.ConfigValidator {
			return []resource.ConfigValidator{
				resourcevalidator.ExactlyOneOf(path.MatchRoot("access_token"), path.MatchRoot("username")),
				resourcevalidator.RequiredTogether(path.MatchRoot("username"), path.MatchRoot("password")),
			}
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			wire := endpointWire{URL: converter.String(plan.str("url").ValueString())}
			switch {
			case stringSet(plan.str("access_token")):
				wire.Scheme = serviceEndpointNpmSchemeToken
				wire.Params = map[string]string{"apitoken": plan.str("access_token").ValueString()}
			case stringSet(plan.str("username")):
				wire.Scheme = serviceEndpointNpmSchemeBasic
				wire.Params = map[string]string{
					"username": plan.str("username").ValueString(),
					"password": plan.str("password").ValueString(),
				}
			default:
				return endpointWire{}, expandError(fmt.Errorf("one of access_token or username and password must be set"))
			}
			return wire, nil
		},
		// State comes from the write's own response, never from a read issued straight after it:
		// the service is eventually consistent. The secrets are never in a response.
		WriteState: func(ctx context.Context, plan, _ endpointValues, written *serviceendpoint.ServiceEndpoint, wire endpointWire) (endpointValues, error) {
			return plan.withWrittenCommon(written, "url").with(attrEndpointAuth, authorizationMap(ctx, wire.Scheme)), nil
		},
		Refresh: func(_ context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			// The user name is not confidential and is returned; the token and the password never are,
			// so state keeps what was configured.
			return state.refreshedParamNonEmpty(ep, "username", "username"), nil
		},
	}
}
