package organizationaccount

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	sdk "github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/organizationaccount"
)

var (
	_ resource.Resource                = (*organizationAccountResource)(nil)
	_ resource.ResourceWithConfigure   = (*organizationAccountResource)(nil)
	_ resource.ResourceWithImportState = (*organizationAccountResource)(nil)
)

type organizationAccountResource struct {
	client *client.AggregatedClient
}

// NewOrganizationAccountResource returns the betterado_organization resource.
func NewOrganizationAccountResource() resource.Resource {
	return &organizationAccountResource{}
}

func (r *organizationAccountResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_organization"
}

func organizationAccountStableString(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Computed:      true,
		Description:   description,
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

func (r *organizationAccountResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Adopts the Azure DevOps organization the provider is configured for, so that its account-level record " +
			"is available as a resource. Azure DevOps Services serves only the `Me` alias of the organization route to a " +
			"personal access token, so the resource neither creates, renames, moves nor deletes an organization: creating " +
			"it adopts the organization in the provider configuration, and destroying it only removes it from state.",
		Attributes: map[string]schema.Attribute{
			"id": organizationAccountStableString("The organization id."),
			"name": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "The organization name. When set it must be the name of the organization the provider is " +
					"configured for; changing it replaces the resource (a destroy that only removes state).",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"type":                organizationAccountStableString("The organization type, for example `Organization` or `Personal`."),
			"status":              schema.StringAttribute{Computed: true, Description: "The organization status, for example `Enabled`."},
			"preferred_region":    organizationAccountStableString("The region the organization is hosted in."),
			"preferred_geography": organizationAccountStableString("The geography the organization is hosted in."),
			"collections": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The collections of the organization.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":   schema.StringAttribute{Computed: true, Description: "The collection id."},
						"name": schema.StringAttribute{Computed: true, Description: "The collection name."},
						"data": schema.MapAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "Extra data of the collection. A value that is not a string is held as its JSON text.",
						},
					},
				},
			},
			"date_created": organizationAccountStableString("When the organization was created (RFC 3339)."),
			"last_updated": schema.StringAttribute{Computed: true, Description: "When the organization was last updated (RFC 3339)."},
			"properties": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The properties of the organization. A value that is not a string is held as its JSON text.",
			},
		},
	}
}

func (r *organizationAccountResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type", fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	r.client = c
}

// organizationAccountAdopt reads the organization and refuses a name that is
// not the organization's own.
func (r *organizationAccountResource) organizationAccountAdopt(ctx context.Context, wanted types.String) (*sdk.Organization, error) {
	org, err := organizationAccountRead(ctx, r.client)
	if err != nil {
		return nil, err
	}
	if !wanted.IsNull() && !wanted.IsUnknown() && wanted.ValueString() != "" &&
		(org.Name == nil || *org.Name != wanted.ValueString()) {
		return nil, fmt.Errorf("name %q is not the organization the provider is configured for; "+
			"this resource adopts that organization and cannot create or rename one", wanted.ValueString())
	}
	return org, nil
}

func (r *organizationAccountResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan organizationAccountModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	org, err := r.organizationAccountAdopt(ctx, plan.Name)
	if err != nil {
		resp.Diagnostics.AddError("Adopting the organization", err.Error())
		return
	}
	state, diags := organizationAccountFlatten(org)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *organizationAccountResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var prior organizationAccountModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	org, err := organizationAccountRead(ctx, r.client)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Reading the organization", err.Error())
		return
	}
	// The record is the one the credentials belong to; a different id means the
	// resource (or an import id) names an organization this provider cannot see.
	if org.Id == nil || *org.Id != prior.ID.ValueString() {
		resp.State.RemoveResource(ctx)
		return
	}
	state, diags := organizationAccountFlatten(org)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update is reached only when nothing writable changed: name replaces, every
// other attribute is computed. It refreshes the record and writes nothing.
func (r *organizationAccountResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan organizationAccountModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	org, err := r.organizationAccountAdopt(ctx, plan.Name)
	if err != nil {
		resp.Diagnostics.AddError("Reading the organization", err.Error())
		return
	}
	state, diags := organizationAccountFlatten(org)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Delete removes the resource from state. The organization is never deleted.
func (r *organizationAccountResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
	// Nothing to do: removing the resource from state is the whole of the delete.
}

func (r *organizationAccountResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
