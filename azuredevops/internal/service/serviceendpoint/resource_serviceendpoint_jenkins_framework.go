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

// serviceEndpointJenkinsType is the Azure DevOps endpoint type of a Jenkins
// service connection.
const serviceEndpointJenkinsType = "Jenkins"

// NewServiceEndpointJenkinsResource returns the betterado_serviceendpoint_jenkins resource.
func NewServiceEndpointJenkinsResource() resource.Resource {
	return newEndpointResource(serviceEndpointJenkinsSpec())
}

// NewServiceEndpointJenkinsDataSource returns the betterado_serviceendpoint_jenkins data source.
func NewServiceEndpointJenkinsDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointJenkinsSpec())
}

func serviceEndpointJenkinsSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "jenkins",
		EndpointType:    serviceEndpointJenkinsType,
		Description:     "Manages a Jenkins Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing Jenkins Service Connection within Azure DevOps. The password is never returned by the API and is not exposed.",
		Attributes: map[string]rschema.Attribute{
			"url": rschema.StringAttribute{
				Required:    true,
				Description: "Url for the Jenkins Repository.",
			},
			"username": rschema.StringAttribute{
				Required:    true,
				Description: "The Jenkins user name.",
			},
			"password": rschema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "The Jenkins password.",
			},
			"accept_untrusted_certs": rschema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Allows the Jenkins clients to accept self-signed SSL server certificates without installing them into the TFS service role and/or Build Agent computers.",
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"url": dschema.StringAttribute{
				Computed:    true,
				Description: "The Jenkins server URL.",
			},
			"username": dschema.StringAttribute{
				Computed:    true,
				Description: "The Jenkins user name.",
			},
			"accept_untrusted_certs": dschema.BoolAttribute{
				Computed:    true,
				Description: "Whether the Jenkins clients accept self-signed SSL server certificates.",
			},
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			return endpointWire{
				URL:    converter.String(plan.str("url").ValueString()),
				Scheme: "UsernamePassword",
				Params: map[string]string{
					"username": plan.str("username").ValueString(),
					"password": plan.str("password").ValueString(),
				},
				Data: map[string]string{
					"AcceptUntrustedCerts": strconv.FormatBool(plan.boolean("accept_untrusted_certs").ValueBool()),
				},
			}, nil
		},
		Refresh: func(_ context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			state = state.refreshedParam(ep, "username", "username")
			if raw, ok := responseData(ep, "AcceptUntrustedCerts"); ok {
				if b, err := strconv.ParseBool(raw); err == nil {
					state = state.with("accept_untrusted_certs", types.BoolValue(b))
				}
			}
			return state, nil
		},
		ImportValues: map[string]attr.Value{"accept_untrusted_certs": types.BoolValue(false)},
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			var diags diag.Diagnostics
			// The service omits AcceptUntrustedCerts when it was never set: the
			// resource's default, false, applies.
			acceptUntrusted := false
			if raw := endpointDataValue(ep, "AcceptUntrustedCerts").ValueString(); raw != "" {
				parsed, err := strconv.ParseBool(raw)
				if err != nil {
					diags.AddError("Error reading service endpoint",
						"the AcceptUntrustedCerts value "+strconv.Quote(raw)+" returned by the service is not a boolean")
					return config, diags
				}
				acceptUntrusted = parsed
			}
			return config.
				with("username", endpointAuthParam(ep, "username")).
				with("accept_untrusted_certs", types.BoolValue(acceptUntrusted)), diags
		},
	}
}
