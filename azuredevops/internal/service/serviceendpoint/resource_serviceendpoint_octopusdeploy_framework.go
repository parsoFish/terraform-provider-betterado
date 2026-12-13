package serviceendpoint

import (
	"context"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// serviceEndpointOctopusDeployType is the endpoint type contributed by the
// Octopus Deploy marketplace extension.
const serviceEndpointOctopusDeployType = "OctopusEndpoint"

// NewServiceEndpointOctopusDeployResource returns the betterado_serviceendpoint_octopusdeploy resource.
func NewServiceEndpointOctopusDeployResource() resource.Resource {
	return newEndpointResource(serviceEndpointOctopusDeploySpec())
}

// NewServiceEndpointOctopusDeployDataSource returns the betterado_serviceendpoint_octopusdeploy data source.
func NewServiceEndpointOctopusDeployDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointOctopusDeploySpec())
}

func serviceEndpointOctopusDeploySpec() endpointSpec {
	return endpointSpec{
		TypeName:        "octopusdeploy",
		EndpointType:    serviceEndpointOctopusDeployType,
		Description:     "Manages an Octopus Deploy Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing Octopus Deploy Service Connection within Azure DevOps. The API key is never returned by the API and is not exposed.",
		Attributes: map[string]rschema.Attribute{
			"url": rschema.StringAttribute{
				Required:    true,
				Description: "The Octopus Deploy server URL.",
			},
			"api_key": rschema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "The Octopus Deploy API key.",
			},
			"ignore_ssl_error": rschema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Whether to ignore SSL errors.",
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"url": dschema.StringAttribute{
				Computed:    true,
				Description: "The Octopus Deploy server URL.",
			},
			"ignore_ssl_error": dschema.BoolAttribute{
				Computed:    true,
				Description: "Whether SSL errors are ignored.",
			},
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			return endpointWire{
				URL:    converter.String(plan.str("url").ValueString()),
				Scheme: "Token",
				Params: map[string]string{
					"apitoken": plan.str("api_key").ValueString(),
				},
				Data: map[string]string{
					"ignoreSslErrors": strconv.FormatBool(plan.boolean("ignore_ssl_error").ValueBool()),
				},
			}, nil
		},
		Refresh: func(_ context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			if raw, ok := responseData(ep, "ignoreSslErrors"); ok && raw != "" {
				if b, err := strconv.ParseBool(raw); err == nil {
					state = state.with("ignore_ssl_error", types.BoolValue(b))
				}
			}
			return state, nil
		},
		ImportValues: map[string]attr.Value{
			"ignore_ssl_error": types.BoolValue(false),
		},
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			var diags diag.Diagnostics
			ignoreSSL := false
			if raw := endpointDataValue(ep, "ignoreSslErrors").ValueString(); raw != "" {
				parsed, err := strconv.ParseBool(raw)
				if err != nil {
					diags.AddError("Error reading service endpoint",
						"the ignoreSslErrors value "+strconv.Quote(raw)+" is not a boolean: "+err.Error())
					return config, diags
				}
				ignoreSSL = parsed
			}
			return config.with("ignore_ssl_error", types.BoolValue(ignoreSSL)), diags
		},
	}
}
