package serviceendpoint

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Pieces shared by the two Python feed resources (betterado_serviceendpoint_python_download and
// _python_upload): the attributes they have in common, the credential rules and the read-back of the
// credentials the API returns.

const (
	sePythonFeedMaxUsernameLength = 300
	sePythonFeedMaxPasswordLength = 1024
)

// sePythonFeedCommon is how both kinds vary the shared attributes.
func sePythonFeedCommon() endpointCommon {
	return endpointCommon{
		DescriptionText:          seFeedRepoDescriptionText,
		AuthorizationDescription: "The authorization scheme the service recorded (`UsernamePassword` or `Token`).",
	}
}

// sePythonFeedAttributes returns the attributes both resources add to the shared ones, and extra.
// urlDescription documents the feed URL, which differs per resource.
func sePythonFeedAttributes(urlDescription string, extra map[string]rschema.Attribute) map[string]rschema.Attribute {
	attrs := map[string]rschema.Attribute{
		"url": requiredString(urlDescription, stringvalidator.LengthAtLeast(1)),
		"username": optionalString(
			"The username of the feed. Set together with `password` to authenticate with a username and password; conflicts with `personal_access_token`.",
			stringvalidator.LengthBetween(1, sePythonFeedMaxUsernameLength),
		),
		"password": optionalSecret("The password of the feed. The API never returns it, so it is empty after an import.",
			stringvalidator.LengthBetween(1, sePythonFeedMaxPasswordLength)),
		"personal_access_token": optionalSecret(
			"A personal access token for a feed that supports them (Azure Artifacts, for instance); conflicts with `username` and `password`. The API never returns it, so it is empty after an import.",
			stringvalidator.LengthAtLeast(1),
		),
	}
	for name, a := range extra {
		attrs[name] = a
	}
	return attrs
}

// sePythonFeedConfigValidators enforces one credential form: a username with
// its password, or a personal access token.
func sePythonFeedConfigValidators() []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(path.MatchRoot("username"), path.MatchRoot("personal_access_token")),
		resourcevalidator.RequiredTogether(path.MatchRoot("username"), path.MatchRoot("password")),
	}
}

// sePythonFeedExpand is Expand of both kinds: a personal access token wins, otherwise a username and
// password; data is what the kind adds.
func sePythonFeedExpand(data func(plan endpointValues) map[string]string) func(context.Context, endpointValues) (endpointWire, diag.Diagnostics) {
	return func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
		wire := endpointWire{URL: converter.String(plan.str("url").ValueString())}
		if data != nil {
			wire.Data = data(plan)
		}
		if stringSet(plan.str("personal_access_token")) {
			wire.Scheme = seFeedRepoSchemeToken
			wire.Params = map[string]string{"apitoken": plan.str("personal_access_token").ValueString()}
			return wire, nil
		}
		wire.Scheme = seFeedRepoSchemeUsernamePassword
		wire.Params = map[string]string{
			"username": plan.str("username").ValueString(),
			"password": plan.str("password").ValueString(),
		}
		return wire, nil
	}
}

// sePythonFeedRefresh copies what the API returns onto the state. The password and the token are never
// returned and stay as they are in state; the username is returned only for the username and password
// scheme.
func sePythonFeedRefresh(extra func(state endpointValues, ep *serviceendpoint.ServiceEndpoint) endpointValues) func(context.Context, endpointValues, *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
	return func(_ context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
		if responseScheme(ep) == seFeedRepoSchemeUsernamePassword {
			state = state.with("username", seFeedRepoReadParam(ep, "username"))
		} else {
			state = state.with("username", types.StringNull())
		}
		if extra != nil {
			state = extra(state, ep)
		}
		return state, nil
	}
}

// sePythonFeedRepositoryNamePattern rejects a repository name with whitespace:
// the service says spaces are not allowed in the name twine uses.
var sePythonFeedRepositoryNamePattern = regexp.MustCompile(`^\S+$`)
