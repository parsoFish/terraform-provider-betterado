package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// NewServiceEndpointGitHubResource returns the betterado_serviceendpoint_github resource.
func NewServiceEndpointGitHubResource() resource.Resource {
	return newEndpointResource(serviceEndpointGitHubSpec())
}

func serviceEndpointGitHubSpec() endpointSpec {
	return endpointSpec{
		TypeName:     "github",
		EndpointType: "github",
		Description:  "Manages a GitHub Service Connection within Azure DevOps.",
		Common:       endpointCommon{AuthorizationDescription: "Specifies the authorization scheme."},
		Style:        endpointStyle{ParseProject: projectForEveryOp(parseProjectAsAttributeError), ParseID: sameForEveryOp(parseWithError("Invalid service endpoint ID")), NoIDDetail: "the API returned no endpoint ID"},
		Attributes: map[string]rschema.Attribute{
			"personal_access_token": rschema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The GitHub personal access token. Required when using PAT authentication.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.ConflictsWith(path.MatchRoot("oauth_configuration_id")),
				},
			},
			"oauth_configuration_id": rschema.StringAttribute{
				Optional:    true,
				Description: "The OAuth configuration ID. Required when using OAuth authentication.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.ConflictsWith(path.MatchRoot("personal_access_token")),
				},
			},
			"installation_name": rschema.StringAttribute{
				Optional:    true,
				Description: "The name of the GitHub account the Azure Pipelines GitHub App is installed on. Selects GitHub App (InstallationToken) authentication.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.ConflictsWith(
						path.MatchRoot("personal_access_token"),
						path.MatchRoot("oauth_configuration_id"),
					),
				},
			},
			"app_configuration_id": rschema.StringAttribute{
				Optional:    true,
				Description: "The authentication configuration ID of the GitHub App installation. Only valid together with installation_name.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
		},
		Blocks:         seGitHubAuthBlocks(),
		ValidateConfig: seGitHubValidateConfig,
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			scheme, params, err := seGitHubBuildAuth(plan)
			if err != nil {
				return endpointWire{}, expandError(err)
			}
			return endpointWire{URL: converter.String("https://github.com"), Scheme: scheme, Params: params}, nil
		},
		Refresh: func(_ context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			var params map[string]string
			if ep.Authorization != nil && ep.Authorization.Parameters != nil {
				params = *ep.Authorization.Parameters
			}
			// The token is never returned by the API; its state value is kept.
			return seGitHubApplyRead(state, responseScheme(ep), params), nil
		},
	}
}
