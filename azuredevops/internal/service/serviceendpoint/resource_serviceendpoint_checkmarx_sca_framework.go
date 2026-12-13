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

// serviceEndpointCheckMarxSCAType is the endpoint type contributed by the
// Checkmarx SCA marketplace extension.
const serviceEndpointCheckMarxSCAType = "SCA-Endpoint"

// NewServiceEndpointCheckMarxSCAResource returns the betterado_serviceendpoint_checkmarx_sca resource.
func NewServiceEndpointCheckMarxSCAResource() resource.Resource {
	return newEndpointResource(serviceEndpointCheckMarxSCASpec())
}

// NewServiceEndpointCheckMarxSCADataSource returns the betterado_serviceendpoint_checkmarx_sca data source.
func NewServiceEndpointCheckMarxSCADataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointCheckMarxSCASpec())
}

func serviceEndpointCheckMarxSCASpec() endpointSpec {
	return endpointSpec{
		TypeName:        "checkmarx_sca",
		EndpointType:    serviceEndpointCheckMarxSCAType,
		URLAttr:         "server_url",
		Description:     "Manages a Checkmarx SCA Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing Checkmarx SCA Service Connection within Azure DevOps. The password is never returned by the API and is not exposed.",
		Attributes: map[string]rschema.Attribute{
			"server_url": rschema.StringAttribute{
				Required:    true,
				Description: "The URL of the Checkmarx SCA server.",
			},
			"access_control_url": rschema.StringAttribute{
				Required:    true,
				Description: "The access control URL for Checkmarx SCA.",
			},
			"web_app_url": rschema.StringAttribute{
				Required:    true,
				Description: "The web application URL for Checkmarx SCA.",
			},
			"account": rschema.StringAttribute{
				Required:    true,
				Description: "The Checkmarx SCA account (tenant).",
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
				Description: "The Checkmarx SCA team.",
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"server_url": dschema.StringAttribute{
				Computed:    true,
				Description: "The URL of the Checkmarx SCA server.",
			},
			"access_control_url": dschema.StringAttribute{
				Computed:    true,
				Description: "The access control URL for Checkmarx SCA.",
			},
			"web_app_url": dschema.StringAttribute{
				Computed:    true,
				Description: "The web application URL for Checkmarx SCA.",
			},
			"account": dschema.StringAttribute{
				Computed:    true,
				Description: "The Checkmarx SCA account (tenant).",
			},
			"username": dschema.StringAttribute{
				Computed:    true,
				Description: "The username used for authentication.",
			},
			"team": dschema.StringAttribute{
				Computed:    true,
				Description: "The Checkmarx SCA team.",
			},
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			return endpointWire{
				URL:    converter.String(plan.str("server_url").ValueString()),
				Scheme: "UsernamePassword",
				Params: map[string]string{
					"username": plan.str("username").ValueString(),
					"password": plan.str("password").ValueString(),
				},
				Data: map[string]string{
					"dependencyAccessControlURL": plan.str("access_control_url").ValueString(),
					"dependencyTenant":           plan.str("account").ValueString(),
					"dependencyWebAppURL":        plan.str("web_app_url").ValueString(),
					"teams":                      plan.str("team").ValueString(),
				},
			}, nil
		},
		Refresh: func(_ context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			state = state.refreshedParam(ep, "username", "username")
			state = state.refreshedData(ep, "access_control_url", "dependencyAccessControlURL")
			state = state.refreshedData(ep, "web_app_url", "dependencyWebAppURL")
			state = state.refreshedData(ep, "account", "dependencyTenant")
			state = state.refreshedData(ep, "team", "teams")

			return state, nil
		},
		ImportValues: map[string]attr.Value{
			"team": types.StringValue(""),
		},
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			return config.with("access_control_url", endpointDataValue(ep, "dependencyAccessControlURL")).with("web_app_url", endpointDataValue(ep, "dependencyWebAppURL")).with("account", endpointDataValue(ep, "dependencyTenant")).with("team", endpointDataValue(ep, "teams")).with("username", endpointAuthParam(ep, "username")), nil
		},
	}
}
