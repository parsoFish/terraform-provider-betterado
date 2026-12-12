package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// NewServiceEndpointGitHubResource returns the betterado_serviceendpoint_github resource.
func NewServiceEndpointGitHubResource() resource.Resource {
	return newEndpointResource(serviceEndpointGitHubSpec())
}

// NewServiceEndpointGitHubDataSource returns the betterado_serviceendpoint_github data source.
func NewServiceEndpointGitHubDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointGitHubSpec())
}

func serviceEndpointGitHubSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "github",
		EndpointType:    "github",
		Description:     "Manages a GitHub Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing GitHub Service Connection.",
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
		DataAttributes: map[string]dschema.Attribute{
			"oauth_configuration_id": dschema.StringAttribute{
				Computed:    true,
				Description: "The OAuth configuration ID. Null unless the endpoint authenticates through OAuth.",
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
		DataFill: func(ctx context.Context, base endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			attrTypes := serviceEndpointGitHubSpec().dataAttrTypes()
			config, diags := modelOf[serviceEndpointGitHubDataModel](ctx, attrTypes, base)
			if diags.HasError() {
				return base, diags
			}
			scheme := ""
			config.OAuthConfigurationID = types.StringNull()
			if ep.Authorization != nil {
				if ep.Authorization.Scheme != nil {
					scheme = *ep.Authorization.Scheme
				}
				if ep.Authorization.Parameters != nil && (scheme == seGitHubSchemeOAuth || scheme == seGitHubSchemeOAuthV2) {
					if v, ok := (*ep.Authorization.Parameters)[seGitHubParamConfigurationID]; ok {
						config.OAuthConfigurationID = types.StringValue(v)
					}
				}
			}
			values, d := valuesOf(ctx, attrTypes, config)
			diags.Append(d...)
			return values, diags
		},
	}
}

// serviceEndpointGitHubDataModel is the data source state model.
type serviceEndpointGitHubDataModel struct {
	ProjectID            types.String `tfsdk:"project_id"`
	ServiceEndpointID    types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointName  types.String `tfsdk:"service_endpoint_name"`
	Description          types.String `tfsdk:"description"`
	OAuthConfigurationID types.String `tfsdk:"oauth_configuration_id"`
	Authorization        types.Map    `tfsdk:"authorization"`
}
