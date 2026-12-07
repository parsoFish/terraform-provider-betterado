package identity

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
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
)

// Ensure interface compliance.
var (
	_ resource.Resource                = &identityClaimsResource{}
	_ resource.ResourceWithConfigure   = &identityClaimsResource{}
	_ resource.ResourceWithImportState = &identityClaimsResource{}
)

// identityClaimsResource is the resource for betterado_identity_claims: an
// organization identity created or bound from a claims source identity
// (PUT _apis/identities/claims). The Identity API has no delete route, so
// destroying the resource only removes it from state.
type identityClaimsResource struct {
	client *client.AggregatedClient
}

// NewIdentityClaimsResource returns a new resource for betterado_identity_claims.
func NewIdentityClaimsResource() resource.Resource {
	return &identityClaimsResource{}
}

type identityClaimsModel struct {
	ID                types.String `tfsdk:"id"`
	SourceDescriptor  types.String `tfsdk:"source_descriptor"`
	ProviderName      types.String `tfsdk:"provider_display_name"`
	Account           types.String `tfsdk:"account"`
	Mail              types.String `tfsdk:"mail"`
	Descriptor        types.String `tfsdk:"descriptor"`
	SubjectDescriptor types.String `tfsdk:"subject_descriptor"`
	DisplayName       types.String `tfsdk:"display_name"`
	IsActive          types.Bool   `tfsdk:"is_active"`
}

func (r *identityClaimsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_identity_claims"
}

func (r *identityClaimsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		Description: "Creates, or binds to, an organization identity from a claims source identity (a user known to an identity provider, " +
			"for instance a Microsoft Entra or Microsoft account user not yet in the organization). " +
			"The Identity API cannot delete an identity: destroying this resource only removes it from state. " +
			"Every input is immutable; changing one calls the service again, which binds the same identity.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				PlanModifiers: keep,
				Description:   "The identity id (storage key) of the created or bound identity.",
			},
			"source_descriptor": schema.StringAttribute{
				Required:      true,
				PlanModifiers: replace,
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				Description: "The claims descriptor of the source identity, in the form `Microsoft.IdentityModel.Claims.ClaimsIdentity;<provider id>\\<account>`. " +
					"After an import it holds the descriptor the identity has now.",
			},
			"provider_display_name": schema.StringAttribute{
				Optional:      true,
				PlanModifiers: replace,
				Description:   "The display name the source identity provider gives the identity.",
			},
			"account": schema.StringAttribute{
				Optional:      true,
				PlanModifiers: replace,
				Description:   "The account (sign-in name) property of the source identity.",
			},
			"mail": schema.StringAttribute{
				Optional:      true,
				PlanModifiers: replace,
				Description:   "The mail address property of the source identity.",
			},
			"descriptor": schema.StringAttribute{
				Computed:      true,
				PlanModifiers: keep,
				Description:   "The identity descriptor of the created or bound identity.",
			},
			"subject_descriptor": schema.StringAttribute{
				Computed:      true,
				PlanModifiers: keep,
				Description:   "The subject (graph) descriptor of the identity.",
			},
			"display_name": schema.StringAttribute{
				Computed:    true,
				Description: "The display name the service holds for the identity.",
			},
			"is_active": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the identity has a membership in any group of the organization.",
			},
		},
	}
}

func (r *identityClaimsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *identityClaimsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_identity_claims Create: provider client not configured")
		return
	}
	var plan identityClaimsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The write answers the bound identity: state is built from that response,
	// not from a read issued straight after the write.
	bound, err := r.client.IdentityClient.CreateOrBindWithClaims(ctx, identity.CreateOrBindWithClaimsArgs{
		SourceIdentity: identityClaimsExpand(plan),
	})
	if err != nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("creating or binding the claims identity %q: %v", plan.SourceDescriptor.ValueString(), err))
		return
	}
	if bound == nil || bound.Id == nil {
		resp.Diagnostics.AddError("Create error",
			fmt.Sprintf("the service answered no identity id when binding the claims identity %q", plan.SourceDescriptor.ValueString()))
		return
	}

	identityClaimsFlatten(&plan, bound)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *identityClaimsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_identity_claims Read: provider client not configured")
		return
	}
	var state identityClaimsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	identityID := state.ID.ValueString()
	found, err := r.client.IdentityClient.ReadIdentity(ctx, identity.ReadIdentityArgs{IdentityId: &identityID})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading identity %s: %v", identityID, err))
		return
	}
	if found == nil || found.Id == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	identityClaimsFlatten(&state, found)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update is never reached with a change: every configurable attribute forces
// replacement. It stores the plan so a computed-only refresh does not fail.
func (r *identityClaimsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan identityClaimsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete removes the resource from state only: the Identity API has no route
// that deletes an identity.
func (r *identityClaimsResource) Delete(_ context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.Diagnostics.AddWarning(
		"Identity not deleted",
		"The Azure DevOps Identity API has no route to delete an identity, so betterado_identity_claims was removed from state only. "+
			"The identity stays in the organization.",
	)
}

func (r *identityClaimsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, err := uuid.Parse(req.ID); err != nil {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("expected the identity id (a GUID), got %q: %v", req.ID, err))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
