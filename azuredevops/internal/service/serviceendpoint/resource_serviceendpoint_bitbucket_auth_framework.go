package serviceendpoint

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
)

// The three authentication schemes the Bitbucket Cloud endpoint type offers
// (GET _apis/serviceendpoint/types?type=bitbucket) and the names of their
// input descriptors.
const (
	seBitBucketSchemeUsernamePassword = "UsernamePassword"
	seBitBucketSchemeToken            = "Token"
	seBitBucketSchemeOAuth2           = "OAuth2"

	seBitBucketParamUsername        = "username"
	seBitBucketParamPassword        = "password"
	seBitBucketParamEmail           = "email"
	seBitBucketParamAPIToken        = "apitoken"
	seBitBucketParamConfigurationID = "ConfigurationId"

	seBitBucketDataDisplayName = "displayName"
	seBitBucketDataAvatarURL   = "avatarUrl"
)

// seBitBucketAuthorization builds the authorization block of the write from
// the plan. The scheme follows from which credentials are set: an OAuth
// configuration, an email with an API token, or the legacy username with a
// password. The schema validators guarantee one complete set.
func seBitBucketAuthorization(m endpointValues) (scheme string, params map[string]string, err error) {
	switch seBitBucketScheme(m) {
	case seBitBucketSchemeOAuth2:
		return seBitBucketSchemeOAuth2, map[string]string{seBitBucketParamConfigurationID: m.str("oauth_configuration_id").ValueString()}, nil
	case seBitBucketSchemeToken:
		return seBitBucketSchemeToken, map[string]string{
			seBitBucketParamEmail:    m.str("email").ValueString(),
			seBitBucketParamAPIToken: m.str("api_token").ValueString(),
		}, nil
	case seBitBucketSchemeUsernamePassword:
		return seBitBucketSchemeUsernamePassword, map[string]string{
			seBitBucketParamUsername: m.str("username").ValueString(),
			seBitBucketParamPassword: m.str("password").ValueString(),
		}, nil
	}
	return "", nil, fmt.Errorf("no credentials set: provide oauth_configuration_id, email with api_token, or username with password")
}

func seBitBucketScheme(m endpointValues) string {
	switch {
	case seBitBucketHas(m.str("oauth_configuration_id")):
		return seBitBucketSchemeOAuth2
	case seBitBucketHas(m.str("email")) || seBitBucketHas(m.str("api_token")):
		return seBitBucketSchemeToken
	case seBitBucketHas(m.str("username")) || seBitBucketHas(m.str("password")):
		return seBitBucketSchemeUsernamePassword
	}
	return ""
}

func seBitBucketHas(v types.String) bool { return !v.IsNull() && !v.IsUnknown() }

// seBitBucketApplyRead copies what the API returns for the endpoint into the
// model. Secrets (password, api_token) are never returned and keep their state
// value; a credential the API does not return keeps its state value too.
func seBitBucketApplyRead(m endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, string) {
	scheme := seBitBucketSchemeUsernamePassword
	if ep.Authorization != nil {
		if ep.Authorization.Scheme != nil {
			scheme = *ep.Authorization.Scheme
		}
		if p := ep.Authorization.Parameters; p != nil {
			if v, ok := (*p)[seBitBucketParamUsername]; ok {
				m = m.with("username", types.StringValue(v))
			}
			if v, ok := (*p)[seBitBucketParamEmail]; ok {
				m = m.with("email", types.StringValue(v))
			}
			if v, ok := (*p)[seBitBucketParamConfigurationID]; ok {
				m = m.with("oauth_configuration_id", types.StringValue(v))
			}
		}
	}
	displayName, avatarURL := seBitBucketOwnerData(ep)
	return m.with("display_name", displayName).with("avatar_url", avatarURL), scheme
}

func seBitBucketOwnerData(ep *serviceendpoint.ServiceEndpoint) (displayName, avatarURL types.String) {
	displayName, avatarURL = types.StringValue(""), types.StringValue("")
	if ep == nil || ep.Data == nil {
		return displayName, avatarURL
	}
	if v, ok := (*ep.Data)[seBitBucketDataDisplayName]; ok {
		displayName = types.StringValue(v)
	}
	if v, ok := (*ep.Data)[seBitBucketDataAvatarURL]; ok {
		avatarURL = types.StringValue(v)
	}
	return displayName, avatarURL
}

// seBitBucketCredentialsValidator requires exactly one complete credential set:
// username with password, email with api_token, or oauth_configuration_id.
type seBitBucketCredentialsValidator struct{}

func (seBitBucketCredentialsValidator) Description(_ context.Context) string {
	return "exactly one of: username with password, email with api_token, or oauth_configuration_id"
}

func (v seBitBucketCredentialsValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (seBitBucketCredentialsValidator) ValidateResource(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	cfg, diags := loadEndpointValues(ctx, req.Config)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// A value that is not known yet counts as given: the plan cannot tell more.
	given := func(v types.String) bool { return !v.IsNull() }
	groups := []struct {
		name    string
		members []seBitBucketMember
	}{
		{"username and password", []seBitBucketMember{{"username", cfg.str("username")}, {"password", cfg.str("password")}}},
		{"email and api_token", []seBitBucketMember{{"email", cfg.str("email")}, {"api_token", cfg.str("api_token")}}},
		{"oauth_configuration_id", []seBitBucketMember{{"oauth_configuration_id", cfg.str("oauth_configuration_id")}}},
	}

	var used []string
	for _, g := range groups {
		touched := false
		for _, m := range g.members {
			touched = touched || given(m.value)
		}
		if !touched {
			continue
		}
		used = append(used, g.name)
		for _, m := range g.members {
			if !given(m.value) {
				resp.Diagnostics.AddAttributeError(path.Root(m.name), "Incomplete credentials",
					fmt.Sprintf("%s must be set together; %s is missing.", g.name, m.name))
			}
		}
	}
	switch {
	case len(used) == 0:
		resp.Diagnostics.AddError("Missing credentials",
			"Set exactly one of: username with password, email with api_token, or oauth_configuration_id.")
	case len(used) > 1:
		resp.Diagnostics.AddError("Conflicting credentials",
			fmt.Sprintf("Only one credential set may be given, found: %s.", strings.Join(used, "; ")))
	}

	if seBitBucketHas(cfg.str("oauth_configuration_id")) {
		if _, err := uuid.Parse(cfg.str("oauth_configuration_id").ValueString()); err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("oauth_configuration_id"), "Invalid OAuth configuration ID",
				fmt.Sprintf("%q is not a UUID.", cfg.str("oauth_configuration_id").ValueString()))
		}
	}
}

type seBitBucketMember struct {
	name  string
	value types.String
}

