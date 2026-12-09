package serviceendpoint

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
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

const (
	seExternalTFSType        = "externaltfs"
	seExternalTFSSchemeToken = "Token"
	seExternalTFSSchemeBasic = "UsernamePassword"
	seExternalTFSParamToken  = "apitoken"
	seExternalTFSParamUser   = "username"
	seExternalTFSParamSecret = "password"
	seExternalTFSBlockPAT    = "auth_personal"
	seExternalTFSBlockBasic  = "auth_basic"
)

// NewServiceEndpointExternalTFSResource returns the betterado_serviceendpoint_externaltfs resource.
func NewServiceEndpointExternalTFSResource() resource.Resource {
	return newEndpointResource(serviceEndpointExternalTFSSpec())
}

// NewServiceEndpointExternalTFSDataSource returns the betterado_serviceendpoint_externaltfs data source.
func NewServiceEndpointExternalTFSDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointExternalTFSSpec())
}

func serviceEndpointExternalTFSSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "externaltfs",
		EndpointType:    seExternalTFSType,
		URLAttr:         "connection_url",
		DataType:        seExternalTFSType,
		Description:     "Manages an External TFS Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing External TFS (Azure DevOps Server or Azure Repos) Service Connection within Azure DevOps. The token and password are never returned by the API and are not exposed.",
		Style:           endpointStyle{ParseProject: projectForEveryOp(parseProjectInBuild("Invalid service endpoint configuration")), ParseID: sameForEveryOp(parseWithQuotedError("Invalid service endpoint ID")), NoIDDetail: "The API returned no service endpoint ID.", DeleteToleratesGone: false},
		Attributes: map[string]rschema.Attribute{
			"connection_url": rschema.StringAttribute{
				Required:    true,
				Description: "URL of the Azure DevOps organization or the TFS Project Collection to connect to.",
			},
		},
		Blocks: map[string]rschema.Block{
			seExternalTFSBlockPAT: rschema.ListNestedBlock{
				Description: "Personal access token authentication. Exactly one of auth_personal and auth_basic is required.",
				Validators:  []validator.List{listvalidator.SizeAtMost(1)},
				NestedObject: rschema.NestedBlockObject{
					Attributes: map[string]rschema.Attribute{
						"personal_access_token": rschema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "Personal access tokens are applicable only for connections targeting Azure DevOps organization or TFS 2017 (and higher).",
						},
					},
				},
			},
			seExternalTFSBlockBasic: rschema.ListNestedBlock{
				Description: "Username and password authentication. Exactly one of auth_personal and auth_basic is required.",
				Validators:  []validator.List{listvalidator.SizeAtMost(1)},
				NestedObject: rschema.NestedBlockObject{
					Attributes: map[string]rschema.Attribute{
						"username": rschema.StringAttribute{
							Required:    true,
							Description: "The user name used to connect to the Azure DevOps organization or TFS server.",
						},
						"password": rschema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "The password used to connect. The API never returns it, so it is not refreshed from the service.",
						},
					},
				},
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"connection_url": dschema.StringAttribute{
				Computed:    true,
				Description: "URL of the Azure DevOps organization or the TFS Project Collection the connection targets.",
			},
		},
		ValidateConfig: func(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
			var personal, basic types.List
			resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(seExternalTFSBlockPAT), &personal)...)
			resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(seExternalTFSBlockBasic), &basic)...)
			if resp.Diagnostics.HasError() || personal.IsUnknown() || basic.IsUnknown() {
				return
			}
			if n := len(personal.Elements()) + len(basic.Elements()); n != 1 {
				resp.Diagnostics.AddError(
					"Invalid authentication configuration",
					fmt.Sprintf("Exactly one of the %s and %s blocks must be set, got %d.", seExternalTFSBlockPAT, seExternalTFSBlockBasic, n),
				)
			}
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			wire := endpointWire{URL: converter.String(plan.str("connection_url").ValueString())}
			personal, basic := plan.elements(seExternalTFSBlockPAT), plan.elements(seExternalTFSBlockBasic)
			switch {
			case len(personal) == 1 && len(basic) == 0:
				first, _ := plan.first(seExternalTFSBlockPAT)
				wire.Scheme = seExternalTFSSchemeToken
				wire.Params = map[string]string{seExternalTFSParamToken: first.str("personal_access_token").ValueString()}
			case len(basic) == 1 && len(personal) == 0:
				first, _ := plan.first(seExternalTFSBlockBasic)
				wire.Scheme = seExternalTFSSchemeBasic
				wire.Params = map[string]string{
					seExternalTFSParamUser:   first.str("username").ValueString(),
					seExternalTFSParamSecret: first.str("password").ValueString(),
				}
			default:
				var diags diag.Diagnostics
				diags.AddError("Invalid service endpoint configuration",
					fmt.Sprintf("exactly one of the %s and %s blocks must be set", seExternalTFSBlockPAT, seExternalTFSBlockBasic))
				return wire, diags
			}
			return wire, nil
		},
		Refresh: func(_ context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			return seExternalTFSApplyAuth(state, ep, responseScheme(ep)), nil
		},
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			return config, nil
		},
	}
}

// seExternalTFSApplyAuth fills the authentication block of the scheme the service reports and empties the other.
// The service never returns the token or the password: they are kept from state.
func seExternalTFSApplyAuth(state endpointValues, ep *serviceendpoint.ServiceEndpoint, scheme string) endpointValues {
	blockTypes := serviceEndpointExternalTFSSpec().resourceAttrTypes()
	elemOf := func(name string) types.ObjectType {
		return blockTypes[name].(types.ListType).ElemType.(types.ObjectType)
	}
	emptyList := func(name string) attr.Value { return types.ListValueMust(elemOf(name), []attr.Value{}) }
	switch scheme {
	case seExternalTFSSchemeBasic:
		password := types.StringNull()
		if prior, ok := state.first(seExternalTFSBlockBasic); ok {
			password = prior.str("password")
		}
		username := types.StringNull()
		if u, ok := responseParam(ep, seExternalTFSParamUser); ok {
			username = types.StringValue(u)
		}
		basic := types.ObjectValueMust(elemOf(seExternalTFSBlockBasic).AttrTypes, map[string]attr.Value{"username": username, "password": password})
		return state.
			with(seExternalTFSBlockBasic, types.ListValueMust(elemOf(seExternalTFSBlockBasic), []attr.Value{basic})).
			with(seExternalTFSBlockPAT, emptyList(seExternalTFSBlockPAT))
	case seExternalTFSSchemeToken:
		if state.list(seExternalTFSBlockPAT).IsNull() {
			state = state.with(seExternalTFSBlockPAT, emptyList(seExternalTFSBlockPAT))
		}
		return state.with(seExternalTFSBlockBasic, emptyList(seExternalTFSBlockBasic))
	}
	return state
}
