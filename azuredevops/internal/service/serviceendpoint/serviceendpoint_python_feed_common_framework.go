package serviceendpoint

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Pieces shared by the two Python feed resources
// (betterado_serviceendpoint_python_download and _python_upload): the
// attributes they have in common, the credential rules and the read-back of
// the credentials the API returns.

const (
	sePythonFeedMaxUsernameLength = 300
	sePythonFeedMaxPasswordLength = 1024
)

// sePythonFeedCommon is the state shared by both Python feed resources.
type sePythonFeedCommon struct {
	ID                  types.String
	ProjectID           types.String
	ServiceEndpointName types.String
	Description         types.String
	URL                 types.String
	Username            types.String
	Password            types.String
	PersonalAccessToken types.String
	Authorization       types.Map
}

// sePythonFeedSchemaAttributes returns the attributes both resources share.
// urlDescription documents the feed URL, which differs per resource.
func sePythonFeedSchemaAttributes(urlDescription string) map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed:      true,
			Description:   "The ID of the service endpoint.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"project_id": schema.StringAttribute{
			Required:      true,
			Validators:    []validator.String{validate.UUIDString()},
			Description:   "The ID of the project.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
		},
		"service_endpoint_name": schema.StringAttribute{
			Required:    true,
			Description: "The Service Endpoint name.",
		},
		"description": schema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Default:     stringdefault.StaticString(seFeedRepoDefaultDescription),
			Description: "The Service Endpoint description. Defaults to `Managed by Terraform`.",
		},
		"url": schema.StringAttribute{
			Required:    true,
			Description: urlDescription,
			Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
		},
		"username": schema.StringAttribute{
			Optional:    true,
			Description: "The username of the feed. Set together with `password` to authenticate with a username and password; conflicts with `personal_access_token`.",
			Validators:  []validator.String{stringvalidator.LengthBetween(1, sePythonFeedMaxUsernameLength)},
		},
		"password": schema.StringAttribute{
			Optional:    true,
			Sensitive:   true,
			Description: "The password of the feed. The API never returns it, so it is empty after an import.",
			Validators:  []validator.String{stringvalidator.LengthBetween(1, sePythonFeedMaxPasswordLength)},
		},
		"personal_access_token": schema.StringAttribute{
			Optional:    true,
			Sensitive:   true,
			Description: "A personal access token for a feed that supports them (Azure Artifacts, for instance); conflicts with `username` and `password`. The API never returns it, so it is empty after an import.",
			Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
		},
		"authorization": schema.MapAttribute{
			Computed:    true,
			ElementType: types.StringType,
			Description: "The authorization scheme the service recorded (`UsernamePassword` or `Token`).",
		},
	}
}

// sePythonFeedConfigValidators enforces one credential form: a username with
// its password, or a personal access token.
func sePythonFeedConfigValidators() []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(path.MatchRoot("username"), path.MatchRoot("personal_access_token")),
		resourcevalidator.RequiredTogether(path.MatchRoot("username"), path.MatchRoot("password")),
	}
}

// sePythonFeedAuth returns the authorization scheme and parameters the
// credentials select: a personal access token wins, otherwise a username and
// password.
func sePythonFeedAuth(c sePythonFeedCommon) (string, map[string]string) {
	if seFeedRepoSet(c.PersonalAccessToken) {
		return seFeedRepoSchemeToken, map[string]string{"apitoken": c.PersonalAccessToken.ValueString()}
	}
	return seFeedRepoSchemeUsernamePassword, map[string]string{
		"username": c.Username.ValueString(),
		"password": c.Password.ValueString(),
	}
}

// sePythonFeedRepoEndpoint converts the shared state to the provider-side shape.
func sePythonFeedRepoEndpoint(endpointType string, c sePythonFeedCommon, data map[string]string) seFeedRepoEndpoint {
	scheme, params := sePythonFeedAuth(c)
	return seFeedRepoEndpoint{
		Type:        endpointType,
		Name:        c.ServiceEndpointName.ValueString(),
		Description: c.Description.ValueString(),
		URL:         c.URL.ValueString(),
		Data:        data,
		Scheme:      scheme,
		AuthParams:  params,
	}
}

// sePythonFeedApplyRead copies what the API returns onto the state. The
// password and the token are never returned and stay as they are in state; the
// username is returned only for the username and password scheme.
func sePythonFeedApplyRead(ctx context.Context, state sePythonFeedCommon, ep *serviceendpoint.ServiceEndpoint) sePythonFeedCommon {
	if ep.Name != nil {
		state.ServiceEndpointName = types.StringValue(*ep.Name)
	}
	if ep.Description != nil {
		state.Description = types.StringValue(*ep.Description)
	}
	if ep.Url != nil {
		state.URL = types.StringValue(*ep.Url)
	}
	scheme := seFeedRepoReadScheme(ep)
	if scheme == seFeedRepoSchemeUsernamePassword {
		state.Username = seFeedRepoReadParam(ep, "username")
	} else {
		state.Username = types.StringNull()
	}
	state.Authorization = seFeedRepoAuthMap(ctx, scheme)
	return state
}

// sePythonFeedRepositoryNamePattern rejects a repository name with whitespace:
// the service says spaces are not allowed in the name twine uses.
var sePythonFeedRepositoryNamePattern = regexp.MustCompile(`^\S+$`)
