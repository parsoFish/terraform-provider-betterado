package oauthwhitelist

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/oauthwhitelist"
)

var (
	_ resource.Resource                = &oauthWhitelistEntryResource{}
	_ resource.ResourceWithConfigure   = &oauthWhitelistEntryResource{}
	_ resource.ResourceWithImportState = &oauthWhitelistEntryResource{}
)

// oauthWhitelistEntryResource implements betterado_oauth_whitelist_entry: one
// entry of the organisation's OAuth whitelist. The service only adds and
// removes entries, so every change of the entry replaces the resource.
type oauthWhitelistEntryResource struct {
	entries oauthwhitelist.Client
	settle  oauthWhitelistSettle
}

// NewOAuthWhitelistEntryResource returns a new framework resource for betterado_oauth_whitelist_entry.
func NewOAuthWhitelistEntryResource() resource.Resource {
	return &oauthWhitelistEntryResource{}
}

// oauthWhitelistEntryModel is the Terraform state of betterado_oauth_whitelist_entry.
type oauthWhitelistEntryModel struct {
	ID          types.String `tfsdk:"id"`
	Entry       types.String `tfsdk:"entry"`
	ServerEntry types.String `tfsdk:"server_entry"`
}

func (r *oauthWhitelistEntryResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_oauth_whitelist_entry"
}

func (r *oauthWhitelistEntryResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages one entry of the OAuth whitelist of the Azure DevOps organization: the OAuth applications allowed to reach " +
			"an organization that has turned third-party OAuth access off. The service has only ever served an empty whitelist to the " +
			"provider's tests, so the entry's fields are not modelled: `entry` is the JSON object the service takes. " +
			"Whitelisting an application changes who can get into the organization.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				Description: "The SHA-256 of the entry in canonical form (compact JSON, keys sorted). The service names no identifier " +
					"of its own for an entry.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"entry": schema.StringAttribute{
				Required: true,
				Description: "The whitelist entry as a JSON object, for example from `jsonencode({...})`. It is sent to the service as is, " +
					"and the entry is recognised in the whitelist by the fields given here (the service may add fields of its own). " +
					"Changing it forces a new resource. To import, give the same object as the import ID.",
				Validators: []validator.String{
					oauthWhitelistEntryValidator{},
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"server_entry": schema.StringAttribute{
				Computed:    true,
				Description: "The entry as the service lists it, as JSON, including any field the service added.",
			},
		},
	}
}

func (r *oauthWhitelistEntryResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c, ok := oauthWhitelistConfigure(req.ProviderData, &resp.Diagnostics); ok {
		r.entries = c
	}
}

func (r *oauthWhitelistEntryResource) ready(diags interface{ AddError(string, string) }) bool {
	if r.entries == nil {
		diags.AddError("Client not configured", "betterado_oauth_whitelist_entry: provider client not configured")
		return false
	}
	return true
}

// waitListed reads the whitelist until an entry matching want is (present is
// true) or is not (present is false) listed, and returns the last listing.
func (r *oauthWhitelistEntryResource) waitListed(ctx context.Context, want oauthwhitelist.Entry, present bool) (oauthwhitelist.Entry, error) {
	var found oauthwhitelist.Entry
	what := "the whitelist entry to be listed"
	if !present {
		what = "the whitelist entry to disappear from the list"
	}
	err := oauthWhitelistWaitUntil(ctx, r.settle, what, func(ctx context.Context) (bool, error) {
		listed, err := oauthWhitelistList(ctx, r.entries)
		if err != nil {
			return false, err
		}
		e, ok := oauthWhitelistFind(listed, want)
		found = e
		return ok == present, nil
	})
	return found, err
}

// stateFrom builds the state of an entry from the configured text and the entry as listed.
func oauthWhitelistStateFrom(configured string, canonical string, listed oauthwhitelist.Entry) (oauthWhitelistEntryModel, error) {
	server, err := oauthWhitelistCanonical(listed)
	if err != nil {
		return oauthWhitelistEntryModel{}, err
	}
	return oauthWhitelistEntryModel{
		ID:          types.StringValue(oauthWhitelistEntryID(canonical)),
		Entry:       types.StringValue(configured),
		ServerEntry: types.StringValue(server),
	}, nil
}

func (r *oauthWhitelistEntryResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !r.ready(&resp.Diagnostics) {
		return
	}
	var plan oauthWhitelistEntryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	want, err := oauthWhitelistParseEntry(plan.Entry.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid entry", err.Error())
		return
	}
	canonical, err := oauthWhitelistCanonical(want)
	if err != nil {
		resp.Diagnostics.AddError("Invalid entry", err.Error())
		return
	}
	existing, err := oauthWhitelistList(ctx, r.entries)
	if err != nil {
		resp.Diagnostics.AddError("Reading the OAuth whitelist failed", err.Error())
		return
	}
	if _, listed := oauthWhitelistFind(existing, want); listed {
		resp.Diagnostics.AddError("The entry is already whitelisted",
			"an entry with these fields is already in the OAuth whitelist; import it with the entry as the import ID instead of creating it")
		return
	}
	created, err := r.entries.CreateEntry(ctx, oauthwhitelist.CreateEntryArgs{Entry: &want})
	if err != nil {
		resp.Diagnostics.AddError("Adding the whitelist entry failed", err.Error())
		return
	}
	listed, err := r.waitListed(ctx, want, true)
	if err != nil {
		resp.Diagnostics.AddError("The whitelist entry did not appear in the list", err.Error())
		return
	}
	if created != nil {
		// The write's own answer is the entry as the service stored it.
		listed = *created
	}
	state, err := oauthWhitelistStateFrom(plan.Entry.ValueString(), canonical, listed)
	if err != nil {
		resp.Diagnostics.AddError("Encoding the whitelist entry failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *oauthWhitelistEntryResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !r.ready(&resp.Diagnostics) {
		return
	}
	var state oauthWhitelistEntryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	want, err := oauthWhitelistParseEntry(state.Entry.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid entry in state", err.Error())
		return
	}
	listed, err := oauthWhitelistList(ctx, r.entries)
	if err != nil {
		if azuredevops.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Reading the OAuth whitelist failed", err.Error())
		return
	}
	found, ok := oauthWhitelistFind(listed, want)
	if !ok {
		resp.State.RemoveResource(ctx)
		return
	}
	canonical, err := oauthWhitelistCanonical(want)
	if err != nil {
		resp.Diagnostics.AddError("Encoding the whitelist entry failed", err.Error())
		return
	}
	next, err := oauthWhitelistStateFrom(state.Entry.ValueString(), canonical, found)
	if err != nil {
		resp.Diagnostics.AddError("Encoding the whitelist entry failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &next)...)
}

// Update is never reached: the only writable attribute forces a new resource.
func (r *oauthWhitelistEntryResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Update is not supported",
		"a whitelist entry cannot be changed in place; the provider replaces it, so this call is a provider bug")
}

func (r *oauthWhitelistEntryResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if !r.ready(&resp.Diagnostics) {
		return
	}
	var state oauthWhitelistEntryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	want, err := oauthWhitelistParseEntry(state.Entry.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid entry in state", err.Error())
		return
	}
	listed, err := oauthWhitelistList(ctx, r.entries)
	if err != nil {
		resp.Diagnostics.AddError("Reading the OAuth whitelist failed", err.Error())
		return
	}
	found, ok := oauthWhitelistFind(listed, want)
	if !ok {
		return // already gone
	}
	// The entry is removed as the service lists it, so every field it keys on is sent.
	if err := r.entries.DeleteEntry(ctx, oauthwhitelist.DeleteEntryArgs{Entry: &found}); err != nil {
		if azuredevops.IsNotFound(err) {
			return // removed meanwhile
		}
		resp.Diagnostics.AddError("Removing the whitelist entry failed", err.Error())
		return
	}
	if _, err := r.waitListed(ctx, want, false); err != nil {
		resp.Diagnostics.AddError("The whitelist entry did not disappear from the list", err.Error())
	}
}

func (r *oauthWhitelistEntryResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	entry, err := oauthWhitelistParseEntry(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("the import ID is the whitelist entry as a JSON object: %s", err))
		return
	}
	canonical, err := oauthWhitelistCanonical(entry)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	// The refresh that follows checks the entry is listed and fills server_entry.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), oauthWhitelistEntryID(canonical))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("entry"), canonical)...)
}

// oauthWhitelistEntryValidator rejects a value that is not a non-empty JSON object.
type oauthWhitelistEntryValidator struct{}

func (oauthWhitelistEntryValidator) Description(context.Context) string {
	return "must be a JSON object with at least one field"
}

func (v oauthWhitelistEntryValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (oauthWhitelistEntryValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal([]byte(req.ConfigValue.ValueString()), &probe); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid whitelist entry", "the entry must be a JSON object: "+err.Error())
		return
	}
	if len(probe) == 0 {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid whitelist entry", "the entry must have at least one field")
	}
}
