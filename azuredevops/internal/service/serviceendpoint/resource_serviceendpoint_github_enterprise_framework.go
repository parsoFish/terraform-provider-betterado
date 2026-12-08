package serviceendpoint

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// serviceEndpointGitHubEnterpriseType is the Azure DevOps endpoint type of a GitHub Enterprise Server connection.
const (
	serviceEndpointGitHubEnterpriseType = "githubenterprise"
	// seGHEAcceptUntrustedCertsKey is the endpoint data key that carries accept_untrusted_certs.
	seGHEAcceptUntrustedCertsKey = "acceptUntrustedCerts"
)

// NewServiceEndpointGitHubEnterpriseResource returns the betterado_serviceendpoint_github_enterprise resource.
func NewServiceEndpointGitHubEnterpriseResource() resource.Resource {
	return newEndpointResource(serviceEndpointGitHubEnterpriseSpec())
}

// NewServiceEndpointGitHubEnterpriseDataSource returns the betterado_serviceendpoint_github_enterprise data source.
func NewServiceEndpointGitHubEnterpriseDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointGitHubEnterpriseSpec())
}

func serviceEndpointGitHubEnterpriseSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "github_enterprise",
		EndpointType:    serviceEndpointGitHubEnterpriseType,
		Description:     "Manages a GitHub Enterprise Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing GitHub Enterprise Service Connection within Azure DevOps. The personal access token and the password are never returned by the API and are not exposed.",
		Common:          endpointCommon{AuthorizationDescription: "Specifies the authorization scheme."},
		Style:           endpointStyle{NoIDDetail: "the API returned no endpoint ID"},
		Attributes: map[string]rschema.Attribute{
			"url": rschema.StringAttribute{
				Required:    true,
				Description: "The GitHub Enterprise server URL.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(
						regexp.MustCompile(`^https?://`),
						"must be a valid URL beginning with http:// or https://",
					),
				},
			},
			"accept_untrusted_certs": rschema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Accept untrusted TLS certificates of the server, for a GitHub Enterprise Server with a self-signed certificate.",
			},
			"personal_access_token": rschema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The GitHub Enterprise personal access token. Exactly one of personal_access_token, oauth_configuration_id or username (with password) must be set.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.ConflictsWith(path.MatchRoot("oauth_configuration_id")),
				},
			},
			"oauth_configuration_id": rschema.StringAttribute{
				Optional:    true,
				Description: "The OAuth2 configuration ID. Exactly one of personal_access_token, oauth_configuration_id or username (with password) must be set.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.ConflictsWith(path.MatchRoot("personal_access_token")),
				},
			},
			"username": rschema.StringAttribute{
				Optional:    true,
				Description: "The user name for basic (UsernamePassword) authentication. Requires password.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.AlsoRequires(path.MatchRoot("password")),
				},
			},
			"password": rschema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The password for basic (UsernamePassword) authentication. Never returned by the API, so it is not read back. Requires username.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.AlsoRequires(path.MatchRoot("username")),
				},
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"url": dschema.StringAttribute{
				Computed:    true,
				Description: "The GitHub Enterprise server URL.",
			},
			"accept_untrusted_certs": dschema.BoolAttribute{
				Computed:    true,
				Description: "Whether untrusted TLS certificates of the server are accepted.",
			},
			"oauth_configuration_id": dschema.StringAttribute{
				Computed:    true,
				Description: "The OAuth2 configuration ID, when the connection authenticates with OAuth.",
			},
			"username": dschema.StringAttribute{
				Computed:    true,
				Description: "The user name, when the connection authenticates with a username and password.",
			},
		},
		ConfigValidators: func() []resource.ConfigValidator {
			return []resource.ConfigValidator{
				resourcevalidator.ExactlyOneOf(
					path.MatchRoot("personal_access_token"),
					path.MatchRoot("oauth_configuration_id"),
					path.MatchRoot("username"),
				),
			}
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			var diags diag.Diagnostics
			wire := endpointWire{
				URL:  converter.String(plan.str("url").ValueString()),
				Data: map[string]string{seGHEAcceptUntrustedCertsKey: fmt.Sprintf("%t", plan.boolean("accept_untrusted_certs").ValueBool())},
			}
			switch {
			case seGHEIsSet(plan.str("oauth_configuration_id")):
				wire.Scheme = "OAuth2"
				wire.Params = map[string]string{"ConfigurationId": plan.str("oauth_configuration_id").ValueString(), "AccessToken": ""}
			case seGHEIsSet(plan.str("personal_access_token")):
				wire.Scheme = "Token"
				wire.Params = map[string]string{"apitoken": plan.str("personal_access_token").ValueString()}
			case seGHEIsSet(plan.str("username")) && seGHEIsSet(plan.str("password")):
				wire.Scheme = "UsernamePassword"
				wire.Params = map[string]string{"username": plan.str("username").ValueString(), "password": plan.str("password").ValueString()}
			default:
				diags.AddError("Invalid GitHub Enterprise service endpoint configuration",
					"set one of personal_access_token, oauth_configuration_id, or username together with password")
			}
			return wire, diags
		},
		Refresh: func(_ context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			state = state.with("accept_untrusted_certs", types.BoolValue(false))
			if v, ok := responseData(ep, seGHEAcceptUntrustedCertsKey); ok {
				state = state.with("accept_untrusted_certs", types.BoolValue(strings.EqualFold(v, "true")))
			}
			switch responseScheme(ep) {
			case "OAuth2":
				state = state.refreshedParam(ep, "oauth_configuration_id", "ConfigurationId")
			case "UsernamePassword":
				state = state.refreshedParam(ep, "username", "username")
			}
			return state, nil
		},
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			return config.
				with("accept_untrusted_certs", types.BoolValue(strings.EqualFold(endpointDataValue(ep, seGHEAcceptUntrustedCertsKey).ValueString(), "true"))).
				with("oauth_configuration_id", endpointAuthParam(ep, "ConfigurationId")).
				with("username", endpointAuthParam(ep, "username")), nil
		},
	}
}

func seGHEIsSet(v types.String) bool {
	return !v.IsNull() && !v.IsUnknown() && v.ValueString() != ""
}
