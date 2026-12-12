package serviceendpoint

import (
	"context"
	"fmt"
	"strconv"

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

// serviceEndpointOpenshiftType is the endpoint type contributed by the OpenShift
// marketplace extension.
const serviceEndpointOpenshiftType = "openshift"

// NewServiceEndpointOpenshiftResource returns the betterado_serviceendpoint_openshift resource.
func NewServiceEndpointOpenshiftResource() resource.Resource {
	return newEndpointResource(serviceEndpointOpenshiftSpec())
}

// NewServiceEndpointOpenshiftDataSource returns the betterado_serviceendpoint_openshift data source.
func NewServiceEndpointOpenshiftDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointOpenshiftSpec())
}

func serviceEndpointOpenshiftSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "openshift",
		EndpointType:    serviceEndpointOpenshiftType,
		URLAttr:         "server_url",
		Description:     "Manages an OpenShift Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing OpenShift Service Connection within Azure DevOps. The password, token and kubeconfig are never returned by the API and are not exposed.",
		Attributes: map[string]rschema.Attribute{
			"server_url": rschema.StringAttribute{
				Optional:    true,
				Description: "The OpenShift server URL.",
			},
			"accept_untrusted_certs": rschema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Whether to accept untrusted certificates.",
			},
			"certificate_authority_file": rschema.StringAttribute{
				Optional:    true,
				Description: "The certificate authority file path.",
			},
		},
		Blocks: map[string]rschema.Block{
			"auth_basic": rschema.ListNestedBlock{
				Description: "Basic authentication block.",
				NestedObject: rschema.NestedBlockObject{
					Attributes: map[string]rschema.Attribute{
						"username": rschema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "The username.",
						},
						"password": rschema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "The password.",
						},
					},
				},
			},
			"auth_token": rschema.ListNestedBlock{
				Description: "Token authentication block.",
				NestedObject: rschema.NestedBlockObject{
					Attributes: map[string]rschema.Attribute{
						"token": rschema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "The token.",
						},
					},
				},
			},
			"auth_none": rschema.ListNestedBlock{
				Description: "No authentication block.",
				NestedObject: rschema.NestedBlockObject{
					Attributes: map[string]rschema.Attribute{
						"kube_config": rschema.StringAttribute{
							Optional:    true,
							Sensitive:   true,
							Description: "The kubeconfig.",
						},
					},
				},
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"server_url": dschema.StringAttribute{
				Computed:    true,
				Description: "The OpenShift server URL.",
			},
			"accept_untrusted_certs": dschema.BoolAttribute{
				Computed:    true,
				Description: "Whether untrusted certificates are accepted.",
			},
			"certificate_authority_file": dschema.StringAttribute{
				Computed:    true,
				Description: "The certificate authority file path.",
			},
			"username": dschema.StringAttribute{
				Computed:    true,
				Description: "The username of a basic authentication endpoint; empty for other authorization schemes.",
			},
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			wire := endpointWire{URL: converter.String(plan.str("server_url").ValueString())}
			untrusted := fmt.Sprintf("%v", plan.boolean("accept_untrusted_certs").ValueBool())
			caFile := plan.str("certificate_authority_file")
			withCA := func(params map[string]string) map[string]string {
				if stringSet(caFile) {
					params["certificateAuthorityFile"] = caFile.ValueString()
				}
				return params
			}
			if basic, ok := plan.first("auth_basic"); ok {
				wire.Scheme = "UsernamePassword"
				wire.Params = withCA(map[string]string{
					"username":             basic.str("username").ValueString(),
					"password":             basic.str("password").ValueString(),
					"acceptUntrustedCerts": untrusted,
				})
				return wire, nil
			}
			if token, ok := plan.first("auth_token"); ok {
				wire.Scheme = "Token"
				wire.Params = withCA(map[string]string{
					"apitoken":             token.str("token").ValueString(),
					"acceptUntrustedCerts": untrusted,
				})
				return wire, nil
			}
			wire.Scheme = "None"
			wire.Params = map[string]string{}
			if none, ok := plan.first("auth_none"); ok && !none.str("kube_config").IsNull() {
				wire.Params["kubeConfig"] = none.str("kube_config").ValueString()
			}
			return wire, nil
		},
		Refresh: func(_ context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			var diags diag.Diagnostics
			if raw, ok := responseParam(ep, "acceptUntrustedCerts"); ok {
				b, err := strconv.ParseBool(raw)
				if err != nil {
					id := "unknown"
					if ep.Id != nil {
						id = ep.Id.String()
					}
					diags.AddError("Error reading service endpoint",
						fmt.Sprintf("service endpoint %s returned the unexpected acceptUntrustedCerts value %q: %v", id, raw, err))
					return state, diags
				}
				state = state.with("accept_untrusted_certs", types.BoolValue(b))
			}
			if untrusted := state.boolean("accept_untrusted_certs"); untrusted.IsNull() || untrusted.IsUnknown() {
				state = state.with("accept_untrusted_certs", types.BoolValue(false))
			}
			if v, _ := responseParam(ep, "certificateAuthorityFile"); v != "" {
				state = state.with("certificate_authority_file", types.StringValue(v))
			}
			return state, diags
		},
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			var diags diag.Diagnostics
			untrusted := false
			if raw := endpointAuthParam(ep, "acceptUntrustedCerts").ValueString(); raw != "" {
				parsed, err := strconv.ParseBool(raw)
				if err != nil {
					diags.AddError("Error reading service endpoint",
						fmt.Sprintf("service endpoint %s returned the unexpected acceptUntrustedCerts value %q: %s", ep.Id, raw, err))
					return config, diags
				}
				untrusted = parsed
			}
			return config.
				with("accept_untrusted_certs", types.BoolValue(untrusted)).
				with("certificate_authority_file", endpointAuthParam(ep, "certificateAuthorityFile")).
				with("username", endpointAuthParam(ep, "username")), diags
		},
	}
}
