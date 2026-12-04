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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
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
func seBitBucketAuthorization(m *serviceEndpointBitBucketModel) (*serviceendpoint.EndpointAuthorization, error) {
	switch seBitBucketScheme(m) {
	case seBitBucketSchemeOAuth2:
		return &serviceendpoint.EndpointAuthorization{
			Scheme:     converter.String(seBitBucketSchemeOAuth2),
			Parameters: &map[string]string{seBitBucketParamConfigurationID: m.OAuthConfigurationID.ValueString()},
		}, nil
	case seBitBucketSchemeToken:
		return &serviceendpoint.EndpointAuthorization{
			Scheme: converter.String(seBitBucketSchemeToken),
			Parameters: &map[string]string{
				seBitBucketParamEmail:    m.Email.ValueString(),
				seBitBucketParamAPIToken: m.APIToken.ValueString(),
			},
		}, nil
	case seBitBucketSchemeUsernamePassword:
		return &serviceendpoint.EndpointAuthorization{
			Scheme: converter.String(seBitBucketSchemeUsernamePassword),
			Parameters: &map[string]string{
				seBitBucketParamUsername: m.Username.ValueString(),
				seBitBucketParamPassword: m.Password.ValueString(),
			},
		}, nil
	}
	return nil, fmt.Errorf("no credentials set: provide oauth_configuration_id, email with api_token, or username with password")
}

// seBitBucketScheme names the scheme the model's credentials select, or "" when none is set.
func seBitBucketScheme(m *serviceEndpointBitBucketModel) string {
	switch {
	case seBitBucketHas(m.OAuthConfigurationID):
		return seBitBucketSchemeOAuth2
	case seBitBucketHas(m.Email) || seBitBucketHas(m.APIToken):
		return seBitBucketSchemeToken
	case seBitBucketHas(m.Username) || seBitBucketHas(m.Password):
		return seBitBucketSchemeUsernamePassword
	}
	return ""
}

func seBitBucketHas(v types.String) bool { return !v.IsNull() && !v.IsUnknown() }

// seBitBucketApplyRead copies what the API returns for the endpoint into the
// model. Secrets (password, api_token) are never returned and keep their state
// value; a credential the API does not return keeps its state value too.
func seBitBucketApplyRead(m *serviceEndpointBitBucketModel, ep *serviceendpoint.ServiceEndpoint) string {
	if ep.Name != nil {
		m.ServiceEndpointName = types.StringValue(*ep.Name)
	}
	if ep.Description != nil {
		m.Description = types.StringValue(*ep.Description)
	}
	scheme := seBitBucketSchemeUsernamePassword
	if ep.Authorization != nil {
		if ep.Authorization.Scheme != nil {
			scheme = *ep.Authorization.Scheme
		}
		if p := ep.Authorization.Parameters; p != nil {
			if v, ok := (*p)[seBitBucketParamUsername]; ok {
				m.Username = types.StringValue(v)
			}
			if v, ok := (*p)[seBitBucketParamEmail]; ok {
				m.Email = types.StringValue(v)
			}
			if v, ok := (*p)[seBitBucketParamConfigurationID]; ok {
				m.OAuthConfigurationID = types.StringValue(v)
			}
		}
	}
	m.DisplayName, m.AvatarURL = seBitBucketOwnerData(ep)
	return scheme
}

// seBitBucketOwnerData returns the owner's display name and avatar URL that
// the service records in the endpoint data. A value the service did not
// populate is the empty string, so the attribute is always known.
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
	var cfg serviceEndpointBitBucketModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// A value that is not known yet counts as given: the plan cannot tell more.
	given := func(v types.String) bool { return !v.IsNull() }
	groups := []struct {
		name    string
		members []seBitBucketMember
	}{
		{"username and password", []seBitBucketMember{{"username", cfg.Username}, {"password", cfg.Password}}},
		{"email and api_token", []seBitBucketMember{{"email", cfg.Email}, {"api_token", cfg.APIToken}}},
		{"oauth_configuration_id", []seBitBucketMember{{"oauth_configuration_id", cfg.OAuthConfigurationID}}},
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

	if seBitBucketHas(cfg.OAuthConfigurationID) {
		if _, err := uuid.Parse(cfg.OAuthConfigurationID.ValueString()); err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("oauth_configuration_id"), "Invalid OAuth configuration ID",
				fmt.Sprintf("%q is not a UUID.", cfg.OAuthConfigurationID.ValueString()))
		}
	}
}

type seBitBucketMember struct {
	name  string
	value types.String
}

// seBitBucketEndpoint builds the endpoint of a create (id nil) or an update from the plan.
func seBitBucketEndpoint(plan *serviceEndpointBitBucketModel, id *uuid.UUID, projectID uuid.UUID) (*serviceendpoint.ServiceEndpoint, error) {
	auth, err := seBitBucketAuthorization(plan)
	if err != nil {
		return nil, err
	}
	name := plan.ServiceEndpointName.ValueString()
	description := plan.Description.ValueString()
	return &serviceendpoint.ServiceEndpoint{
		Id:            id,
		Name:          converter.String(name),
		Owner:         converter.String("library"),
		Description:   converter.String(description),
		Type:          converter.String("Bitbucket"),
		Url:           converter.String("https://api.bitbucket.org/"),
		Authorization: auth,
		ServiceEndpointProjectReferences: &[]serviceendpoint.ServiceEndpointProjectReference{
			{
				ProjectReference: &serviceendpoint.ProjectReference{Id: &projectID},
				Name:             converter.String(name),
				Description:      converter.String(description),
			},
		},
	}, nil
}
