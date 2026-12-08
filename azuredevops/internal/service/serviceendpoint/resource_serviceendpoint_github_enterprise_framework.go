package serviceendpoint

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource                     = (*ServiceEndpointGitHubEnterpriseResource)(nil)
	_ resource.ResourceWithConfigure        = (*ServiceEndpointGitHubEnterpriseResource)(nil)
	_ resource.ResourceWithImportState      = (*ServiceEndpointGitHubEnterpriseResource)(nil)
	_ resource.ResourceWithConfigValidators = (*ServiceEndpointGitHubEnterpriseResource)(nil)
)

// serviceEndpointGitHubEnterpriseType is the Azure DevOps endpoint type of a GitHub Enterprise Server connection.
const serviceEndpointGitHubEnterpriseType = "githubenterprise"

// seGHEAcceptUntrustedCertsKey is the endpoint data key that carries accept_untrusted_certs.
const seGHEAcceptUntrustedCertsKey = "acceptUntrustedCerts"

// ── local plan modifier + default helpers ─────────────────────────────────────

type seGHERequiresReplaceModifier struct{}

func seGHERequiresReplace() planmodifier.String { return seGHERequiresReplaceModifier{} }
func (m seGHERequiresReplaceModifier) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m seGHERequiresReplaceModifier) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m seGHERequiresReplaceModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

type seGHEUseStateForUnknownModifier struct{}

func seGHEUseStateForUnknown() planmodifier.String { return seGHEUseStateForUnknownModifier{} }
func (m seGHEUseStateForUnknownModifier) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m seGHEUseStateForUnknownModifier) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m seGHEUseStateForUnknownModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

type seGHEStringDefault struct{ value string }

func seGHEDefaultString(v string) defaults.String { return seGHEStringDefault{v} }
func (d seGHEStringDefault) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %q", d.value)
}

func (d seGHEStringDefault) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("defaults to %q", d.value)
}

func (d seGHEStringDefault) DefaultString(_ context.Context, _ defaults.StringRequest, resp *defaults.StringResponse) {
	resp.PlanValue = types.StringValue(d.value)
}

// ── Resource struct ───────────────────────────────────────────────────────────

// ServiceEndpointGitHubEnterpriseResource is the terraform-plugin-framework
// implementation of betterado_serviceendpoint_github_enterprise.
type ServiceEndpointGitHubEnterpriseResource struct {
	client *client.AggregatedClient
}

// NewServiceEndpointGitHubEnterpriseResource returns a new resource.Resource.
func NewServiceEndpointGitHubEnterpriseResource() resource.Resource {
	return &ServiceEndpointGitHubEnterpriseResource{}
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (r *ServiceEndpointGitHubEnterpriseResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_github_enterprise"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (r *ServiceEndpointGitHubEnterpriseResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a GitHub Enterprise Service Connection within Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the service endpoint.",
				PlanModifiers: []planmodifier.String{
					seGHEUseStateForUnknown(),
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Validators:  []validator.String{validate.UUIDString()},
				Description: "The ID of the project.",
				PlanModifiers: []planmodifier.String{
					seGHERequiresReplace(),
				},
			},
			"service_endpoint_name": schema.StringAttribute{
				Required:    true,
				Description: "The Service Endpoint name.",
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     seGHEDefaultString("Managed by Terraform"),
				Description: "The Service Endpoint description.",
			},
			"url": schema.StringAttribute{
				Required:    true,
				Description: "The GitHub Enterprise server URL.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(
						regexp.MustCompile(`^https?://`),
						"must be a valid URL beginning with http:// or https://",
					),
				},
			},
			"accept_untrusted_certs": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Accept untrusted TLS certificates of the server, for a GitHub Enterprise Server with a self-signed certificate.",
			},
			"personal_access_token": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The GitHub Enterprise personal access token. Exactly one of personal_access_token, oauth_configuration_id or username (with password) must be set.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.ConflictsWith(path.MatchRoot("oauth_configuration_id")),
				},
			},
			"oauth_configuration_id": schema.StringAttribute{
				Optional:    true,
				Description: "The OAuth2 configuration ID. Exactly one of personal_access_token, oauth_configuration_id or username (with password) must be set.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.ConflictsWith(path.MatchRoot("personal_access_token")),
				},
			},
			"username": schema.StringAttribute{
				Optional:    true,
				Description: "The user name for basic (UsernamePassword) authentication. Requires password.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.AlsoRequires(path.MatchRoot("password")),
				},
			},
			"password": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The password for basic (UsernamePassword) authentication. Never returned by the API, so it is not read back. Requires username.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.AlsoRequires(path.MatchRoot("username")),
				},
			},
			"authorization": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Specifies the authorization scheme.",
			},
		},
	}
}

// ConfigValidators requires exactly one authentication method: a personal
// access token, an OAuth configuration or a username (which requires password).
func (r *ServiceEndpointGitHubEnterpriseResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(
			path.MatchRoot("personal_access_token"),
			path.MatchRoot("oauth_configuration_id"),
			path.MatchRoot("username"),
		),
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (r *ServiceEndpointGitHubEnterpriseResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	r.client = agg
}

// ── State model ───────────────────────────────────────────────────────────────

type serviceEndpointGitHubEnterpriseModel struct {
	ID                   types.String `tfsdk:"id"`
	ProjectID            types.String `tfsdk:"project_id"`
	ServiceEndpointName  types.String `tfsdk:"service_endpoint_name"`
	Description          types.String `tfsdk:"description"`
	URL                  types.String `tfsdk:"url"`
	AcceptUntrustedCerts types.Bool   `tfsdk:"accept_untrusted_certs"`
	PersonalAccessToken  types.String `tfsdk:"personal_access_token"`
	OAuthConfigurationID types.String `tfsdk:"oauth_configuration_id"`
	Username             types.String `tfsdk:"username"`
	Password             types.String `tfsdk:"password"`
	Authorization        types.Map    `tfsdk:"authorization"`
}

// ── Create ────────────────────────────────────────────────────────────────────

func (r *ServiceEndpointGitHubEnterpriseResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan serviceEndpointGitHubEnterpriseModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if _, projectIDParsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("project_id"), plan.ProjectID.ValueString()); !projectIDParsed {
		return
	}

	endpoint, scheme, err := seGHEBuildEndpoint(plan, nil)
	if err != nil {
		resp.Diagnostics.AddError("Invalid GitHub Enterprise service endpoint configuration", err.Error())
		return
	}

	created, err := r.client.ServiceEndpointClient.CreateServiceEndpoint(ctx, serviceendpoint.CreateServiceEndpointArgs{
		Endpoint: endpoint,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating service endpoint", err.Error())
		return
	}
	if created == nil || created.Id == nil {
		resp.Diagnostics.AddError("Error creating service endpoint", "the API returned no endpoint ID")
		return
	}

	// State is built from the plan and the write's own response, never from a
	// read issued straight after the write: the service is eventually consistent.
	plan.ID = types.StringValue(created.Id.String())
	plan.Authorization = seGHEBuildAuthMap(ctx, scheme)

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// ── Read ──────────────────────────────────────────────────────────────────────

func (r *ServiceEndpointGitHubEnterpriseResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointGitHubEnterpriseModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpointID, endpointIDParsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("id"), state.ID.ValueString())
	if !endpointIDParsed {
		return
	}
	projectID := state.ProjectID.ValueString()

	ep, err := r.client.ServiceEndpointClient.GetServiceEndpointDetails(ctx, serviceendpoint.GetServiceEndpointDetailsArgs{
		EndpointId: &endpointID,
		Project:    &projectID,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}
	if ep == nil || ep.Id == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	if ep.Name != nil {
		state.ServiceEndpointName = types.StringValue(*ep.Name)
	}
	if ep.Description != nil {
		state.Description = types.StringValue(*ep.Description)
	}
	if ep.Url != nil {
		state.URL = types.StringValue(*ep.Url)
	}

	state.AcceptUntrustedCerts = types.BoolValue(false)
	if ep.Data != nil {
		if v, ok := (*ep.Data)[seGHEAcceptUntrustedCertsKey]; ok {
			state.AcceptUntrustedCerts = types.BoolValue(strings.EqualFold(v, "true"))
		}
	}

	scheme := ""
	if ep.Authorization != nil && ep.Authorization.Scheme != nil {
		scheme = *ep.Authorization.Scheme
	}
	if ep.Authorization != nil && ep.Authorization.Parameters != nil {
		params := *ep.Authorization.Parameters
		switch scheme {
		case "OAuth2":
			if v, ok := params["ConfigurationId"]; ok {
				state.OAuthConfigurationID = types.StringValue(v)
			}
		case "UsernamePassword":
			// The password is never returned by the API: the state value is kept.
			if v, ok := params["username"]; ok {
				state.Username = types.StringValue(v)
			}
		}
	}

	state.Authorization = seGHEBuildAuthMap(ctx, scheme)

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// ── ImportState ───────────────────────────────────────────────────────────────

// ImportState adopts an existing endpoint by "<project_id>/<service_endpoint_id>" (the project may
// be given by name). The personal access token and the password are never returned by the API, so
// they stay null after import.
func (r *ServiceEndpointGitHubEnterpriseResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importServiceEndpointState(ctx, r.client, req, resp, nil)
}

// ── Update ────────────────────────────────────────────────────────────────────

func (r *ServiceEndpointGitHubEnterpriseResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan serviceEndpointGitHubEnterpriseModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var state serviceEndpointGitHubEnterpriseModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpointID, endpointIDParsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("id"), state.ID.ValueString())
	if !endpointIDParsed {
		return
	}
	if _, projectIDParsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("project_id"), plan.ProjectID.ValueString()); !projectIDParsed {
		return
	}

	endpoint, scheme, err := seGHEBuildEndpoint(plan, &endpointID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid GitHub Enterprise service endpoint configuration", err.Error())
		return
	}

	_, err = r.client.ServiceEndpointClient.UpdateServiceEndpoint(ctx, serviceendpoint.UpdateServiceEndpointArgs{
		Endpoint:   endpoint,
		EndpointId: &endpointID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating service endpoint", err.Error())
		return
	}

	plan.ID = state.ID
	plan.Authorization = seGHEBuildAuthMap(ctx, scheme)

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// ── Delete ────────────────────────────────────────────────────────────────────

func (r *ServiceEndpointGitHubEnterpriseResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointGitHubEnterpriseModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpointID, endpointIDParsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("id"), state.ID.ValueString())
	if !endpointIDParsed {
		return
	}
	projectID := state.ProjectID.ValueString()
	projectIDs := []string{projectID}

	if err := r.client.ServiceEndpointClient.DeleteServiceEndpoint(ctx, serviceendpoint.DeleteServiceEndpointArgs{
		EndpointId: &endpointID,
		ProjectIds: &projectIDs,
	}); err != nil {
		resp.Diagnostics.AddError("Error deleting service endpoint", err.Error())
	}
}

// ── helpers ───────────────────────────────────────────────────────────────────

// seGHEBuildEndpoint builds the API body for the plan and returns it with the
// authorization scheme. id is nil on create. An error means the plan names no
// authentication method (the schema validators normally rule that out; the
// values can still be unknown at plan time).
func seGHEBuildEndpoint(plan serviceEndpointGitHubEnterpriseModel, id *uuid.UUID) (*serviceendpoint.ServiceEndpoint, string, error) {
	projectID, err := uuid.Parse(plan.ProjectID.ValueString())
	if err != nil {
		return nil, "", fmt.Errorf("project_id %q is not a UUID: %w", plan.ProjectID.ValueString(), err)
	}
	scheme, params, err := seGHEBuildAuth(plan)
	if err != nil {
		return nil, "", err
	}
	name := plan.ServiceEndpointName.ValueString()
	description := plan.Description.ValueString()
	data := map[string]string{
		seGHEAcceptUntrustedCertsKey: fmt.Sprintf("%t", plan.AcceptUntrustedCerts.ValueBool()),
	}

	return &serviceendpoint.ServiceEndpoint{
		Id:          id,
		Name:        converter.String(name),
		Owner:       converter.String("library"),
		Description: converter.String(description),
		Type:        converter.String(serviceEndpointGitHubEnterpriseType),
		Url:         converter.String(plan.URL.ValueString()),
		Data:        &data,
		Authorization: &serviceendpoint.EndpointAuthorization{
			Parameters: &params,
			Scheme:     converter.String(scheme),
		},
		ServiceEndpointProjectReferences: &[]serviceendpoint.ServiceEndpointProjectReference{
			{
				ProjectReference: &serviceendpoint.ProjectReference{Id: &projectID},
				Name:             converter.String(name),
				Description:      converter.String(description),
			},
		},
	}, scheme, nil
}

func seGHEIsSet(v types.String) bool {
	return !v.IsNull() && !v.IsUnknown() && v.ValueString() != ""
}

func seGHEBuildAuth(m serviceEndpointGitHubEnterpriseModel) (scheme string, params map[string]string, err error) {
	switch {
	case seGHEIsSet(m.OAuthConfigurationID):
		return "OAuth2", map[string]string{
			"ConfigurationId": m.OAuthConfigurationID.ValueString(),
			"AccessToken":     "",
		}, nil
	case seGHEIsSet(m.PersonalAccessToken):
		return "Token", map[string]string{
			"apitoken": m.PersonalAccessToken.ValueString(),
		}, nil
	case seGHEIsSet(m.Username) && seGHEIsSet(m.Password):
		return "UsernamePassword", map[string]string{
			"username": m.Username.ValueString(),
			"password": m.Password.ValueString(),
		}, nil
	}
	return "", nil, errors.New("set one of personal_access_token, oauth_configuration_id, or username together with password")
}

func seGHEBuildAuthMap(ctx context.Context, scheme string) types.Map {
	elems := map[string]string{"scheme": scheme}
	m, _ := types.MapValueFrom(ctx, types.StringType, elems)
	return m
}
