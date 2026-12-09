package serviceendpoint

import (
	"context"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	// serviceEndpointSubversionType is the endpoint type of a Subversion connection.
	serviceEndpointSubversionType = "subversion"
	// Data entries of a Subversion endpoint.
	serviceEndpointSubversionAcceptKey = "acceptUntrustedCerts"
	serviceEndpointSubversionRealmKey  = "realmName"
)

// NewServiceEndpointSubversionResource returns the betterado_serviceendpoint_subversion resource.
func NewServiceEndpointSubversionResource() resource.Resource {
	return newEndpointResource(serviceEndpointSubversionSpec())
}

// NewServiceEndpointSubversionDataSource returns the betterado_serviceendpoint_subversion data source.
func NewServiceEndpointSubversionDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointSubversionSpec())
}

func serviceEndpointSubversionSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "subversion",
		EndpointType:    serviceEndpointSubversionType,
		DataType:        serviceEndpointSubversionType,
		Description:     "Manages a Subversion Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing Subversion Service Connection within Azure DevOps. The password and token are never returned by the API and are not exposed.",
		Common:          endpointCommon{DescriptionText: seFeedRepoDescriptionText, AuthorizationDescription: "The authorization scheme the service recorded (`UsernamePassword`)."},
		Style:           feedRepoStyle(),
		Attributes: map[string]rschema.Attribute{
			"url": rschema.StringAttribute{
				Required:    true,
				Description: "The Subversion repository URL, for instance `https://svnserver/repo` or `svn://svnserver:3690/repositories/myrepo`. For an additional connection used for Subversion externals, the scheme, host and port only.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"accept_untrusted_certs": rschema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Accept self-signed SSL server certificates without installing them (the `--trust-server-cert` option of `svn`). Defaults to `false`.",
			},
			"realm_name": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "The realm name, the authentication namespace the Subversion repository uses to pick an identity database. Required by the service when the connection is an additional one for Subversion externals.",
			},
			"username": rschema.StringAttribute{
				Required:    true,
				Description: "The username to connect with.",
			},
			"password": rschema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "The password to connect with. The API never returns it, so it is null after an import.",
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"url": dschema.StringAttribute{
				Computed:    true,
				Description: "The Subversion repository URL.",
			},
			"accept_untrusted_certs": dschema.BoolAttribute{
				Computed:    true,
				Description: "Whether self-signed SSL server certificates are accepted.",
			},
			"realm_name": dschema.StringAttribute{
				Computed:    true,
				Description: "The realm name.",
			},
			"username": dschema.StringAttribute{
				Computed:    true,
				Description: "The username used for authentication.",
			},
			"authorization": dschema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Specifies the authorization scheme (`UsernamePassword`).",
			},
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			return endpointWire{
				URL:    converter.String(plan.str("url").ValueString()),
				Scheme: seFeedRepoSchemeUsernamePassword,
				Params: map[string]string{
					"username": plan.str("username").ValueString(),
					"password": plan.str("password").ValueString(),
				},
				Data: map[string]string{
					serviceEndpointSubversionAcceptKey: strconv.FormatBool(plan.boolean("accept_untrusted_certs").ValueBool()),
					serviceEndpointSubversionRealmKey:  plan.str("realm_name").ValueString(),
				},
			}, nil
		},
		WriteState: feedRepoWriteState,
		Refresh: func(_ context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			return state.
				with("accept_untrusted_certs", types.BoolValue(strings.EqualFold(seFeedRepoReadData(ep, serviceEndpointSubversionAcceptKey).ValueString(), "true"))).
				with("realm_name", types.StringValue(seFeedRepoReadData(ep, serviceEndpointSubversionRealmKey).ValueString())).
				with("username", seFeedRepoReadParam(ep, "username")), nil
		},
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			return config.
				with("accept_untrusted_certs", types.BoolValue(strings.EqualFold(endpointDataValue(ep, serviceEndpointSubversionAcceptKey).ValueString(), "true"))).
				with("realm_name", endpointDataValue(ep, serviceEndpointSubversionRealmKey)).
				with("username", endpointAuthParam(ep, "username")), nil
		},
	}
}
