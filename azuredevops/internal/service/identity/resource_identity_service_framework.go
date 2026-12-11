package identity

import (
	"context"
	"fmt"

	"github.com/google/uuid"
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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Ensure interface compliance.
var (
	_ resource.Resource                = &identityServiceResource{}
	_ resource.ResourceWithConfigure   = &identityServiceResource{}
	_ resource.ResourceWithImportState = &identityServiceResource{}
)

// identityServiceResource is the terraform-plugin-framework resource for
// betterado_identity_service: a framework identity created through the IMS
// "Identity" route (PUT _apis/identities/identity). The route has no update
// and no delete counterpart.
type identityServiceResource struct {
	client *client.AggregatedClient
}

// NewIdentityServiceResource returns a new framework resource for betterado_identity_service.
func NewIdentityServiceResource() resource.Resource {
	return &identityServiceResource{}
}

// identityServiceResourceModel is the tfsdk model for the resource.
type identityServiceResourceModel struct {
	ID                types.String `tfsdk:"id"`
	DisplayName       types.String `tfsdk:"display_name"`
	Identifier        types.String `tfsdk:"identifier"`
	IdentityType      types.String `tfsdk:"identity_type"`
	Role              types.String `tfsdk:"role"`
	Descriptor        types.String `tfsdk:"descriptor"`
	SubjectDescriptor types.String `tfsdk:"subject_descriptor"`
}

// identityServiceTypes are the framework identity types the service accepts.
func identityServiceTypes() []string {
	return []string{
		string(identity.FrameworkIdentityTypeValues.None),
		string(identity.FrameworkIdentityTypeValues.ServiceIdentity),
		string(identity.FrameworkIdentityTypeValues.AggregateIdentity),
		string(identity.FrameworkIdentityTypeValues.ImportedIdentity),
	}
}

// identityServiceReplaceUnlessAdopted forces a replacement when a creation-only
// argument changes, but not when the state does not hold the argument yet: an imported
// identity cannot be read back, so the first apply records the configured value in
// state without calling the service.
func identityServiceReplaceUnlessAdopted() planmodifier.String {
	return stringplanmodifier.RequiresReplaceIf(
		func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
			resp.RequiresReplace = !req.StateValue.IsNull()
		},
		"Changing a creation-only argument of a framework identity replaces the resource; an imported identity only records it.",
		"Changing a creation-only argument of a framework identity replaces the resource; an imported identity only records it.",
	)
}

func (r *identityServiceResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_identity_service"
}

func (r *identityServiceResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	computed := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{
			Computed:      true,
			Description:   desc,
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		}
	}
	resp.Schema = schema.Schema{
		Description: "Creates a framework identity (a service, aggregate or imported identity) in the Azure DevOps host. " +
			"Requires host-level permission to create identities. The service offers no way to change or delete a framework identity: " +
			"changing an argument replaces the resource, and destroying it only removes it from Terraform state; the identity stays in the organization.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The id of the identity the service created. Used to import the resource.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"display_name": schema.StringAttribute{
				Required:      true,
				Description:   "The display name of the identity.",
				PlanModifiers: []planmodifier.String{identityServiceReplaceUnlessAdopted()},
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"identifier": schema.StringAttribute{
				Required:      true,
				Description:   "The identifier of the identity within its identity type.",
				PlanModifiers: []planmodifier.String{identityServiceReplaceUnlessAdopted()},
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"identity_type": schema.StringAttribute{
				Required:      true,
				Description:   "The framework identity type: one of `none`, `serviceIdentity`, `aggregateIdentity` or `importedIdentity`.",
				PlanModifiers: []planmodifier.String{identityServiceReplaceUnlessAdopted()},
				Validators:    []validator.String{stringvalidator.OneOf(identityServiceTypes()...)},
			},
			"role": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The role of the identity. Empty when none was given.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					identityServiceReplaceUnlessAdopted(),
				},
			},
			"descriptor":         computed("The legacy identity descriptor of the created identity."),
			"subject_descriptor": computed("The Graph subject descriptor of the created identity."),
		},
	}
}

func (r *identityServiceResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *identityServiceResource) configured(diags *diag.Diagnostics) bool {
	if r.client == nil {
		diags.AddError("Client not configured", "betterado_identity_service: provider client not configured")
		return false
	}
	return true
}

// identityServiceExpand builds the creation request from the plan.
func identityServiceExpand(plan *identityServiceResourceModel) *identity.FrameworkIdentityInfo {
	identityType := identity.FrameworkIdentityType(plan.IdentityType.ValueString())
	info := &identity.FrameworkIdentityInfo{
		DisplayName:  converter.String(plan.DisplayName.ValueString()),
		Identifier:   converter.String(plan.Identifier.ValueString()),
		IdentityType: &identityType,
	}
	if !plan.Role.IsNull() && !plan.Role.IsUnknown() && plan.Role.ValueString() != "" {
		info.Role = converter.String(plan.Role.ValueString())
	}
	return info
}

// identityServiceFlatten copies what the service returned onto the model. The creation
// arguments stay as configured: the identity record does not echo them back.
func identityServiceFlatten(rec *identity.Identity, model *identityServiceResourceModel) {
	if rec.Id != nil {
		model.ID = types.StringValue(rec.Id.String())
	}
	model.Descriptor = identityServiceString(rec.Descriptor)
	model.SubjectDescriptor = identityServiceString(rec.SubjectDescriptor)
}

func identityServiceString(s *string) types.String {
	if s == nil {
		return types.StringValue("")
	}
	return types.StringValue(*s)
}

func (r *identityServiceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan identityServiceResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.configured(&resp.Diagnostics) {
		return
	}

	// The state is built from the write's own response, never from a read straight after
	// the write: the service can still answer 404 for a few seconds.
	rec, err := r.client.IdentityClient.CreateIdentity(ctx, identity.CreateIdentityArgs{
		FrameworkIdentityInfo: identityServiceExpand(&plan),
	})
	if err != nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("Creating framework identity %q: %v", plan.DisplayName.ValueString(), err))
		return
	}
	if rec == nil || rec.Id == nil || *rec.Id == uuid.Nil {
		resp.Diagnostics.AddError("Create error",
			fmt.Sprintf("The service accepted the framework identity %q but returned no identity id; it cannot be tracked.", plan.DisplayName.ValueString()))
		return
	}

	identityServiceFlatten(rec, &plan)
	if plan.Role.IsUnknown() || plan.Role.IsNull() {
		plan.Role = types.StringValue("")
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *identityServiceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state identityServiceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.configured(&resp.Diagnostics) {
		return
	}

	id := state.ID.ValueString()
	rec, err := r.client.IdentityClient.ReadIdentity(ctx, identity.ReadIdentityArgs{IdentityId: &id})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("Reading framework identity %s: %v", id, err))
		return
	}
	if rec == nil || rec.Id == nil {
		// The service answers an unknown id with an empty record.
		resp.State.RemoveResource(ctx)
		return
	}

	identityServiceFlatten(rec, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update only runs to record a creation-only argument an imported identity did not have in
// state (every other change replaces the resource); there is nothing to send.
func (r *identityServiceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, prior identityServiceResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = prior.ID
	plan.Descriptor = prior.Descriptor
	plan.SubjectDescriptor = prior.SubjectDescriptor
	if plan.Role.IsUnknown() || plan.Role.IsNull() {
		plan.Role = types.StringValue("")
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete drops the resource from state. The service has no route to delete a framework identity.
func (r *identityServiceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state identityServiceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.AddWarning(
		"Framework identity not deleted",
		fmt.Sprintf("The service has no route to delete a framework identity: %q (%s) was removed from Terraform state and stays in the organization.",
			state.DisplayName.ValueString(), state.ID.ValueString()),
	)
}

func (r *identityServiceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, err := uuid.Parse(req.ID); err != nil {
		resp.Diagnostics.AddError("Invalid import id", fmt.Sprintf("expected the identity id (a UUID), got %q: %v", req.ID, err))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
