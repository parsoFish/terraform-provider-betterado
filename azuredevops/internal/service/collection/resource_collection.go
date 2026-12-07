package collection

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/orgcollection"
)

var (
	_ resource.Resource                = &collectionResource{}
	_ resource.ResourceWithConfigure   = &collectionResource{}
	_ resource.ResourceWithImportState = &collectionResource{}
)

// collectionResource implements betterado_collection: the collection record of
// the Azure DevOps organization the provider's credentials belong to. Services
// serves only that one collection to a token (any other id is refused), and an
// organization cannot be created or deleted with one, so the resource adopts the
// collection: create reads it (renaming it when `name` differs), destroy only
// removes it from state.
type collectionResource struct {
	collections orgcollection.Client
	settle      collectionSettle
}

// NewCollectionResource returns a new framework resource for betterado_collection.
func NewCollectionResource() resource.Resource {
	return &collectionResource{}
}

// collectionModel is the Terraform state of betterado_collection.
type collectionModel struct {
	ID                 types.String `tfsdk:"id"`
	Name               types.String `tfsdk:"name"`
	Status             types.String `tfsdk:"status"`
	OwnerID            types.String `tfsdk:"owner_id"`
	TenantID           types.String `tfsdk:"tenant_id"`
	DateCreated        types.String `tfsdk:"date_created"`
	LastUpdated        types.String `tfsdk:"last_updated"`
	PreferredRegion    types.String `tfsdk:"preferred_region"`
	PreferredGeography types.String `tfsdk:"preferred_geography"`
}

func (r *collectionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_collection"
}

func collectionComputedString(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Computed:    true,
		Description: description,
	}
}

func (r *collectionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the collection record of the Azure DevOps organization the provider's credentials belong to. " +
			"Only that collection is addressable with a token, and an organization cannot be created or deleted with one: " +
			"creating the resource adopts the organization (renaming it when `name` differs) and destroying it only removes it from state, never the organization. " +
			"Renaming an organization changes its URL: update the provider's `org_service_url` before the next run.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The collection id.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The organization (collection) name. A different value renames the organization.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"status":              collectionComputedString("The collection status, for example `enabled`."),
			"owner_id":            collectionComputedString("The id of the collection owner."),
			"tenant_id":           collectionComputedString("The id of the Entra tenant the organization is connected to, when it is."),
			"date_created":        collectionComputedString("When the collection was created."),
			"last_updated":        collectionComputedString("When the collection was last updated."),
			"preferred_region":    collectionComputedString("The preferred region of the collection."),
			"preferred_geography": collectionComputedString("The preferred geography of the collection."),
		},
	}
}

func (r *collectionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c, ok := collectionConfigure(req.ProviderData, &resp.Diagnostics); ok {
		r.collections = c
	}
}

// apply sets every attribute except nothing-to-configure ones from a collection record.
func (m *collectionModel) apply(c *orgcollection.Collection) {
	m.ID = types.StringValue(c.ID)
	m.Name = types.StringValue(c.Name)
	m.Status = types.StringValue(c.Status)
	m.OwnerID = types.StringValue(c.Owner)
	m.TenantID = types.StringValue(c.TenantID)
	m.DateCreated = types.StringValue(c.DateCreated)
	m.LastUpdated = types.StringValue(c.LastUpdated)
	m.PreferredRegion = types.StringValue(c.PreferredRegion)
	m.PreferredGeography = types.StringValue(c.PreferredGeography)
}

// readOwn reads the credentials' collection and checks it is the one asked for
// (id empty or "me" accepts it).
func (r *collectionResource) readOwn(ctx context.Context, id string) (*orgcollection.Collection, error) {
	own, err := r.collections.GetCollection(ctx)
	if err != nil {
		return nil, err
	}
	if id != "" && !strings.EqualFold(id, orgcollection.MeAlias) && !strings.EqualFold(id, own.ID) {
		return nil, fmt.Errorf("collection %q is not the collection of the provider's credentials: %w", id, errCollectionNotOwn)
	}
	return own, nil
}

// ensureName renames the collection when its name is not name, and returns the
// record that reflects it: the write's own answer, else a bounded poll.
func (r *collectionResource) ensureName(ctx context.Context, current *orgcollection.Collection, name string) (*orgcollection.Collection, error) {
	if current.Name == name {
		return current, nil
	}
	renamed, err := r.collections.RenameCollection(ctx, current.ID, name)
	if err != nil {
		return nil, fmt.Errorf("renaming the collection: %w", err)
	}
	if renamed != nil && renamed.Name == name {
		return renamed, nil
	}
	var last *orgcollection.Collection
	err = collectionWaitUntil(ctx, r.settle, "the new collection name to be served", func(ctx context.Context) (bool, error) {
		got, err := r.readOwn(ctx, current.ID)
		if err != nil {
			return false, fmt.Errorf("reading the collection after the rename (an organization renamed to a new URL needs the provider re-pointed): %w", err)
		}
		last = got
		return got.Name == name, nil
	})
	return last, err
}

func (r *collectionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !collectionReady(r.collections, "betterado_collection", &resp.Diagnostics) {
		return
	}
	var plan collectionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	current, err := r.readOwn(ctx, "")
	if err != nil {
		resp.Diagnostics.AddError("Reading the collection failed", err.Error())
		return
	}
	got, err := r.ensureName(ctx, current, plan.Name.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Setting the collection name failed", err.Error())
		return
	}
	plan.apply(got)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *collectionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !collectionReady(r.collections, "betterado_collection", &resp.Diagnostics) {
		return
	}
	var state collectionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := r.readOwn(ctx, state.ID.ValueString())
	if err != nil {
		if orgcollection.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Reading the collection failed", err.Error())
		return
	}
	state.apply(got)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *collectionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if !collectionReady(r.collections, "betterado_collection", &resp.Diagnostics) {
		return
	}
	var plan, state collectionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	current, err := r.readOwn(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Reading the collection failed", err.Error())
		return
	}
	got, err := r.ensureName(ctx, current, plan.Name.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Setting the collection name failed", err.Error())
		return
	}
	plan.apply(got)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete removes the collection from state only: an organization cannot be
// deleted with a token, and deleting one is irreversible.
func (r *collectionResource) Delete(_ context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.Diagnostics.AddWarning(
		"The organization was not deleted",
		"betterado_collection only removes the organization from Terraform state; the Azure DevOps organization itself is left as it is.",
	)
}

func (r *collectionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID == "" {
		resp.Diagnostics.AddError("Invalid import ID", "the import ID is the collection id of the provider's organization")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
