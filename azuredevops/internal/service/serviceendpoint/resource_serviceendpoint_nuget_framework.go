package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// serviceEndpointNuGetType is the Azure DevOps endpoint type of a NuGet service connection.
const serviceEndpointNuGetType = "externalnugetfeed"

// NewServiceEndpointNuGetResource returns the betterado_serviceendpoint_nuget resource.
func NewServiceEndpointNuGetResource() resource.Resource {
	return newEndpointResource(serviceEndpointNuGetSpec())
}

// NewServiceEndpointNuGetDataSource returns the betterado_serviceendpoint_nuget data source.
func NewServiceEndpointNuGetDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointNuGetSpec())
}

func serviceEndpointNuGetSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "nuget",
		EndpointType:    serviceEndpointNuGetType,
		URLAttr:         "feed_url",
		Description:     "Manages a NuGet Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing NuGet Service Connection within Azure DevOps. The API key, personal access token and password are never returned by the API and are not exposed.",
		Attributes: map[string]rschema.Attribute{
			"feed_url": rschema.StringAttribute{
				Required:    true,
				Description: "The NuGet feed URL.",
			},
			"api_key": rschema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The NuGet API key.",
			},
			"personal_access_token": rschema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The personal access token.",
			},
			"username": rschema.StringAttribute{
				Optional:    true,
				Description: "The username for basic auth.",
			},
			"password": rschema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The password for basic auth.",
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"feed_url": dschema.StringAttribute{
				Computed:    true,
				Description: "The NuGet feed URL.",
			},
			"username": dschema.StringAttribute{
				Computed:    true,
				Description: "The username of the service connection when it uses basic authentication, empty otherwise.",
			},
		},
		ConfigValidators: func() []resource.ConfigValidator {
			return []resource.ConfigValidator{
				resourcevalidator.ExactlyOneOf(
					path.MatchRoot("api_key"),
					path.MatchRoot("personal_access_token"),
					path.MatchRoot("username"),
				),
				resourcevalidator.RequiredTogether(
					path.MatchRoot("username"),
					path.MatchRoot("password"),
				),
			}
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			wire := endpointWire{URL: converter.String(plan.str("feed_url").ValueString())}
			switch {
			case stringSet(plan.str("api_key")):
				wire.Scheme = "None"
				wire.Params = map[string]string{"nugetkey": plan.str("api_key").ValueString()}
			case stringSet(plan.str("personal_access_token")):
				wire.Scheme = "Token"
				wire.Params = map[string]string{"apitoken": plan.str("personal_access_token").ValueString()}
			case stringSet(plan.str("username")):
				wire.Scheme = "UsernamePassword"
				wire.Params = map[string]string{
					"username": plan.str("username").ValueString(),
					"password": plan.str("password").ValueString(),
				}
			default:
				wire.NoAuthorization = true
			}
			return wire, nil
		},
		Refresh: func(_ context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			if responseScheme(ep) == "UsernamePassword" {
				state = state.refreshedParam(ep, "username", "username")
			}
			return state, nil
		},
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			return config.with("username", endpointAuthParam(ep, "username")), nil
		},
	}
}
