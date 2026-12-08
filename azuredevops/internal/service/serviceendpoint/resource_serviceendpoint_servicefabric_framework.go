package serviceendpoint

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// serviceEndpointServiceFabricType is the Azure DevOps endpoint type of a Service Fabric service connection.
const serviceEndpointServiceFabricType = "servicefabric"

// NewServiceEndpointServiceFabricResource returns the betterado_serviceendpoint_servicefabric resource.
func NewServiceEndpointServiceFabricResource() resource.Resource {
	return newEndpointResource(serviceEndpointServiceFabricSpec())
}

// NewServiceEndpointServiceFabricDataSource returns the betterado_serviceendpoint_servicefabric data source.
func NewServiceEndpointServiceFabricDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointServiceFabricSpec())
}

func serviceEndpointServiceFabricSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "servicefabric",
		EndpointType:    serviceEndpointServiceFabricType,
		URLAttr:         "cluster_endpoint",
		Description:     "Manages a Service Fabric Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing Service Fabric Service Connection within Azure DevOps. Certificates and passwords are never returned by the API and are not exposed.",
		Attributes: map[string]rschema.Attribute{
			"cluster_endpoint": rschema.StringAttribute{
				Required:    true,
				Description: "Client connection endpoint for the cluster (prefix with 'tcp://').",
			},
		},
		Blocks: map[string]rschema.Block{
			"certificate": rschema.ListNestedBlock{
				Description: "Certificate authentication block.",
				Validators:  []validator.List{listvalidator.SizeAtMost(1)},
				NestedObject: rschema.NestedBlockObject{
					Attributes: map[string]rschema.Attribute{
						"server_certificate_lookup": rschema.StringAttribute{
							Required:    true,
							Description: "Server certificate lookup method (Thumbprint or CommonName).",
							Validators: []validator.String{
								stringvalidator.OneOf(seServiceFabricLookupThumbprint, seServiceFabricLookupCommonName),
							},
						},
						"server_certificate_thumbprint": rschema.StringAttribute{
							Optional:    true,
							Description: "The thumbprint(s) of the cluster's certificate(s).",
						},
						"server_certificate_common_name": rschema.StringAttribute{
							Optional:    true,
							Description: "The common name(s) of the cluster's certificate(s).",
						},
						"client_certificate": rschema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "Base64 encoding of the cluster's client certificate file.",
						},
						"client_certificate_password": rschema.StringAttribute{
							Optional:    true,
							Sensitive:   true,
							Description: "Password for the certificate.",
						},
					},
				},
			},
			"azure_active_directory": rschema.ListNestedBlock{
				Description: "Azure Active Directory authentication block.",
				Validators:  []validator.List{listvalidator.SizeAtMost(1)},
				NestedObject: rschema.NestedBlockObject{
					Attributes: map[string]rschema.Attribute{
						"server_certificate_lookup": rschema.StringAttribute{
							Required:    true,
							Description: "Server certificate lookup method (Thumbprint or CommonName).",
							Validators: []validator.String{
								stringvalidator.OneOf(seServiceFabricLookupThumbprint, seServiceFabricLookupCommonName),
							},
						},
						"server_certificate_thumbprint": rschema.StringAttribute{
							Optional:    true,
							Description: "The thumbprint(s) of the cluster's certificate(s).",
						},
						"server_certificate_common_name": rschema.StringAttribute{
							Optional:    true,
							Description: "The common name(s) of the cluster's certificate(s).",
						},
						"username": rschema.StringAttribute{
							Required:    true,
							Description: "Specify an Azure Active Directory account.",
						},
						"password": rschema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "Password for the Azure Active Directory account.",
						},
					},
				},
			},
			"none": rschema.ListNestedBlock{
				Description: "No-authentication block.",
				Validators:  []validator.List{listvalidator.SizeAtMost(1)},
				NestedObject: rschema.NestedBlockObject{
					Attributes: map[string]rschema.Attribute{
						"unsecured": rschema.BoolAttribute{
							Optional:    true,
							Computed:    true,
							Default:     booldefault.StaticBool(false),
							Description: "Skip using windows security for authentication.",
						},
						"cluster_spn": rschema.StringAttribute{
							Optional:    true,
							Description: "Fully qualified domain SPN for gMSA account.",
						},
					},
				},
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"cluster_endpoint": dschema.StringAttribute{
				Computed:    true,
				Description: "Client connection endpoint for the cluster.",
			},
			"authorization": dschema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Specifies the authorization scheme (Certificate, UsernamePassword or None).",
			},
			"server_certificate_lookup": dschema.StringAttribute{
				Computed:    true,
				Description: "How the cluster's server certificate is looked up (Thumbprint or CommonName); empty for the None scheme.",
			},
			"server_certificate_thumbprint": dschema.StringAttribute{
				Computed:    true,
				Description: "The thumbprint(s) of the cluster's certificate(s).",
			},
			"server_certificate_common_name": dschema.StringAttribute{
				Computed:    true,
				Description: "The common name(s) of the cluster's certificate(s).",
			},
			"username": dschema.StringAttribute{
				Computed:    true,
				Description: "The Azure Active Directory account of the UsernamePassword scheme.",
			},
			"unsecured": dschema.BoolAttribute{
				Computed:    true,
				Description: "Whether the None scheme skips using windows security for authentication.",
			},
			"cluster_spn": dschema.StringAttribute{
				Computed:    true,
				Description: "Fully qualified domain SPN for the gMSA account of the None scheme.",
			},
		},
		ConfigValidators: func() []resource.ConfigValidator {
			return []resource.ConfigValidator{seServiceFabricAuthValidator{}}
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			wire := endpointWire{URL: converter.String(plan.str("cluster_endpoint").ValueString())}
			if cert, ok := plan.first("certificate"); ok {
				params := seServiceFabricBuildCertLookupParams(
					cert.str("server_certificate_lookup").ValueString(),
					cert.str("server_certificate_thumbprint").ValueString(),
					cert.str("server_certificate_common_name").ValueString(),
				)
				params["certificate"] = cert.str("client_certificate").ValueString()
				params["certificatepassword"] = cert.str("client_certificate_password").ValueString()
				wire.Scheme, wire.Params = "Certificate", params
				return wire, nil
			}
			if aad, ok := plan.first("azure_active_directory"); ok {
				params := seServiceFabricBuildCertLookupParams(
					aad.str("server_certificate_lookup").ValueString(),
					aad.str("server_certificate_thumbprint").ValueString(),
					aad.str("server_certificate_common_name").ValueString(),
				)
				params["username"] = aad.str("username").ValueString()
				params["password"] = aad.str("password").ValueString()
				wire.Scheme, wire.Params = "UsernamePassword", params
				return wire, nil
			}
			if none, ok := plan.first("none"); ok {
				wire.Scheme = "None"
				wire.Params = map[string]string{
					"Unsecured":  strconv.FormatBool(none.boolean("unsecured").ValueBool()),
					"ClusterSpn": none.str("cluster_spn").ValueString(),
				}
				return wire, nil
			}
			return endpointWire{}, expandError(fmt.Errorf("one of certificate, azure_active_directory, or none blocks must be specified"))
		},
		Refresh: func(_ context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			return seServiceFabricApplyReadAuth(state, ep, responseScheme(ep)), nil
		},
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			unsecured, err := strconv.ParseBool(seServiceFabricParamValue(ep, "Unsecured").ValueString())
			if err != nil {
				// absent or malformed: the service connection is not unsecured
				unsecured = false
			}
			return config.
				with("server_certificate_lookup", seServiceFabricParamValue(ep, "certLookup")).
				with("server_certificate_thumbprint", seServiceFabricParamValue(ep, "servercertthumbprint")).
				with("server_certificate_common_name", seServiceFabricParamValue(ep, "servercertcommonname")).
				with("username", seServiceFabricParamValue(ep, "username")).
				with("cluster_spn", seServiceFabricParamValue(ep, "ClusterSpn")).
				with("unsecured", types.BoolValue(unsecured)), nil
		},
	}
}

func seServiceFabricBuildCertLookupParams(lookup, thumbprint, commonName string) map[string]string {
	params := map[string]string{"certLookup": lookup}
	switch lookup {
	case "Thumbprint":
		params["servercertthumbprint"] = thumbprint
	case "CommonName":
		params["servercertcommonname"] = commonName
	}
	return params
}

// seServiceFabricParamValue returns an authorization parameter as a string, empty when absent.
func seServiceFabricParamValue(ep *serviceendpoint.ServiceEndpoint, name string) types.String {
	v, _ := seServiceFabricAuthParam(ep, name)
	return types.StringValue(v)
}
