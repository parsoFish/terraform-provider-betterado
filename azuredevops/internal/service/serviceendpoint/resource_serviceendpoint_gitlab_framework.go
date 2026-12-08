package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// serviceEndpointGitLabType is the endpoint type contributed by the GitLab
// marketplace extension.
const serviceEndpointGitLabType = "gitlab"

// NewServiceEndpointGitLabResource returns the betterado_serviceendpoint_gitlab resource.
func NewServiceEndpointGitLabResource() resource.Resource {
	return newEndpointResource(serviceEndpointGitLabSpec())
}

// NewServiceEndpointGitLabDataSource returns the betterado_serviceendpoint_gitlab data source.
func NewServiceEndpointGitLabDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointGitLabSpec())
}

func serviceEndpointGitLabSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "gitlab",
		EndpointType:    serviceEndpointGitLabType,
		Description:     "Manages a GitLab Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing GitLab Service Connection within Azure DevOps. The API token is never returned by the API and is not exposed.",
		Common:          endpointCommon{AuthorizationDescription: "Specifies the authorization scheme."},
		Attributes: map[string]rschema.Attribute{
			"url": rschema.StringAttribute{
				Required:    true,
				Description: "The GitLab server URL.",
			},
			"username": rschema.StringAttribute{
				Required:    true,
				Description: "The GitLab username.",
			},
			"api_token": rschema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "The GitLab API token.",
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"url": dschema.StringAttribute{
				Computed:    true,
				Description: "The GitLab server URL.",
			},
			"username": dschema.StringAttribute{
				Computed:    true,
				Description: "The GitLab username.",
			},
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			return endpointWire{
				URL:    converter.String(plan.str("url").ValueString()),
				Scheme: "Token",
				Params: map[string]string{
					"apitoken": plan.str("api_token").ValueString(),
				},
				Data: map[string]string{
					"username": plan.str("username").ValueString(),
				},
			}, nil
		},
		Refresh: func(ctx context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			state = state.refreshedData(ep, "username", "username")
			if responseScheme(ep) == "" {
				state = state.with(attrEndpointAuth, authorizationMap(ctx, "Token"))
			}
			return state, nil
		},
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			return config.with("username", endpointDataValue(ep, "username")), nil
		},
	}
}
