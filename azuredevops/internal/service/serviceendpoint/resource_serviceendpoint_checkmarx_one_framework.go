package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// serviceEndpointCheckMarxOneType is the endpoint type contributed by the Checkmarx One marketplace extension.
const serviceEndpointCheckMarxOneType = "CheckmarxASTService"

// NewServiceEndpointCheckMarxOneResource returns the betterado_serviceendpoint_checkmarx_one resource.
func NewServiceEndpointCheckMarxOneResource() resource.Resource {
	return newEndpointResource(serviceEndpointCheckMarxOneSpec())
}

// NewServiceEndpointCheckMarxOneDataSource returns the betterado_serviceendpoint_checkmarx_one data source.
func NewServiceEndpointCheckMarxOneDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointCheckMarxOneSpec())
}

func serviceEndpointCheckMarxOneSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "checkmarx_one",
		EndpointType:    serviceEndpointCheckMarxOneType,
		URLAttr:         "server_url",
		Description:     "Manages a Checkmarx One Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing Checkmarx One Service Connection within Azure DevOps. The API key and the client secret are never returned by the API and are not exposed.",
		Attributes: map[string]rschema.Attribute{
			"server_url": rschema.StringAttribute{
				Required:    true,
				Description: "The URL of the Checkmarx One server.",
			},
			"api_key": rschema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The API key for Checkmarx One authentication. Conflicts with client_id/client_secret.",
			},
			"client_id": rschema.StringAttribute{
				Optional:    true,
				Description: "The client ID for OAuth authentication. Conflicts with api_key.",
			},
			"client_secret": rschema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The client secret for OAuth authentication. Conflicts with api_key.",
			},
			"authorization_url": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "The authorization URL for OAuth authentication. Conflicts with api_key.",
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"server_url": dschema.StringAttribute{
				Computed:    true,
				Description: "The URL of the Checkmarx One server.",
			},
			"client_id": dschema.StringAttribute{
				Computed:    true,
				Description: "The OAuth client ID. Empty for a connection that authenticates with an API key.",
			},
			"authorization_url": dschema.StringAttribute{
				Computed:    true,
				Description: "The OAuth authorization URL. Empty for a connection that authenticates with an API key.",
			},
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			wire := endpointWire{URL: converter.String(plan.str("server_url").ValueString())}
			if key := plan.str("api_key"); !key.IsNull() && !key.IsUnknown() && key.ValueString() != "" {
				wire.Scheme = "Token"
				wire.Params = map[string]string{"apitoken": key.ValueString()}
				return wire, nil
			}
			wire.Scheme = "UsernamePassword"
			wire.Params = map[string]string{
				"authURL":  plan.str("authorization_url").ValueString(),
				"username": plan.str("client_id").ValueString(),
				"password": plan.str("client_secret").ValueString(),
			}
			return wire, nil
		},
		Refresh: func(_ context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			if responseScheme(ep) == "UsernamePassword" {
				state = state.refreshedParam(ep, "authorization_url", "authURL").refreshedParam(ep, "client_id", "username")
			}
			return state, nil
		},
		ImportValues: map[string]attr.Value{
			"authorization_url": types.StringValue(""),
		},
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			return config.with("client_id", endpointAuthParam(ep, "username")).with("authorization_url", endpointAuthParam(ep, "authURL")), nil
		},
	}
}
