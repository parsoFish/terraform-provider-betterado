package delegatedauthorization

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*OAuthHostAuthorizationResource)(nil)
	_ resource.ResourceWithConfigure   = (*OAuthHostAuthorizationResource)(nil)
	_ resource.ResourceWithImportState = (*OAuthHostAuthorizationResource)(nil)
)

// OAuthHostAuthorizationResource is the terraform-plugin-framework
// implementation of betterado_oauth_host_authorization: the authorization of
// the organisation for an OAuth app registration.
type OAuthHostAuthorizationResource struct {
	client *client.AggregatedClient
}

// NewOAuthHostAuthorizationResource returns a new resource.Resource.
func NewOAuthHostAuthorizationResource() resource.Resource {
	return &OAuthHostAuthorizationResource{}
}

func (r *OAuthHostAuthorizationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_oauth_host_authorization"
}

func (r *OAuthHostAuthorizationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the authorization of the organisation for an OAuth app registration: the link that lets the app act on behalf of users of the organisation. " +
			"Destroying it withdraws the authorization. The registration is created with betterado_oauth_app_registration or already exists.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The ID (UUID) of the host authorization.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"registration_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID (UUID) of the OAuth app registration to authorize the organisation for. Changing it replaces the authorization.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{stringvalidator.RegexMatches(oauthHostAuthorizationUUIDPattern, "must be a UUID")},
			},
			"host_id": schema.StringAttribute{
				Computed:      true,
				Description:   "The ID (UUID) of the host, the organisation, that is authorized.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"is_valid": schema.BoolAttribute{
				Computed:      true,
				Description:   "Whether the service holds the authorization as valid.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *OAuthHostAuthorizationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	r.client = agg
}

func (r *OAuthHostAuthorizationResource) configured(resp interface{ AddError(string, string) }) bool {
	if r.client == nil || r.client.OAuthHostAuthorizationClient == nil {
		resp.AddError("Provider not configured", "The provider has not been configured.")
		return false
	}
	return true
}

func (r *OAuthHostAuthorizationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !r.configured(&resp.Diagnostics) {
		return
	}
	var plan oauthHostAuthorizationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	registrationID, err := uuid.Parse(plan.RegistrationID.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("registration_id"), "Invalid registration ID", err.Error())
		return
	}

	c := r.client.OAuthHostAuthorizationClient
	decision, err := c.AuthorizeHost(ctx, registrationID)
	if err != nil {
		resp.Diagnostics.AddError("Error authorizing the organization for the OAuth app registration", err.Error())
		return
	}
	if err := oauthHostAuthorizationDecisionError(decision); err != nil {
		resp.Diagnostics.AddError("Error authorizing the organization for the OAuth app registration", err.Error())
		return
	}

	// The decision names the authorization but not its other fields: wait for
	// the list to show it and build state from what it holds.
	item, err := oauthHostAuthorizationAwait(ctx, c, *decision.HostAuthorizationId)
	if err != nil {
		resp.Diagnostics.AddError("Error reading the host authorization after the grant", err.Error())
		return
	}
	state, err := oauthHostAuthorizationFromAPI(*item, plan.RegistrationID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading the host authorization after the grant", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *OAuthHostAuthorizationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !r.configured(&resp.Diagnostics) {
		return
	}
	var prior oauthHostAuthorizationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := uuid.Parse(prior.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid host authorization ID", err.Error())
		return
	}
	item, err := oauthHostAuthorizationFind(ctx, r.client.OAuthHostAuthorizationClient, oauthHostAuthorizationByID(id))
	if err != nil {
		resp.Diagnostics.AddError("Error reading the host authorization", err.Error())
		return
	}
	if item == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	state, err := oauthHostAuthorizationFromAPI(*item, prior.RegistrationID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading the host authorization", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update is never reached with a change: the one writable attribute forces a
// replacement.
func (r *OAuthHostAuthorizationResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Host authorizations cannot be updated",
		"betterado_oauth_host_authorization has no updatable attribute; changing registration_id replaces it.")
}

func (r *OAuthHostAuthorizationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if !r.configured(&resp.Diagnostics) {
		return
	}
	var state oauthHostAuthorizationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	registrationID, err := uuid.Parse(state.RegistrationID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid registration ID", err.Error())
		return
	}
	if err := r.client.OAuthHostAuthorizationClient.RevokeHostAuthorization(ctx, registrationID); err != nil {
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Error withdrawing the host authorization", err.Error())
	}
}

// ImportState adopts an existing host authorization by its id; Read fills in
// the registration it authorizes.
func (r *OAuthHostAuthorizationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := uuid.Parse(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("unexpected import ID %q, expected the host authorization id (a UUID)", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id.String())...)
}
