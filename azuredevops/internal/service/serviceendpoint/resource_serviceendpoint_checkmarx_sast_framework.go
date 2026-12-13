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

// serviceEndpointCheckMarxSASTType is the endpoint type contributed by the Checkmarx SAST marketplace extension.
const serviceEndpointCheckMarxSASTType = "Checkmarx-Endpoint"

// NewServiceEndpointCheckMarxSASTResource returns the betterado_serviceendpoint_checkmarx_sast resource.
func NewServiceEndpointCheckMarxSASTResource() resource.Resource {
	return newEndpointResource(serviceEndpointCheckMarxSASTSpec())
}

// NewServiceEndpointCheckMarxSASTDataSource returns the betterado_serviceendpoint_checkmarx_sast data source.
func NewServiceEndpointCheckMarxSASTDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointCheckMarxSASTSpec())
}

func serviceEndpointCheckMarxSASTSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "checkmarx_sast",
		EndpointType:    serviceEndpointCheckMarxSASTType,
		URLAttr:         "server_url",
		Description:     "Manages a Checkmarx SAST Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing Checkmarx SAST Service Connection within Azure DevOps. The password is never returned by the API and is not exposed.",
		Attributes: map[string]rschema.Attribute{
			"server_url": rschema.StringAttribute{
				Required:    true,
				Description: "The URL of the Checkmarx SAST server.",
			},
			"username": rschema.StringAttribute{
				Required:    true,
				Description: "The username for authentication.",
			},
			"password": rschema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "The password for authentication.",
			},
			"team": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "The Checkmarx team.",
			},
			"preset": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "The Checkmarx preset.",
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"server_url": dschema.StringAttribute{
				Computed:    true,
				Description: "The URL of the Checkmarx SAST server.",
			},
			"username": dschema.StringAttribute{
				Computed:    true,
				Description: "The username used for authentication.",
			},
			"team": dschema.StringAttribute{
				Computed:    true,
				Description: "The Checkmarx team.",
			},
			"preset": dschema.StringAttribute{
				Computed:    true,
				Description: "The Checkmarx preset.",
			},
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			return endpointWire{
				URL:    converter.String(plan.str("server_url").ValueString()),
				Scheme: "UsernamePassword",
				Params: map[string]string{
					"username": plan.str("username").ValueString(),
					"password": plan.str("password").ValueString(),
					"preset":   plan.str("preset").ValueString(),
					"teams":    plan.str("team").ValueString(),
				},
			}, nil
		},
		Refresh: func(_ context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			state = state.refreshedParam(ep, "username", "username")
			state = state.refreshedParam(ep, "preset", "preset")
			state = state.refreshedParam(ep, "team", "teams")

			return state, nil
		},
		ImportValues: map[string]attr.Value{
			"team":   types.StringValue(""),
			"preset": types.StringValue(""),
		},
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			return config.with("username", endpointAuthParam(ep, "username")).with("team", endpointAuthParam(ep, "teams")).with("preset", endpointAuthParam(ep, "preset")), nil
		},
	}
}
