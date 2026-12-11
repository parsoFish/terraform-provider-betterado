package identity

import (
	"context"
	"fmt"
	"sort"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Ensure interface compliance.
var (
	_ resource.Resource                = &identityResource{}
	_ resource.ResourceWithConfigure   = &identityResource{}
	_ resource.ResourceWithImportState = &identityResource{}
)

// identityResource is the terraform-plugin-framework resource for betterado_identity: the
// settings an identity carries (its custom display name and properties). The identity
// itself is never created or deleted; creating the resource records the settings it
// carries and destroying the resource puts them back.
type identityResource struct {
	client *client.AggregatedClient
}

// NewIdentityResource returns a new framework resource for betterado_identity.
func NewIdentityResource() resource.Resource {
	return &identityResource{}
}

// identityResourceModel is the tfsdk model for the resource.
type identityResourceModel struct {
	ID                  types.String `tfsdk:"id"`
	IdentityID          types.String `tfsdk:"identity_id"`
	CustomDisplayName   types.String `tfsdk:"custom_display_name"`
	Properties          types.Map    `tfsdk:"properties"`
	AllowMetadataUpdate types.Bool   `tfsdk:"allow_metadata_update"`
	Descriptor          types.String `tfsdk:"descriptor"`
	SubjectDescriptor   types.String `tfsdk:"subject_descriptor"`
	ProviderDisplayName types.String `tfsdk:"provider_display_name"`
}

func (r *identityResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_identity"
}

func (r *identityResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	computedFromState := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{
			Computed:      true,
			Description:   desc,
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		}
	}
	resp.Schema = schema.Schema{
		Description: "Manages the settings an Azure DevOps identity carries: its custom display name and properties. " +
			"The identity must exist; it is not created or deleted by this resource. Creating the resource adopts the identity's settings: the custom display name (when one is configured) and what the identity holds for each managed property name are recorded, and destroying the resource puts the recorded values back and removes only the properties the identity did not hold before. " +
			"An imported resource has no record, so destroying it leaves the identity as it is. " +
			"The recorded prior values are kept in the resource's state (as private data) until it is destroyed. " +
			"Requires the permission to manage identities.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The identity id.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"identity_id": schema.StringAttribute{
				Required:      true,
				Description:   "The id (storage key) of the identity to manage. Changing it replaces the resource.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{validate.UUIDString()},
			},
			"custom_display_name": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "The custom display name of the identity. An empty string clears it. When not set, the name the identity has is left alone and reported.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"properties": schema.MapAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Properties to set on the identity, name to string value. Only the properties named here are managed and read back; removing a name removes the property.",
				Validators:  []validator.Map{mapvalidator.KeysAre(stringvalidator.LengthAtLeast(1))},
			},
			"allow_metadata_update": schema.BoolAttribute{
				Optional: true,
				Description: "When set, the change is sent through the batch identity update with `allowMetaDataUpdate` set to this value, " +
					"and an update the service reports as not applied is an error. When unset, the single identity update is used.",
			},
			"descriptor":            computedFromState("The legacy identity descriptor."),
			"subject_descriptor":    computedFromState("The Graph subject descriptor."),
			"provider_display_name": computedFromState("The display name given by the source identity provider."),
		},
	}
}

func (r *identityResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *identityResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan identityResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.configured(&resp.Diagnostics) {
		return
	}
	manageName := !plan.CustomDisplayName.IsNull() && !plan.CustomDisplayName.IsUnknown()
	r.apply(ctx, &plan, nil, &resp.Diagnostics, identityAdoptHooks{
		read: r.recordPrior(ctx, resp.Private, manageName),
		// The write is accepted: keep the resource (and its record) tracked even
		// when waiting for the identity to show it fails.
		written: func() { resp.Diagnostics.Append(adoption.Keep(ctx, &resp.State, &plan)...) },
	})
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *identityResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, prior identityResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() || !r.configured(&resp.Diagnostics) {
		return
	}
	r.apply(ctx, &plan, &prior, &resp.Diagnostics, identityAdoptHooks{read: r.extendPrior(ctx, resp.Private)})
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *identityResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state identityResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.configured(&resp.Diagnostics) {
		return
	}
	id, err := uuid.Parse(state.IdentityID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid identity id", fmt.Sprintf("%q is not a UUID: %v", state.IdentityID.ValueString(), err))
		return
	}

	managed, diags := identityManagedNames(ctx, state.Properties)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	rec, err := identityReadSettings(ctx, r.client, id, managed)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("Reading identity %s: %v", id, err))
		return
	}
	if rec == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(identityResourceFlatten(ctx, rec, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *identityResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state identityResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.configured(&resp.Diagnostics) {
		return
	}
	id, err := uuid.Parse(state.IdentityID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid identity id", fmt.Sprintf("%q is not a UUID: %v", state.IdentityID.ValueString(), err))
		return
	}

	managed, diags := identityManagedNames(ctx, state.Properties)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.restorePrior(ctx, req.Private, id, managed, boolRef(state.AllowMetadataUpdate))...)
}

func (r *identityResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, err := uuid.Parse(req.ID); err != nil {
		resp.Diagnostics.AddError("Invalid import id", fmt.Sprintf("expected the identity id (a UUID), got %q: %v", req.ID, err))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("identity_id"), req.ID)...)
}

func (r *identityResource) configured(diags *diag.Diagnostics) bool {
	if r.client == nil {
		diags.AddError("Client not configured", "betterado_identity: provider client not configured")
		return false
	}
	return true
}

// apply writes the planned settings (the difference to prior, when there is one), waits for
// the service to serve them and fills the plan with what the identity then carries.
func (r *identityResource) apply(ctx context.Context, plan, prior *identityResourceModel, diags *diag.Diagnostics, hooks identityAdoptHooks) {
	id, err := uuid.Parse(plan.IdentityID.ValueString())
	if err != nil {
		diags.AddError("Invalid identity id", fmt.Sprintf("%q is not a UUID: %v", plan.IdentityID.ValueString(), err))
		return
	}

	settings, d := identitySettingsFromPlan(ctx, plan, prior)
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	managed, d := identityManagedNames(ctx, plan.Properties)
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	readNames := append(append([]string{}, managed...), settings.clear...)

	existing, err := identityReadSettings(ctx, r.client, id, []string{identityRecordAllProps})
	if err != nil {
		diags.AddError("Read error", fmt.Sprintf("Reading identity %s: %v", id, err))
		return
	}
	if existing == nil {
		diags.AddError("Identity not found", fmt.Sprintf("no identity has the id %s", id))
		return
	}

	if hooks.read != nil {
		diags.Append(hooks.read(existing, managed, settings)...)
		if diags.HasError() {
			return
		}
	}

	rec := existing
	if !settings.empty() {
		if err := identityWriteSettings(ctx, r.client, id, existing, settings); err != nil {
			diags.AddError("Update error", err.Error())
			return
		}
		if hooks.written != nil {
			plan.ID = types.StringValue(id.String())
			hooks.written()
		}
		rec, err = identityWaitReflected(ctx, r.client, id, readNames, settings)
		if err != nil {
			diags.AddError("Update error", err.Error())
			return
		}
	} else if len(managed) > 0 {
		if rec, err = identityReadSettings(ctx, r.client, id, managed); err != nil || rec == nil {
			diags.AddError("Read error", fmt.Sprintf("Reading identity %s: %v", id, err))
			return
		}
	}

	plan.ID = types.StringValue(id.String())
	diags.Append(identityResourceFlatten(ctx, rec, plan)...)
}

// identitySettingsFromPlan derives what to write: the planned custom display name, the
// planned properties and, on an update, the properties the plan no longer carries. Only a
// change is written.
func identitySettingsFromPlan(ctx context.Context, plan, prior *identityResourceModel) (identitySettings, diag.Diagnostics) {
	var diags diag.Diagnostics
	s := identitySettings{allowMetadataUpdate: boolRef(plan.AllowMetadataUpdate)}

	if !plan.CustomDisplayName.IsNull() && !plan.CustomDisplayName.IsUnknown() {
		if prior == nil || prior.CustomDisplayName.IsNull() || prior.CustomDisplayName.ValueString() != plan.CustomDisplayName.ValueString() {
			s.customDisplayName = converter.String(plan.CustomDisplayName.ValueString())
		}
	}

	planned := map[string]string{}
	if !plan.Properties.IsNull() && !plan.Properties.IsUnknown() {
		diags.Append(plan.Properties.ElementsAs(ctx, &planned, false)...)
	}
	previous := map[string]string{}
	if prior != nil && !prior.Properties.IsNull() && !prior.Properties.IsUnknown() {
		diags.Append(prior.Properties.ElementsAs(ctx, &previous, false)...)
	}
	if diags.HasError() {
		return s, diags
	}

	s.set = map[string]string{}
	for name, value := range planned {
		if old, had := previous[name]; !had || old != value {
			s.set[name] = value
		}
	}
	for name := range previous {
		if _, still := planned[name]; !still {
			s.clear = append(s.clear, name)
		}
	}
	sort.Strings(s.clear)
	return s, diags
}

// identityManagedNames lists the property names the model manages, sorted.
func identityManagedNames(ctx context.Context, props types.Map) ([]string, diag.Diagnostics) {
	if props.IsNull() || props.IsUnknown() {
		return nil, nil
	}
	m := map[string]string{}
	diags := props.ElementsAs(ctx, &m, false)
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, diags
}

// identityResourceFlatten copies what the identity carries onto the model. Properties are
// limited to the names the model already manages; an unmanaged bag stays null.
func identityResourceFlatten(ctx context.Context, rec *identity.Identity, model *identityResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	model.Descriptor = identityRecordString(rec.Descriptor)
	model.SubjectDescriptor = identityRecordString(rec.SubjectDescriptor)
	model.ProviderDisplayName = identityRecordString(rec.ProviderDisplayName)
	if rec.CustomDisplayName != nil {
		model.CustomDisplayName = types.StringValue(*rec.CustomDisplayName)
	} else {
		model.CustomDisplayName = types.StringValue("")
	}

	if model.Properties.IsNull() || model.Properties.IsUnknown() {
		model.Properties = types.MapNull(types.StringType)
		return diags
	}
	managed, d := identityManagedNames(ctx, model.Properties)
	diags.Append(d...)
	all, err := identityRecordPropertiesToMap(rec.Properties)
	if err != nil {
		diags.AddError("Read error", fmt.Sprintf("Reading identity properties: %v", err))
		return diags
	}
	kept := map[string]string{}
	for _, name := range managed {
		if value, ok := all[name]; ok {
			kept[name] = value
		}
	}
	model.Properties, d = types.MapValueFrom(ctx, types.StringType, kept)
	diags.Append(d...)
	return diags
}

func boolRef(v types.Bool) *bool {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	b := v.ValueBool()
	return &b
}
