package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// NewServiceEndpointBitBucketResource returns the betterado_serviceendpoint_bitbucket resource.
func NewServiceEndpointBitBucketResource() resource.Resource {
	return newEndpointResource(serviceEndpointBitBucketSpec())
}

func serviceEndpointBitBucketSpec() endpointSpec {
	return endpointSpec{
		TypeName:     "bitbucket",
		EndpointType: "Bitbucket",
		Description: "Manages a Bitbucket Cloud Service Connection within Azure DevOps. Authenticate with an Atlassian " +
			"email and API token (`email`, `api_token`), with a Bitbucket OAuth configuration (`oauth_configuration_id`), " +
			"or with the legacy `username` and `password`, which Azure DevOps withdrew in June 2026. Set exactly one of the three.",
		Common: endpointCommon{AuthorizationDescription: "Specifies the authorization scheme."},
		Style:  endpointStyle{ParseProject: projectForEveryOp(parseWithError("Invalid project ID")), ParseID: sameForEveryOp(parseWithError("Invalid service endpoint ID")), NoIDDetail: "The API returned no endpoint ID."},
		Attributes: map[string]rschema.Attribute{
			"username": rschema.StringAttribute{
				Optional:    true,
				Description: "The Bitbucket username. Set together with `password`; this credential type is withdrawn by Azure DevOps (June 2026), prefer `email` and `api_token`.",
			},
			"password": rschema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The Bitbucket password. Set together with `username`.",
			},
			"email": rschema.StringAttribute{
				Optional:    true,
				Description: "The Atlassian account email for the Token scheme. Set together with `api_token`.",
			},
			"api_token": rschema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The Atlassian API token for the Token scheme. Set together with `email`. Write-only: the API never returns it.",
			},
			"oauth_configuration_id": rschema.StringAttribute{
				Optional:    true,
				Description: "The ID of the Bitbucket OAuth configuration for the OAuth2 scheme.",
			},
			"display_name": rschema.StringAttribute{
				Computed:    true,
				Description: "The display name of the Bitbucket account owning the connection, as recorded by Azure DevOps. Empty when the service did not record one.",
				PlanModifiers: []planmodifier.String{
					endpointUseStateForUnknown{},
				},
			},
			"avatar_url": rschema.StringAttribute{
				Computed:    true,
				Description: "The avatar URL of the Bitbucket account owning the connection, as recorded by Azure DevOps. Empty when the service did not record one.",
				PlanModifiers: []planmodifier.String{
					endpointUseStateForUnknown{},
				},
			},
		},
		ConfigValidators: func() []resource.ConfigValidator {
			return []resource.ConfigValidator{seBitBucketCredentialsValidator{}}
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			scheme, params, err := seBitBucketAuthorization(plan)
			if err != nil {
				var diags diag.Diagnostics
				diags.AddError("Invalid credentials", err.Error())
				return endpointWire{}, diags
			}
			return endpointWire{URL: converter.String("https://api.bitbucket.org/"), Scheme: scheme, Params: params}, nil
		},
		WriteState: func(ctx context.Context, plan, prior endpointValues, written *serviceendpoint.ServiceEndpoint, _ endpointWire) (endpointValues, error) {
			// State is built from the write's own response, never from a read issued straight after the write.
			displayName, avatarURL := prior.str("display_name"), prior.str("avatar_url")
			if prior == nil {
				displayName, avatarURL = seBitBucketOwnerData(written)
			}
			return plan.with("display_name", displayName).with("avatar_url", avatarURL).
				with(attrEndpointAuth, authorizationMap(ctx, seBitBucketScheme(plan))), nil
		},
		Refresh: func(ctx context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			// The password and api_token are never returned by the API; they keep their state value.
			state, scheme := seBitBucketApplyRead(state, ep)
			return state.with(attrEndpointAuth, authorizationMap(ctx, scheme)), nil
		},
	}
}
