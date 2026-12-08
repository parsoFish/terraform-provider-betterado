package profile

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
)

// profileMe is the alias of the signed-in identity's profile; the resource
// manages that profile.
const profileMe = "me"

// Ensure interface compliance.
var (
	_ resource.Resource                = &profileResource{}
	_ resource.ResourceWithConfigure   = &profileResource{}
	_ resource.ResourceWithImportState = &profileResource{}
)

// profilePriorKey is the private-state key that holds the settings the profile had when the
// resource adopted it.
const profilePriorKey = "prior_profile"

// profileResource implements the betterado_profile framework resource: the
// settings of the signed-in identity's profile.
type profileResource struct {
	client       *client.AggregatedClient
	httpClient   *http.Client
	pollInterval time.Duration
	pollTimeout  time.Duration
	// baseURLOverride replaces the VSSPS base URL derived from the organisation
	// URL; it is set by unit tests only.
	baseURLOverride string
}

// NewProfileResource returns a new framework resource for betterado_profile.
func NewProfileResource() resource.Resource {
	return &profileResource{
		httpClient:   newProfileHTTPClient(),
		pollInterval: profilePollInterval,
		pollTimeout:  profilePollTimeout,
	}
}

// profileResourceModel is the tfsdk model of the betterado_profile resource.
type profileResourceModel struct {
	ID                types.String `tfsdk:"id"`
	DisplayName       types.String `tfsdk:"display_name"`
	EmailAddress      types.String `tfsdk:"email_address"`
	CountryName       types.String `tfsdk:"country_name"`
	ContactWithOffers types.Bool   `tfsdk:"contact_with_offers"`
	Language          types.String `tfsdk:"language"`
	PhoneNumber       types.String `tfsdk:"phone_number"`
	ProfileState      types.String `tfsdk:"profile_state"`
	PublicAlias       types.String `tfsdk:"public_alias"`
	Revision          types.Int64  `tfsdk:"revision"`
	TimeStamp         types.String `tfsdk:"time_stamp"`
}

func (r *profileResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_profile"
}

func (r *profileResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	resp.Schema = schema.Schema{
		Description: "Manages the settings of the signed-in identity's Azure DevOps profile (`me`). The profile always exists, so creating the resource adopts it (the current display name, e-mail address, country, offers consent and profile state are recorded) and writes the configured settings, and destroying the resource puts the recorded settings back. An imported resource has no recorded settings: destroying it leaves the profile as it is. The service never returns `language` and `phone_number`, so they cannot be recorded and are not restored. A setting that is not configured is left as the service has it. The profile belongs to a real person: configure only what you mean to change.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The GUID of the profile. Import with the id `me` or the profile GUID.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"display_name": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "The display name of the profile.",
				Validators:    nonEmpty,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"email_address": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "The e-mail address of the profile. The service may hold a changed address as unconfirmed until its owner confirms it; the configured value is kept meanwhile.",
				Validators:    nonEmpty,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"country_name": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "The country or region code of the profile.",
				Validators:    nonEmpty,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"contact_with_offers": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Whether the profile owner agrees to be contacted with offers.",
			},
			"language": schema.StringAttribute{
				Optional:    true,
				Description: "The preferred language of the profile. The service does not return it, so it is kept as configured and cannot be imported or checked for drift.",
				Validators:  nonEmpty,
			},
			"phone_number": schema.StringAttribute{
				Optional:    true,
				Description: "The phone number of the profile. The service does not return it, so it is kept as configured and cannot be imported or checked for drift.",
				Validators:  nonEmpty,
			},
			"profile_state": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The state of the profile: `custom`, `customReadOnly` or `readOnly`. Null when the service does not return one.",
				Validators: []validator.String{
					stringvalidator.OneOf("custom", "customReadOnly", "readOnly"),
				},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"public_alias": schema.StringAttribute{
				Computed:      true,
				Description:   "The public alias of the profile.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"revision": schema.Int64Attribute{
				Computed:    true,
				Description: "The maximum revision number of any attribute of the profile.",
			},
			"time_stamp": schema.StringAttribute{
				Computed:    true,
				Description: "The time the profile was last changed.",
			},
		},
	}
}

func (r *profileResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return
	}
	r.client = c
}

// profileStringIfSet returns a pointer to v when it is a known, non-null value.
func profileStringIfSet(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	s := v.ValueString()
	return &s
}

// profileWriteFromModel collects the settings of m that are set.
func profileWriteFromModel(m profileResourceModel) profileWrite {
	w := profileWrite{
		DisplayName:  profileStringIfSet(m.DisplayName),
		EmailAddress: profileStringIfSet(m.EmailAddress),
		CountryName:  profileStringIfSet(m.CountryName),
		Language:     profileStringIfSet(m.Language),
		PhoneNumber:  profileStringIfSet(m.PhoneNumber),
		ProfileState: profileStringIfSet(m.ProfileState),
	}
	if !m.ContactWithOffers.IsNull() && !m.ContactWithOffers.IsUnknown() {
		v := m.ContactWithOffers.ValueBool()
		w.ContactWithOffers = &v
	}
	return w
}

// profileWriteChanges returns the settings of plan that are set and differ
// from state; a setting that is unchanged is not sent again.
func profileWriteChanges(plan, state profileResourceModel) profileWrite {
	w := profileWriteFromModel(plan)
	if state.DisplayName.Equal(plan.DisplayName) {
		w.DisplayName = nil
	}
	if state.EmailAddress.Equal(plan.EmailAddress) {
		w.EmailAddress = nil
	}
	if state.CountryName.Equal(plan.CountryName) {
		w.CountryName = nil
	}
	if state.ContactWithOffers.Equal(plan.ContactWithOffers) {
		w.ContactWithOffers = nil
	}
	if state.Language.Equal(plan.Language) {
		w.Language = nil
	}
	if state.PhoneNumber.Equal(plan.PhoneNumber) {
		w.PhoneNumber = nil
	}
	if state.ProfileState.Equal(plan.ProfileState) {
		w.ProfileState = nil
	}
	return w
}

// profileSettingOrServer is plan when it carries a value, else the server's.
func profileSettingOrServer(plan, server types.String) types.String {
	if plan.IsNull() || plan.IsUnknown() {
		return server
	}
	return plan
}

// profileApplyToResource builds the resource state from a profile read. A
// setting the plan carries a value for keeps that value (the write was
// confirmed before this runs); anything else comes from the server.
func profileApplyToResource(plan profileResourceModel, p *vspsProfile) profileResourceModel {
	m := plan
	m.ID = types.StringValue(p.ID)
	m.PublicAlias = types.StringValue(p.PublicAlias)
	m.Revision = profileInt64Ptr(p.Revision)
	m.TimeStamp = profileStringPtr(p.TimeStamp)

	m.DisplayName = profileSettingOrServer(plan.DisplayName, types.StringValue(p.DisplayName))
	m.EmailAddress = profileSettingOrServer(plan.EmailAddress, types.StringValue(p.EmailAddress))
	m.CountryName = profileSettingOrServer(plan.CountryName, profileCoreString(p.CoreAttributes, profileCoreCountryName))
	m.ProfileState = profileSettingOrServer(plan.ProfileState, profileStringPtr(p.ProfileState))
	if plan.ContactWithOffers.IsNull() || plan.ContactWithOffers.IsUnknown() {
		m.ContactWithOffers = types.BoolNull()
		if a, ok := p.CoreAttributes[profileCoreContactWithOffers]; ok {
			m.ContactWithOffers = profileRawToBool(a.Value)
		}
	}
	// Language and phone number are never returned: unknown becomes null.
	if m.Language.IsUnknown() {
		m.Language = types.StringNull()
	}
	if m.PhoneNumber.IsUnknown() {
		m.PhoneNumber = types.StringNull()
	}
	return m
}

// profileEndpoint resolves the base URL, the HTTP client and the credentials.
func (r *profileResource) profileEndpoint() (baseURL string, httpClient *http.Client, auth string, err error) {
	if r.client == nil {
		return "", nil, "", fmt.Errorf("betterado_profile: provider client not configured")
	}
	baseURL, err = profileResolveBaseURL(r.baseURLOverride, r.client.OrganizationURL)
	if err != nil {
		return "", nil, "", fmt.Errorf("cannot derive the profile service URL: %w", err)
	}
	httpClient = r.httpClient
	if httpClient == nil {
		httpClient = newProfileHTTPClient()
	}
	return baseURL, httpClient, r.client.BasicAuth, nil
}

// profileReadOptions are the options of every read the resource makes: the
// core attributes carry the settings it manages.
func profileReadOptions() profileRequestOptions {
	return profileRequestOptions{Details: true, CoreAttributes: profileDefaultCoreAttributes}
}

func (r *profileResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	resp.Diagnostics.Append(r.create(ctx, req.Plan, resp.Private, &resp.State)...)
}

// create adopts the profile: it records the settings the profile has now, writes the configured
// ones, and saves state as soon as the service accepted the write, before the wait for a read to
// show it, so a failed confirmation cannot lose the record.
func (r *profileResource) create(ctx context.Context, planned tfsdk.Plan, private adoption.Store, state *tfsdk.State) diag.Diagnostics {
	var diags diag.Diagnostics
	var plan profileResourceModel
	diags.Append(planned.Get(ctx, &plan)...)
	if diags.HasError() {
		return diags
	}
	next, ok := r.writeThen(ctx, plan, profileResourceModel{}, true, &diags, profileWriteHooks{
		read: func(current *vspsProfile) diag.Diagnostics {
			return adoption.Record(ctx, private, profilePriorKey, profilePriorOf(current))
		},
		accepted: func() {
			kept := plan
			diags.Append(adoption.Keep(ctx, state, &kept)...)
		},
	})
	if !ok || diags.HasError() {
		return diags
	}
	diags.Append(state.Set(ctx, &next)...)
	return diags
}

func (r *profileResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, prior profileResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state, ok := r.write(ctx, plan, prior, false, &resp.Diagnostics)
	if !ok {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// write sends the settings of plan that changed against prior (all set ones on
// create), waits until a read shows them, and returns the state to store.
func (r *profileResource) write(ctx context.Context, plan, prior profileResourceModel, creating bool, diags *diag.Diagnostics) (profileResourceModel, bool) {
	return r.writeThen(ctx, plan, prior, creating, diags, profileWriteHooks{})
}

// profileWriteHooks are the points of a write where Create saves what would be lost if a later
// step failed. Both are optional.
type profileWriteHooks struct {
	// read runs with the profile as it is before the write; it is not called when the profile does not exist. An error stops the write.
	read func(current *vspsProfile) diag.Diagnostics
	// accepted runs as soon as the service accepted the write, before the wait that can fail.
	accepted func()
}

// writeThen is write with hooks.
func (r *profileResource) writeThen(ctx context.Context, plan, prior profileResourceModel, creating bool, diags *diag.Diagnostics, hooks profileWriteHooks) (profileResourceModel, bool) {
	baseURL, httpClient, auth, err := r.profileEndpoint()
	if err != nil {
		diags.AddError("Profile client error", err.Error())
		return plan, false
	}
	read := func(ctx context.Context) (*vspsProfile, error) {
		return fetchProfile(ctx, httpClient, profileRequestURL(baseURL, profileMe, profileReadOptions()), auth)
	}

	w := profileWriteFromModel(plan)
	if !creating {
		w = profileWriteChanges(plan, prior)
	}

	current, err := read(ctx)
	missing := err != nil && isProfileNotFound(err)
	if err != nil && !missing {
		diags.AddError("Read error", fmt.Sprintf("reading the profile: %s", err))
		return plan, false
	}

	if !missing && hooks.read != nil {
		if d := hooks.read(current); d.HasError() {
			diags.Append(d...)
			return plan, false
		}
	}

	if !w.empty() {
		sent, ok := r.send(ctx, httpClient, baseURL, auth, w, missing, diags)
		if !ok {
			return plan, false
		}
		if hooks.accepted != nil {
			hooks.accepted()
		}
		if sent != nil && profileUnreflected(w, sent) == "" {
			current = sent
		} else {
			current, err = profileWaitReflects(ctx, read, w, r.pollInterval, r.pollTimeout)
			if err != nil {
				diags.AddError("Profile write not confirmed", err.Error())
				return plan, false
			}
		}
	} else if missing {
		diags.AddError("Profile not found", "the signed-in identity has no profile and no setting is configured to create one with")
		return plan, false
	}
	return profileApplyToResource(plan, current), true
}

// send updates the profile, or creates it when it does not exist.
func (r *profileResource) send(ctx context.Context, httpClient *http.Client, baseURL, auth string, w profileWrite, create bool, diags *diag.Diagnostics) (*vspsProfile, bool) {
	method, endpoint, build := http.MethodPatch, profileWriteURL(baseURL, profileMe), profilePatchBody
	if create {
		method, endpoint, build = http.MethodPost, profileCreateURL(baseURL), profileCreateBody
	}
	payload, err := build(w)
	if err != nil {
		diags.AddError("Profile request error", fmt.Sprintf("encoding the profile: %s", err))
		return nil, false
	}
	sent, err := profileSend(ctx, httpClient, method, endpoint, auth, payload)
	if err != nil {
		diags.AddError("Profile write error", fmt.Sprintf("writing the profile (%s): %s", method, err))
		return nil, false
	}
	return sent, true
}

func (r *profileResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state profileResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	baseURL, httpClient, auth, err := r.profileEndpoint()
	if err != nil {
		resp.Diagnostics.AddError("Profile client error", err.Error())
		return
	}
	id := state.ID.ValueString()
	if id == "" {
		id = profileMe
	}
	p, err := fetchProfile(ctx, httpClient, profileRequestURL(baseURL, id, profileReadOptions()), auth)
	if err != nil {
		if isProfileNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading profile %q: %s", id, err))
		return
	}

	// Take the server's values for what it returns; an e-mail address that is
	// still awaiting confirmation stays as configured.
	next := state
	next.DisplayName = types.StringNull()
	next.EmailAddress = types.StringNull()
	next.CountryName = types.StringNull()
	next.ContactWithOffers = types.BoolNull()
	next.ProfileState = types.StringNull()
	if pending, ok := profileCoreValue(p, profileCoreUnconfirmedEmail); ok &&
		profileStringEqual(profileRawToString(pending).ValueString(), state.EmailAddress.ValueString()) {
		next.EmailAddress = state.EmailAddress
	}
	next = profileApplyToResource(next, p)
	resp.Diagnostics.Append(resp.State.Set(ctx, &next)...)
}

// Delete puts the profile settings back to what they were when the resource adopted it. A
// resource without that record (an imported one) leaves the profile as it is.
func (r *profileResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.Diagnostics.Append(r.restore(ctx, req.Private)...)
}

func (r *profileResource) restore(ctx context.Context, private adoption.Store) diag.Diagnostics {
	baseURL, httpClient, auth, err := r.profileEndpoint()
	if err != nil {
		var diags diag.Diagnostics
		diags.AddError("Profile client error", err.Error())
		return diags
	}
	live := func(ctx context.Context) (profilePrior, error) {
		p, err := fetchProfile(ctx, httpClient, profileRequestURL(baseURL, profileMe, profileReadOptions()), auth)
		if err != nil {
			return profilePrior{}, err
		}
		return profilePriorOf(p), nil
	}
	return adoption.Restore(ctx, private, adoption.Plan[profilePrior]{
		What:     "settings of the signed-in profile",
		Key:      profilePriorKey,
		Timeout:  r.pollTimeout,
		Interval: r.pollInterval,
		Put: func(ctx context.Context, want profilePrior) error {
			now, err := live(ctx)
			if err != nil {
				return err
			}
			// A setting that already matches is not sent again: re-sending the e-mail address
			// would start another confirmation.
			w := profileRestoreWrite(want, now)
			if w.empty() {
				return nil
			}
			payload, err := profilePatchBody(w)
			if err != nil {
				return fmt.Errorf("encoding the profile: %w", err)
			}
			_, err = profileSend(ctx, httpClient, http.MethodPatch, profileWriteURL(baseURL, profileMe), auth, payload)
			return err
		},
		Get:     live,
		Matches: profilePriorMatches,
		Gone:    isProfileNotFound,
	})
}

func (r *profileResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !profileIDPattern.MatchString(req.ID) {
		resp.Diagnostics.AddError("Invalid import id", fmt.Sprintf("the import id must be \"me\" or a profile GUID, got %q", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
