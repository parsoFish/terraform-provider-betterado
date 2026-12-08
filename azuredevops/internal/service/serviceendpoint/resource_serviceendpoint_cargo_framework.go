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
)

const (
	// serviceEndpointCargoType is the endpoint type of a Cargo registry connection.
	serviceEndpointCargoType        = "externalcargorepository"
	serviceEndpointCargoSchemeBasic = "UsernamePassword"
	serviceEndpointCargoSchemeToken = "Token"
)

// serviceEndpointCargoURLRegexp accepts an http or https registry URL, with the
// "sparse+" prefix Cargo uses for a sparse index.
var serviceEndpointCargoURLRegexp = regexp.MustCompile(`^(sparse\+)?https?://\S+$`)

// NewServiceEndpointCargoResource returns the betterado_serviceendpoint_cargo resource.
func NewServiceEndpointCargoResource() resource.Resource {
	return newEndpointResource(serviceEndpointCargoSpec())
}

// NewServiceEndpointCargoDataSource returns the betterado_serviceendpoint_cargo data source.
func NewServiceEndpointCargoDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointCargoSpec())
}

func serviceEndpointCargoSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "cargo",
		EndpointType:    serviceEndpointCargoType,
		Description:     "Manages a Cargo Service Connection within Azure DevOps. Authenticate with either a token (`token`) or a user name and password (`username` and `password`), not both.",
		DataDescription: "Use this data source to access information about an existing Cargo Service Connection. The password and the token are never returned by the service and are not exposed.",
		Common:          modernCommon(),
		Style:           modernStyle(),
		Attributes: map[string]rschema.Attribute{
			"url": rschema.StringAttribute{
				Required:    true,
				Description: "The URL of the Cargo registry.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(serviceEndpointCargoURLRegexp, "must be an http or https URL, optionally prefixed with sparse+"),
				},
			},
			"username": rschema.StringAttribute{
				Optional:    true,
				Description: "The user name (UsernamePassword scheme); arbitrary when a personal access token is the password. Requires password. Conflicts with token.",
				Validators:  nonBlankValidators(),
			},
			"password": rschema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The password or personal access token (UsernamePassword scheme). Requires username. Never returned by the service, so it is not read back or set on import.",
				Validators:  nonBlankValidators(),
			},
			"token": rschema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The authorization token, for registries that support one, such as crates.io (Token scheme). Conflicts with username and password. Never returned by the service, so it is not read back or set on import.",
				Validators:  nonBlankValidators(),
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"url":      dschema.StringAttribute{Computed: true, Description: "The URL of the Cargo registry."},
			"username": dschema.StringAttribute{Computed: true, Description: "The user name; empty for a token based connection."},
		},
		ConfigValidators: func() []resource.ConfigValidator {
			return []resource.ConfigValidator{
				resourcevalidator.ExactlyOneOf(path.MatchRoot("token"), path.MatchRoot("username")),
				resourcevalidator.RequiredTogether(path.MatchRoot("username"), path.MatchRoot("password")),
			}
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			scheme, err := serviceEndpointCargoScheme(plan)
			if err != nil {
				return endpointWire{}, expandError(err)
			}
			params := map[string]string{}
			if scheme == serviceEndpointCargoSchemeToken {
				params["apitoken"] = plan.str("token").ValueString()
			} else {
				params["username"] = plan.str("username").ValueString()
				params["password"] = plan.str("password").ValueString()
			}
			return modernWire(plan.str("url").ValueString(), scheme, params, nil), nil
		},
		Refresh: func(_ context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			// The user name is not confidential and comes back; the password and the token never do.
			return state.refreshedParamNonEmpty(ep, "username", "username"), nil
		},
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			return config.with("username", endpointAuthParam(ep, "username")), nil
		},
	}
}

// serviceEndpointCargoScheme returns the authorization scheme the plan selects.
func serviceEndpointCargoScheme(plan endpointValues) (string, error) {
	switch {
	case stringSet(plan.str("token")):
		return serviceEndpointCargoSchemeToken, nil
	case stringSet(plan.str("username")):
		return serviceEndpointCargoSchemeBasic, nil
	default:
		return "", fmt.Errorf("one of token or username and password must be set")
	}
}
