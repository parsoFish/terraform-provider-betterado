package build

// resource_build_folder_framework.go — terraform-plugin-framework implementation of
// betterado_build_folder.
//
// No build tag on this production file — only _test.go files carry //go:build.

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = &BuildFolderResource{}
	_ resource.ResourceWithImportState = &BuildFolderResource{}
	_ resource.ResourceWithConfigure   = &BuildFolderResource{}
)

// BuildFolderResource is the framework resource for betterado_build_folder.
type BuildFolderResource struct {
	client *client.AggregatedClient
}

// NewBuildFolderResource returns a new framework resource.Resource for betterado_build_folder.
func NewBuildFolderResource() resource.Resource {
	return &BuildFolderResource{}
}

// ── Model ────────────────────────────────────────────────────────────────────

type buildFolderModel struct {
	ID              types.String `tfsdk:"id"`
	ProjectID       types.String `tfsdk:"project_id"`
	Path            types.String `tfsdk:"path"`
	Description     types.String `tfsdk:"description"`
	CreatedBy       types.Object `tfsdk:"created_by"`
	CreatedOn       types.String `tfsdk:"created_on"`
	LastChangedBy   types.Object `tfsdk:"last_changed_by"`
	LastChangedDate types.String `tfsdk:"last_changed_date"`
}

// withAudit returns a copy of the model carrying the given audit fields.
func (m buildFolderModel) withAudit(a buildFolderAudit) buildFolderModel {
	m.CreatedBy = a.CreatedBy
	m.CreatedOn = a.CreatedOn
	m.LastChangedBy = a.LastChangedBy
	m.LastChangedDate = a.LastChangedDate
	return m
}

// ── Metadata / Schema ────────────────────────────────────────────────────────

func (r *BuildFolderResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_folder"
}

func (r *BuildFolderResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a build (pipeline) folder within an Azure DevOps project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the build folder resource: `<project_id>/<path>`, the form `terraform import` accepts.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Validators:  []validator.String{validate.UUIDString()},
				Description: "The ID of the project the build folder belongs to.",
				PlanModifiers: []planmodifier.String{
					bfRequiresReplace(),
				},
			},
			"path": schema.StringAttribute{
				Required:    true,
				Description: "The folder path within the build definitions tree (e.g. `\\MyFolder`).",
				Validators: []validator.String{
					bdFwPathValidator{},
				},
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The description of the build folder.",
				Default:     bfStaticString(""),
			},
			"created_by": schema.SingleNestedAttribute{
				Computed:      true,
				Description:   "The identity that created the folder.",
				Attributes:    buildFolderResourceIdentityAttributes(),
				PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
			},
			"created_on": schema.StringAttribute{
				Computed:      true,
				Description:   "The time the folder was created (RFC 3339, UTC).",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"last_changed_by": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The identity that last changed the folder.",
				Attributes:  buildFolderResourceIdentityAttributes(),
			},
			"last_changed_date": schema.StringAttribute{
				Computed:    true,
				Description: "The time the folder was last changed (RFC 3339, UTC).",
			},
		},
	}
}

// ── Provider data injection ───────────────────────────────────────────────────

func (r *BuildFolderResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("betterado_build_folder: expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return
	}
	r.client = c
}

// ── Create ───────────────────────────────────────────────────────────────────

func (r *BuildFolderResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_folder Create: provider client not configured")
		return
	}

	var model buildFolderModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	path := model.Path.ValueString()
	description := model.Description.ValueString()

	created, err := createBuildFolder(ctx, r.client, path, projectID, description)
	if err != nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("creating build folder: %s", err))
		return
	}

	// State comes from the write's own response; only when it lacks the audit fields
	// is the folder polled until the service serves it.
	folder := created
	if !buildFolderComplete(folder) {
		folder, err = buildFolderAwait(ctx, r.client, projectID, path, func(f *build.Folder) bool {
			return buildFolderComplete(f) && buildFolderDescriptionIs(f, description)
		})
		if err != nil {
			resp.Diagnostics.AddError("Create error", fmt.Sprintf("reading build folder after create: %s", err))
			return
		}
	}

	audit, diags := buildFolderAuditOf(folder)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.Path = types.StringValue(*folder.Path)
	if folder.Description != nil {
		model.Description = types.StringValue(*folder.Description)
	}
	model.ID = types.StringValue(buildFolderID(projectID, model.Path.ValueString()))
	model = model.withAudit(audit)

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Read ─────────────────────────────────────────────────────────────────────

func (r *BuildFolderResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_folder Read: provider client not configured")
		return
	}

	var model buildFolderModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	path := model.Path.ValueString()

	folder, err := buildFolderGet(ctx, r.client, projectID, path)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading build folder (path: %s): %s", path, err))
		return
	}
	if folder == nil {
		// Deleted outside Terraform.
		resp.State.RemoveResource(ctx)
		return
	}

	audit, diags := buildFolderAuditOf(folder)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ProjectID = types.StringValue(projectID)
	model.Path = types.StringValue(*folder.Path)
	model.ID = types.StringValue(buildFolderID(projectID, *folder.Path))
	model.Description = types.StringValue("")
	if folder.Description != nil {
		model.Description = types.StringValue(*folder.Description)
	}
	model = model.withAudit(audit)

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Update ───────────────────────────────────────────────────────────────────

func (r *BuildFolderResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_folder Update: provider client not configured")
		return
	}

	var plan buildFolderModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state buildFolderModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := plan.ProjectID.ValueString()
	oldPath := state.Path.ValueString()
	newPath := plan.Path.ValueString()
	description := plan.Description.ValueString()

	updated, err := r.client.BuildClient.UpdateFolder(ctx, build.UpdateFolderArgs{
		Project: &projectID,
		Path:    converter.String(oldPath),
		Folder: &build.Folder{
			Description: converter.String(description),
			Path:        converter.String(newPath),
		},
	})
	if err != nil {
		resp.Diagnostics.AddError("Update error", fmt.Sprintf("updating build folder (path: %s): %s", oldPath, err))
		return
	}

	// State comes from the write's own response; a response that does not yet show
	// the write (or lacks the audit fields) is replaced by a bounded poll of the folder.
	accept := func(f *build.Folder) bool {
		return buildFolderComplete(f) && buildFolderDescriptionIs(f, description) &&
			buildFolderPathKey(*f.Path) == buildFolderPathKey(newPath)
	}
	folder := updated
	if !accept(folder) {
		folder, err = buildFolderAwait(ctx, r.client, projectID, newPath, accept)
		if err != nil {
			resp.Diagnostics.AddError("Update error", fmt.Sprintf("reading build folder after update (path: %s): %s", newPath, err))
			return
		}
	}

	audit, diags := buildFolderAuditOf(folder)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The creation fields are stable across updates and were planned from state, so
	// they stay as planned; only the last-changed fields come from the write.
	if !plan.CreatedBy.IsUnknown() && !plan.CreatedBy.IsNull() {
		audit.CreatedBy = plan.CreatedBy
	}
	if !plan.CreatedOn.IsUnknown() && !plan.CreatedOn.IsNull() {
		audit.CreatedOn = plan.CreatedOn
	}

	plan.Path = types.StringValue(*folder.Path)
	plan.Description = types.StringValue(description)
	plan.ID = types.StringValue(buildFolderID(projectID, plan.Path.ValueString()))
	plan = plan.withAudit(audit)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// ── Delete ───────────────────────────────────────────────────────────────────

func (r *BuildFolderResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_folder Delete: provider client not configured")
		return
	}

	var model buildFolderModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	path := model.Path.ValueString()

	if err := r.client.BuildClient.DeleteFolder(ctx, build.DeleteFolderArgs{
		Project: converter.ToPtr(projectID),
		Path:    converter.ToPtr(path),
	}); err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("deleting build folder (path: %s): %s", path, err))
	}
}

// ── ImportState ───────────────────────────────────────────────────────────────

// ImportState supports `terraform import betterado_build_folder.x "<project_id>/<path>"`.
func (r *BuildFolderResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id := req.ID
	slashIdx := -1
	for i, ch := range id {
		if ch == '/' {
			slashIdx = i
			break
		}
	}
	if slashIdx < 0 {
		resp.Diagnostics.AddError(
			"Invalid import ID",
			fmt.Sprintf("Expected format '<project_id>/<path>', got %q", id),
		)
		return
	}
	projectID := id[:slashIdx]
	path := id[slashIdx+1:]

	model := buildFolderModel{
		ID:              types.StringValue(buildFolderID(projectID, path)),
		ProjectID:       types.StringValue(projectID),
		Path:            types.StringValue(path),
		Description:     types.StringValue(""),
		CreatedBy:       types.ObjectNull(buildFolderIdentityAttrTypes),
		CreatedOn:       types.StringNull(),
		LastChangedBy:   types.ObjectNull(buildFolderIdentityAttrTypes),
		LastChangedDate: types.StringNull(),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Inline plan-modifiers & defaults ─────────────────────────────────────────
// Mirrors the pattern in azuredevops/internal/service/release/framework_defaults.go.
// Sub-packages like stringplanmodifier / stringdefault are not vendored, so we
// implement the minimal interfaces inline here.

// bfStaticStringImpl is a minimal defaults.String that returns a constant.
type bfStaticStringImpl struct{ value string }

func bfStaticString(v string) defaults.String { return bfStaticStringImpl{value: v} }

func (d bfStaticStringImpl) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %q", d.value)
}

func (d bfStaticStringImpl) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("defaults to `%q`", d.value)
}

func (d bfStaticStringImpl) DefaultString(_ context.Context, _ defaults.StringRequest, resp *defaults.StringResponse) {
	resp.PlanValue = types.StringValue(d.value)
}

// bfRequiresReplaceImpl is equivalent to stringplanmodifier.RequiresReplace().
type bfRequiresReplaceImpl struct{}

func bfRequiresReplace() planmodifier.String { return bfRequiresReplaceImpl{} }

func (bfRequiresReplaceImpl) Description(_ context.Context) string {
	return "requires replacement if changed"
}

func (bfRequiresReplaceImpl) MarkdownDescription(_ context.Context) string {
	return "requires replacement if changed"
}

func (bfRequiresReplaceImpl) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

// create a Folder object to pass to the API
func createBuildFolder(ctx context.Context, clients *client.AggregatedClient, path string, project string, description string) (*build.Folder, error) {
	projectUuid, err := uuid.Parse(project)
	if err != nil {
		return nil, err
	}

	createdBuild, err := clients.BuildClient.CreateFolder(ctx, build.CreateFolderArgs{
		Folder: &build.Folder{
			Description: &description,
			Path:        &path,
			Project: &core.TeamProjectReference{
				Id: &projectUuid,
			},
		},
		Project: &project,
		Path:    &path,
	})

	return createdBuild, err
}
