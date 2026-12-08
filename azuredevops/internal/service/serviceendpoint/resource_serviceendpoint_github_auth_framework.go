package serviceendpoint

import (
	"context"
	"fmt"
	"os"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The authentication schemes of the github endpoint type and the parameter
// names of each. The catalogue (GET _apis/serviceendpoint/types?type=github)
// names the OAuth scheme "OAuth2", but a create under that name is refused
// unless the request carries the AccessToken of a completed OAuth flow
// ("Authorization parameter 'AccessToken' must be supplied to complete OAuth
// flow"), which Terraform cannot supply. The legacy name "OAuth" with an empty
// AccessToken is accepted and is what the resource sends; both are read.
const (
	seGitHubSchemeToken             = "Token"
	seGitHubSchemeOAuth             = "OAuth"
	seGitHubSchemeOAuthV2           = "OAuth2"
	seGitHubSchemeInstallationToken = "InstallationToken"

	seGitHubParamAccessToken      = "AccessToken"
	seGitHubParamConfigurationID  = "ConfigurationId"
	seGitHubParamInstallationName = "installationName"

	// seGitHubPATEnvVar supplies the token of an auth_personal block that
	// leaves personal_access_token out.
	seGitHubPATEnvVar = "AZDO_GITHUB_SERVICE_CONNECTION_PAT"
)

// seGitHubAuthBlocks is the block half of the resource schema: the block
// spelling of the two authentication choices the flat attributes also offer.
func seGitHubAuthBlocks() map[string]rschema.Block {
	return map[string]rschema.Block{
		"auth_personal": rschema.ListNestedBlock{
			Description: "Personal access token authentication, as a block. Equivalent to the personal_access_token attribute. " +
				"When personal_access_token is left out, the AZDO_GITHUB_SERVICE_CONNECTION_PAT environment variable supplies the token.",
			Validators: []validator.List{listvalidator.SizeAtMost(1)},
			NestedObject: rschema.NestedBlockObject{
				Attributes: map[string]rschema.Attribute{
					"personal_access_token": rschema.StringAttribute{
						Optional:    true,
						Sensitive:   true,
						Description: "The GitHub personal access token.",
						Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
					},
				},
			},
		},
		"auth_oauth": rschema.ListNestedBlock{
			Description: "OAuth authentication, as a block. Equivalent to the oauth_configuration_id attribute.",
			Validators:  []validator.List{listvalidator.SizeAtMost(1)},
			NestedObject: rschema.NestedBlockObject{
				Attributes: map[string]rschema.Attribute{
					"oauth_configuration_id": rschema.StringAttribute{
						Required:    true,
						Description: "The OAuth configuration ID.",
						Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
					},
				},
			},
		},
	}
}

// ValidateConfig requires exactly one way of authenticating, so an empty
// config no longer creates an endpoint no scheme can accept, and keeps
// app_configuration_id with the installation scheme it belongs to.
func seGitHubValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var (
		pat, oauthID, installation, appConfig types.String
		authPersonal, authOAuth               types.List
	)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("personal_access_token"), &pat)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("oauth_configuration_id"), &oauthID)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("installation_name"), &installation)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("app_configuration_id"), &appConfig)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("auth_personal"), &authPersonal)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("auth_oauth"), &authOAuth)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// A value that is not known yet counts as configured: it can only be
	// judged at apply time.
	chosen := 0
	for _, s := range []types.String{pat, oauthID, installation} {
		if !s.IsNull() {
			chosen++
		}
	}
	for _, l := range []types.List{authPersonal, authOAuth} {
		if l.IsUnknown() || (!l.IsNull() && len(l.Elements()) > 0) {
			chosen++
		}
	}
	switch {
	case chosen == 0:
		resp.Diagnostics.AddError("Missing authentication",
			"Exactly one of personal_access_token, oauth_configuration_id, installation_name, "+
				"an auth_personal block or an auth_oauth block must be set.")
	case chosen > 1:
		resp.Diagnostics.AddError("Conflicting authentication",
			"Only one of personal_access_token, oauth_configuration_id, installation_name, "+
				"an auth_personal block or an auth_oauth block may be set.")
	}

	if !appConfig.IsNull() && installation.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("app_configuration_id"), "Missing installation_name",
			"app_configuration_id belongs to the GitHub App (InstallationToken) scheme and needs installation_name.")
	}

	resp.Diagnostics.Append(seGitHubValidateEnvPAT(ctx, authPersonal)...)
}

// seGitHubValidateEnvPAT reports an auth_personal block that has no token of
// its own while the environment supplies none either.
func seGitHubValidateEnvPAT(_ context.Context, authPersonal types.List) diag.Diagnostics {
	var diags diag.Diagnostics
	if authPersonal.IsNull() || authPersonal.IsUnknown() || len(authPersonal.Elements()) == 0 {
		return diags
	}
	for _, elem := range authPersonal.Elements() {
		block, ok := elem.(types.Object)
		if !ok {
			continue
		}
		if endpointValues(block.Attributes()).str("personal_access_token").IsNull() && os.Getenv(seGitHubPATEnvVar) == "" {
			diags.AddAttributeError(path.Root("auth_personal"), "Missing personal access token",
				fmt.Sprintf("Set personal_access_token in the auth_personal block, or the %s environment variable.", seGitHubPATEnvVar))
		}
	}
	return diags
}

// seGitHubBuildAuth derives the authentication scheme and its parameters from
// the planned model. The configuration has already been validated to hold
// exactly one choice; a model holding none is an error, not a silent
// fallback to a scheme that cannot work.
func seGitHubBuildAuth(m endpointValues) (scheme string, params map[string]string, err error) {
	if id := seGitHubOAuthID(m); id != "" {
		return seGitHubSchemeOAuth, map[string]string{
			seGitHubParamConfigurationID: id,
			seGitHubParamAccessToken:     "",
		}, nil
	}
	if token := seGitHubPAT(m); token != "" {
		return seGitHubSchemeToken, map[string]string{seGitHubParamAccessToken: token}, nil
	}
	if name := seGitHubKnownString(m.str("installation_name")); name != "" {
		params = map[string]string{seGitHubParamInstallationName: name}
		if id := seGitHubKnownString(m.str("app_configuration_id")); id != "" {
			params[seGitHubParamConfigurationID] = id
		}
		return seGitHubSchemeInstallationToken, params, nil
	}
	return "", nil, fmt.Errorf("no authentication is configured: set personal_access_token, oauth_configuration_id, installation_name, an auth_personal block or an auth_oauth block")
}

// seGitHubPAT is the token the configuration carries: the flat attribute, else the block's, else the environment.
func seGitHubPAT(m endpointValues) string {
	if t := seGitHubKnownString(m.str("personal_access_token")); t != "" {
		return t
	}
	if block, ok := m.first("auth_personal"); ok {
		if t := seGitHubKnownString(block.str("personal_access_token")); t != "" {
			return t
		}
		return os.Getenv(seGitHubPATEnvVar)
	}
	return ""
}

// seGitHubOAuthID is the OAuth configuration the configuration carries: the flat attribute, else the block's.
func seGitHubOAuthID(m endpointValues) string {
	if id := seGitHubKnownString(m.str("oauth_configuration_id")); id != "" {
		return id
	}
	if block, ok := m.first("auth_oauth"); ok {
		return seGitHubKnownString(block.str("oauth_configuration_id"))
	}
	return ""
}

func seGitHubKnownString(v types.String) string {
	if v.IsNull() || v.IsUnknown() {
		return ""
	}
	return v.ValueString()
}

// seGitHubApplyRead fills the attributes the scheme the service reports returns. The token is never returned.
func seGitHubApplyRead(state endpointValues, scheme string, params map[string]string) endpointValues {
	switch scheme {
	case seGitHubSchemeOAuth, seGitHubSchemeOAuthV2:
		id, ok := params[seGitHubParamConfigurationID]
		if !ok {
			return state
		}
		if _, inBlock := state.first("auth_oauth"); inBlock {
			elem := serviceEndpointGitHubSpec().resourceAttrTypes()["auth_oauth"].(types.ListType).ElemType.(types.ObjectType)
			return state.with("auth_oauth", types.ListValueMust(elem, []attr.Value{
				types.ObjectValueMust(elem.AttrTypes, map[string]attr.Value{"oauth_configuration_id": types.StringValue(id)}),
			}))
		}
		return state.with("oauth_configuration_id", types.StringValue(id))
	case seGitHubSchemeInstallationToken:
		if v, ok := params[seGitHubParamInstallationName]; ok {
			state = state.with("installation_name", types.StringValue(v))
		}
		if v, ok := params[seGitHubParamConfigurationID]; ok {
			state = state.with("app_configuration_id", types.StringValue(v))
		}
	}
	return state
}
