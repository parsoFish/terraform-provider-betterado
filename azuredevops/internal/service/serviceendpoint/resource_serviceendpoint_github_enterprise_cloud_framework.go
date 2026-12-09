package serviceendpoint

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	// serviceEndpointGitHubEnterpriseCloudType is the endpoint type of a GitHub Enterprise Cloud with data residency service connection.
	serviceEndpointGitHubEnterpriseCloudType = "githubproximapipelines"
	// serviceEndpointGitHubEnterpriseCloudSchemeOAuth2 authorizes through an OAuth
	// configuration. The type's other scheme, InstallationToken (the Azure
	// Pipelines GitHub App), is not creatable through the API: the service wants an
	// installation ID and signature minted by the interactive installation
	// handshake. Terraform reads such an endpoint (an import) and never writes one.
	serviceEndpointGitHubEnterpriseCloudSchemeOAuth2 = "OAuth2"
)

// NewServiceEndpointGitHubEnterpriseCloudResource returns the betterado_serviceendpoint_github_enterprise_cloud resource.
func NewServiceEndpointGitHubEnterpriseCloudResource() resource.Resource {
	return newEndpointResource(serviceEndpointGitHubEnterpriseCloudSpec())
}

// NewServiceEndpointGitHubEnterpriseCloudDataSource returns the betterado_serviceendpoint_github_enterprise_cloud data source.
func NewServiceEndpointGitHubEnterpriseCloudDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointGitHubEnterpriseCloudSpec())
}

func serviceEndpointGitHubEnterpriseCloudSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "github_enterprise_cloud",
		EndpointType:    serviceEndpointGitHubEnterpriseCloudType,
		DataType:        serviceEndpointGitHubEnterpriseCloudType,
		Description:     "Manages a GitHub Enterprise Cloud with data residency Service Connection within Azure DevOps, authorized through an OAuth configuration. The OAuth grant itself is completed interactively in Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing GitHub Enterprise Cloud with data residency Service Connection within Azure DevOps.",
		Common:          endpointCommon{NameValidators: []validator.String{stringvalidator.LengthAtLeast(1)}, AuthorizationDescription: "Specifies the authorization scheme."},
		Style: endpointStyle{
			ParseProject:        projectForEveryOp(parseProjectAsProjectID("Invalid service endpoint")),
			ParseID:             parseIDWithOperation,
			NoIDDetail:          "creating service endpoint: the service returned no endpoint ID",
			DeleteToleratesGone: true,
			WrapAPIErrors:       true,
		},
		Attributes: map[string]rschema.Attribute{
			"url": rschema.StringAttribute{
				Required:    true,
				Description: "The URL of the GitHub Enterprise Cloud tenant, in the form `https://SUBDOMAIN.ghe.com`.",
				Validators:  nonEmptyValidators(),
			},
			"installation_name": rschema.StringAttribute{
				Computed:      true,
				Description:   "The name of the GitHub organisation whose Azure Pipelines GitHub App installation authorizes the endpoint. Set only on an endpoint that was authorized through the app in Azure DevOps (for example one that was imported); empty otherwise.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"oauth_configuration_id": rschema.StringAttribute{
				Required:    true,
				Description: "The ID of the OAuth configuration (see `betterado_serviceendpoint_oauth_configuration`) the endpoint authorizes through (scheme OAuth2).",
				Validators:  nonEmptyValidators(),
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"url": dschema.StringAttribute{
				Computed:    true,
				Description: "The URL of the GitHub Enterprise Cloud tenant.",
			},
			"installation_name": dschema.StringAttribute{
				Computed:    true,
				Description: "The name of the GitHub organisation that has the Azure Pipelines GitHub App installed; empty for an OAuth endpoint.",
			},
			"oauth_configuration_id": dschema.StringAttribute{
				Computed:    true,
				Description: "The ID of the OAuth configuration; empty when the endpoint authorizes only through the app.",
			},
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			return endpointWire{
				URL:    converter.String(plan.str("url").ValueString()),
				Scheme: serviceEndpointGitHubEnterpriseCloudSchemeOAuth2,
				Params: map[string]string{
					"ConfigurationId": plan.str("oauth_configuration_id").ValueString(),
					"AccessToken":     "",
				},
			}, nil
		},
		BeforeUpdate: func(_, prior endpointValues) diag.Diagnostics {
			var diags diag.Diagnostics
			if name := prior.str("installation_name").ValueString(); name != "" {
				diags.AddError("Cannot update a GitHub App endpoint",
					fmt.Sprintf("The endpoint is authorized through the GitHub App installation of %q; Terraform can only update an endpoint that authorizes through an OAuth configuration. Change it in Azure DevOps.", name))
			}
			return diags
		},
		WriteState: func(ctx context.Context, plan, prior endpointValues, _ *serviceendpoint.ServiceEndpoint, wire endpointWire) (endpointValues, error) {
			installation := types.StringValue("")
			if prior != nil {
				installation = prior.str("installation_name")
			}
			return plan.with("installation_name", installation).with(attrEndpointAuth, authorizationMap(ctx, wire.Scheme)), nil
		},
		Refresh: func(_ context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			installationName, _ := responseParam(ep, "installationName")
			state = state.with("installation_name", types.StringValue(installationName))
			if id, returned := responseParam(ep, "ConfigurationId"); returned && id != "" {
				state = state.with("oauth_configuration_id", types.StringValue(id))
			}
			return state, nil
		},
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			return config.with("installation_name", endpointAuthParam(ep, "installationName")).with("oauth_configuration_id", endpointAuthParam(ep, "ConfigurationId")), nil
		},
	}
}
