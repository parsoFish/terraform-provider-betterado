package collection

import (
	"context"
	"encoding/base64"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/orgcollection"
)

var (
	_ resource.Resource                = &collectionAvatarResource{}
	_ resource.ResourceWithConfigure   = &collectionAvatarResource{}
	_ resource.ResourceWithImportState = &collectionAvatarResource{}
)

// collectionAvatarResource implements betterado_collection_avatar: the avatar
// image of the organization (collection) the provider's credentials belong to.
type collectionAvatarResource struct {
	avatars orgcollection.Client
	settle  collectionSettle
}

// NewCollectionAvatarResource returns a new framework resource for betterado_collection_avatar.
func NewCollectionAvatarResource() resource.Resource {
	return &collectionAvatarResource{}
}

// collectionAvatarModel is the Terraform state of betterado_collection_avatar.
type collectionAvatarModel struct {
	ID           types.String `tfsdk:"id"`
	CollectionID types.String `tfsdk:"collection_id"`
	Value        types.String `tfsdk:"value"`
	ContentType  types.String `tfsdk:"content_type"`
	SizeBytes    types.Int64  `tfsdk:"size_bytes"`
	SHA256       types.String `tfsdk:"sha256"`
}

func (r *collectionAvatarResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_collection_avatar"
}

func (r *collectionAvatarResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the avatar image of the Azure DevOps organization (collection) the provider's credentials belong to. " +
			"Every organization has an avatar (a generated one until an image is set), so creating the resource adopts it: the avatar the organization serves is recorded and then replaced by the configured image. " +
			"Destroying the resource puts the recorded avatar back: an uploaded image is uploaded again, a generated avatar is restored by resetting the avatar. " +
			"The service re-encodes images, so the image bytes cannot be compared; the restore is confirmed by reading back that a generated avatar is served again, or that an uploaded one is served whose stamp (ETag) differs from the stamp of the image Terraform wrote. " +
			"An imported resource has no recorded avatar, so destroying it leaves the avatar as it is. The service re-encodes an uploaded image, so after a refresh " +
			"`value` is only replaced when the served image no longer is the one this resource last saw (drift).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The collection id the avatar belongs to (the same as `collection_id`).",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"collection_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The id of the collection. Defaults to the collection the provider's credentials belong to. Changing it forces a new resource.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"value": schema.StringAttribute{
				Required:    true,
				Description: "The avatar image, base64-encoded (for example `filebase64(\"avatar.png\")`).",
				Validators: []validator.String{
					collectionAvatarBase64Validator{},
				},
			},
			"content_type": schema.StringAttribute{
				Computed:    true,
				Description: "The media type the service serves the avatar as.",
			},
			"size_bytes": schema.Int64Attribute{
				Computed:    true,
				Description: "The size in bytes of the avatar image the service serves.",
			},
			"sha256": schema.StringAttribute{
				Computed:    true,
				Description: "The hex SHA-256 of the avatar image the service serves; a change outside Terraform shows up as drift of `value`.",
			},
		},
	}
}

func (r *collectionAvatarResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c, ok := collectionConfigure(req.ProviderData, &resp.Diagnostics); ok {
		r.avatars = c
	}
}

// apply sets the computed fields from a served image.
func (m *collectionAvatarModel) apply(img *orgcollection.Image) {
	m.ContentType = types.StringValue(img.ContentType)
	m.SizeBytes = types.Int64Value(int64(len(img.Data)))
	m.SHA256 = types.StringValue(collectionImageDigest(img.Data))
}

// waitChanged reads the avatar until the served image differs from the one with
// digest before (the write is visible) and returns that read.
func (r *collectionAvatarResource) waitChanged(ctx context.Context, collectionID, before string) (*orgcollection.Image, error) {
	var last *orgcollection.Image
	err := collectionWaitUntil(ctx, r.settle, "the new avatar to be served", func(ctx context.Context) (bool, error) {
		img, err := r.avatars.GetAvatar(ctx, collectionID)
		if err != nil {
			return false, fmt.Errorf("reading avatar of collection %q: %w", collectionID, err)
		}
		last = img
		return collectionImageDigest(img.Data) != before, nil
	})
	return last, err
}

// send decodes and uploads the base64 value.
func (r *collectionAvatarResource) send(ctx context.Context, collectionID, value string) error {
	image, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return fmt.Errorf("decoding value: %w", err)
	}
	if err := r.avatars.SetAvatar(ctx, collectionID, image); err != nil {
		return fmt.Errorf("setting the avatar: %w", err)
	}
	return nil
}

// upload sends the value, then waits until the served image changed.
func (r *collectionAvatarResource) upload(ctx context.Context, collectionID, value, before string) (*orgcollection.Image, error) {
	if err := r.send(ctx, collectionID, value); err != nil {
		return nil, err
	}
	return r.waitChanged(ctx, collectionID, before)
}

func (r *collectionAvatarResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !collectionReady(r.avatars, "betterado_collection_avatar", &resp.Diagnostics) {
		return
	}
	var plan collectionAvatarModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	collectionID, err := collectionOwnID(ctx, r.avatars, plan.CollectionID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Resolving the collection failed", err.Error())
		return
	}
	before, err := r.avatars.GetAvatar(ctx, collectionID)
	if err != nil {
		resp.Diagnostics.AddError("Reading the current collection avatar failed", err.Error())
		return
	}
	// Every collection has an avatar: record the one it serves before the write
	// so that destroy can put it back.
	prior, err := collectionAvatarPriorOf(collectionID, before)
	if err != nil {
		resp.Diagnostics.AddError("Recording the existing collection avatar failed", err.Error())
		return
	}
	resp.Diagnostics.Append(adoption.Record(ctx, resp.Private, collectionAvatarPriorKey, prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue(collectionID)
	plan.CollectionID = types.StringValue(collectionID)
	if err := r.send(ctx, collectionID, plan.Value.ValueString()); err != nil {
		resp.Diagnostics.AddError("Setting the collection avatar failed", err.Error())
		return
	}
	// The write is accepted: keep the resource (and its record) tracked even
	// when waiting for the image to be served fails.
	resp.Diagnostics.Append(adoption.Keep(ctx, &resp.State, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	img, err := r.waitChanged(ctx, collectionID, collectionImageDigest(before.Data))
	if err != nil {
		resp.Diagnostics.AddError("Setting the collection avatar failed", err.Error())
		return
	}
	plan.apply(img)
	resp.Diagnostics.Append(adoption.Record(ctx, resp.Private, collectionAvatarOwnStampKey, img.Stamp)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *collectionAvatarResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !collectionReady(r.avatars, "betterado_collection_avatar", &resp.Diagnostics) {
		return
	}
	var state collectionAvatarModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	collectionID := state.ID.ValueString()
	img, err := r.avatars.GetAvatar(ctx, collectionID)
	if err != nil {
		if orgcollection.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Reading the collection avatar failed", err.Error())
		return
	}
	served := collectionImageDigest(img.Data)
	if state.Value.IsNull() || state.Value.ValueString() == "" || (!state.SHA256.IsNull() && state.SHA256.ValueString() != served) {
		// Import, or the image was replaced outside Terraform: take what the service serves.
		state.Value = types.StringValue(base64.StdEncoding.EncodeToString(img.Data))
	}
	state.CollectionID = types.StringValue(collectionID)
	state.apply(img)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *collectionAvatarResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if !collectionReady(r.avatars, "betterado_collection_avatar", &resp.Diagnostics) {
		return
	}
	var plan, state collectionAvatarModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	collectionID := state.ID.ValueString()
	current, err := r.avatars.GetAvatar(ctx, collectionID)
	if err != nil {
		resp.Diagnostics.AddError("Reading the current collection avatar failed", err.Error())
		return
	}
	img, err := r.upload(ctx, collectionID, plan.Value.ValueString(), collectionImageDigest(current.Data))
	if err != nil {
		resp.Diagnostics.AddError("Setting the collection avatar failed", err.Error())
		return
	}
	plan.ID = state.ID
	plan.CollectionID = state.CollectionID
	plan.apply(img)
	resp.Diagnostics.Append(adoption.Record(ctx, resp.Private, collectionAvatarOwnStampKey, img.Stamp)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *collectionAvatarResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if !collectionReady(r.avatars, "betterado_collection_avatar", &resp.Diagnostics) {
		return
	}
	var state collectionAvatarModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.restorePrior(ctx, req.Private, state.ID.ValueString())...)
}

func (r *collectionAvatarResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID == "" {
		resp.Diagnostics.AddError("Invalid import ID", "the import ID is the collection id")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("collection_id"), req.ID)...)
}

// collectionAvatarBase64Validator rejects a value that is not a non-empty
// standard-base64 string.
type collectionAvatarBase64Validator struct{}

func (collectionAvatarBase64Validator) Description(context.Context) string {
	return "value must be a non-empty standard base64 string (the encoded image)"
}

func (v collectionAvatarBase64Validator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v collectionAvatarBase64Validator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	decoded, err := base64.StdEncoding.DecodeString(req.ConfigValue.ValueString())
	if err != nil || len(decoded) == 0 {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid avatar image", v.Description(ctx))
	}
}
