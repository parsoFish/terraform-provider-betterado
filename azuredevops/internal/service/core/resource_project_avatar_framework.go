package core

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*ProjectAvatarResource)(nil)
	_ resource.ResourceWithConfigure   = (*ProjectAvatarResource)(nil)
	_ resource.ResourceWithImportState = (*ProjectAvatarResource)(nil)
)

// ProjectAvatarResource is the terraform-plugin-framework implementation of
// betterado_project_avatar.
type ProjectAvatarResource struct {
	client *client.AggregatedClient
}

// NewProjectAvatarResource returns a new resource.Resource.
func NewProjectAvatarResource() resource.Resource {
	return &ProjectAvatarResource{}
}

type projectAvatarModel struct {
	ID          types.String `tfsdk:"id"`
	ProjectID   types.String `tfsdk:"project_id"`
	Image       types.String `tfsdk:"image"`
	ImageSHA256 types.String `tfsdk:"image_sha256"`
}

func (r *ProjectAvatarResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_project_avatar"
}

func (r *ProjectAvatarResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the avatar of an Azure DevOps project. The service cannot read an avatar back, so drift of the image outside Terraform is not detected. Destroying the resource removes the avatar.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The project id.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The UUID of the project.",
				Validators:    []validator.String{stringvalidator.RegexMatches(projectAvatarProjectIDPattern, "must be a valid UUID")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"image": schema.StringAttribute{
				Required:    true,
				Description: "The avatar image (PNG or JPEG), base64 encoded, for example `filebase64(\"avatar.png\")`.",
				Validators:  []validator.String{projectAvatarImageValidator{}},
			},
			"image_sha256": schema.StringAttribute{
				Computed:      true,
				Description:   "The SHA-256 of the image bytes, hex encoded.",
				PlanModifiers: []planmodifier.String{projectAvatarImageHashModifier{}},
			},
		},
	}
}

func (r *ProjectAvatarResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *ProjectAvatarResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan projectAvatarModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.setAvatar(plan); err != nil {
		resp.Diagnostics.AddError("setting project avatar", err.Error())
		return
	}
	plan.ID = types.StringValue(plan.ProjectID.ValueString())
	plan.ImageSHA256 = types.StringValue(projectAvatarHash(plan.Image.ValueString()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Read only checks that the project still exists: the service serves no GET for
// the avatar, so the image in state is what was last written.
func (r *ProjectAvatarResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state projectAvatarModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := r.client.CoreClient.GetProject(r.client.Ctx, core.GetProjectArgs{ProjectId: converter.String(state.ID.ValueString())})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("reading project for its avatar", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ProjectAvatarResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan projectAvatarModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.setAvatar(plan); err != nil {
		resp.Diagnostics.AddError("updating project avatar", err.Error())
		return
	}
	plan.ID = types.StringValue(plan.ProjectID.ValueString())
	plan.ImageSHA256 = types.StringValue(projectAvatarHash(plan.Image.ValueString()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ProjectAvatarResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state projectAvatarModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.CoreClient.RemoveProjectAvatar(r.client.Ctx, core.RemoveProjectAvatarArgs{ProjectId: converter.String(state.ID.ValueString())})
	if err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("removing project avatar", err.Error())
	}
}

// ImportState imports by project id. The image cannot be read back, so it is
// left unset: the next plan sets it from the configuration.
func (r *ProjectAvatarResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !projectAvatarProjectIDPattern.MatchString(req.ID) {
		resp.Diagnostics.AddError("importing project avatar", fmt.Sprintf("the import id must be the project UUID, got %q", req.ID))
		return
	}
	if _, err := r.client.CoreClient.GetProject(r.client.Ctx, core.GetProjectArgs{ProjectId: converter.String(req.ID)}); err != nil {
		resp.Diagnostics.AddError("importing project avatar", fmt.Sprintf("Error reading project %q: %v", req.ID, err))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &projectAvatarModel{
		ID:          types.StringValue(req.ID),
		ProjectID:   types.StringValue(req.ID),
		Image:       types.StringNull(),
		ImageSHA256: types.StringNull(),
	})...)
}

func (r *ProjectAvatarResource) setAvatar(m projectAvatarModel) error {
	image, err := base64.StdEncoding.DecodeString(m.Image.ValueString())
	if err != nil {
		return fmt.Errorf("image is not valid base64: %w", err)
	}
	return r.client.CoreClient.SetProjectAvatar(r.client.Ctx, core.SetProjectAvatarArgs{
		ProjectId:  converter.String(m.ProjectID.ValueString()),
		AvatarBlob: &core.ProjectAvatar{Image: &image},
	})
}

// projectAvatarHash returns the hex SHA-256 of a base64 encoded image, or "" when
// the value does not decode.
func projectAvatarHash(imageBase64 string) string {
	image, err := base64.StdEncoding.DecodeString(imageBase64)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(image)
	return hex.EncodeToString(sum[:])
}
