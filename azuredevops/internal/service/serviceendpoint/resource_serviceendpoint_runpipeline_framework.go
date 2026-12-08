package serviceendpoint

import (
	"context"
	"net/url"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	// seRunPipelineServiceHost is the host of an organization's service URL, which is written as
	// https://dev.azure.com/<organization>.
	seRunPipelineServiceHost = "dev.azure.com"
	// seRunPipelineReleaseHost is the host of the release API.
	seRunPipelineReleaseHost = "vsrm.dev.azure.com"
	// seRunPipelineLegacyHostSuffix ends the host of the legacy organization address,
	// https://<organization>.visualstudio.com.
	seRunPipelineLegacyHostSuffix = ".visualstudio.com"
)

// serviceEndpointRunPipelineType is the endpoint type contributed by the Run
// Pipeline marketplace extension.
const serviceEndpointRunPipelineType = "azdoapi"

// NewServiceEndpointRunPipelineResource returns the betterado_serviceendpoint_runpipeline resource.
func NewServiceEndpointRunPipelineResource() resource.Resource {
	return newEndpointResource(serviceEndpointRunPipelineSpec())
}

// NewServiceEndpointRunPipelineDataSource returns the betterado_serviceendpoint_runpipeline data source.
func NewServiceEndpointRunPipelineDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointRunPipelineSpec())
}

func serviceEndpointRunPipelineSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "runpipeline",
		EndpointType:    serviceEndpointRunPipelineType,
		Description:     "Manages a Run Pipeline Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing Run Pipeline Service Connection within Azure DevOps. The personal access token is never returned by the API and is not exposed.",
		Attributes: map[string]rschema.Attribute{
			"organization_name": rschema.StringAttribute{
				Required:    true,
				Description: "Azure DevOps organization name.",
			},
		},
		Blocks: map[string]rschema.Block{
			"auth_personal": rschema.SetNestedBlock{
				Description: "Personal access token authentication block.",
				NestedObject: rschema.NestedBlockObject{
					Attributes: map[string]rschema.Attribute{
						"personal_access_token": rschema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "The Azure DevOps personal access token.",
						},
					},
				},
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"organization_name": dschema.StringAttribute{
				Computed:    true,
				Description: "The Azure DevOps organization name the endpoint points to.",
			},
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			org := plan.str("organization_name").ValueString()
			pat := ""
			if auth, ok := plan.first("auth_personal"); ok {
				pat = auth.str("personal_access_token").ValueString()
			}
			return endpointWire{
				URL:    converter.String(seRunPipelineServiceURL(org)),
				Scheme: "Token",
				Params: map[string]string{"apitoken": pat},
				Data:   map[string]string{"releaseUrl": seRunPipelineReleaseURL(org)},
			}, nil
		},
		Refresh: func(_ context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			if org := seRunPipelineOrganizationFromURL(ep.Url); org != "" {
				state = state.with("organization_name", types.StringValue(org))
			}
			return state, nil
		},
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			return config.with("organization_name", types.StringValue(seRunPipelineOrganizationFromURL(ep.Url))), nil
		},
		MoveState: seRunPipelineMoveState,
	}
}

// seRunPipelineServiceURL is the URL a run pipeline endpoint is written with for the organization.
func seRunPipelineServiceURL(organization string) string {
	return "https://" + seRunPipelineServiceHost + "/" + organization
}

// seRunPipelineReleaseURL is the release API URL a run pipeline endpoint is written with.
func seRunPipelineReleaseURL(organization string) string {
	return "https://" + seRunPipelineReleaseHost + "/" + organization
}

// seRunPipelineOrganizationFromURL returns the organization name of a service endpoint URL, or an
// empty string when the URL is not an organization address. Two forms are organization addresses:
// https://dev.azure.com/<organization> (a trailing slash is allowed) and the legacy
// https://<organization>.visualstudio.com. Any other host, a path on the legacy host, or more than
// one path segment on dev.azure.com is not.
func seRunPipelineOrganizationFromURL(raw *string) string {
	if raw == nil {
		return ""
	}
	u, err := url.Parse(strings.TrimSpace(*raw))
	if err != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	path := strings.Trim(u.Path, "/")
	switch {
	case host == seRunPipelineServiceHost:
		if path == "" || strings.Contains(path, "/") {
			return ""
		}
		return path
	case strings.HasSuffix(host, seRunPipelineLegacyHostSuffix):
		organization := strings.TrimSuffix(host, seRunPipelineLegacyHostSuffix)
		if organization == "" || strings.Contains(organization, ".") || path != "" {
			return ""
		}
		return organization
	}
	return ""
}
