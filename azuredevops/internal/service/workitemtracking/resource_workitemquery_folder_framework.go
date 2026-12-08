package workitemtracking

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource                     = (*WorkItemQueryFolderResource)(nil)
	_ resource.ResourceWithConfigure        = (*WorkItemQueryFolderResource)(nil)
	_ resource.ResourceWithImportState      = (*WorkItemQueryFolderResource)(nil)
	_ resource.ResourceWithConfigValidators = (*WorkItemQueryFolderResource)(nil)
)

// WorkItemQueryFolderResource is the terraform-plugin-framework implementation of betterado_workitemquery_folder.
type WorkItemQueryFolderResource struct {
	client *client.AggregatedClient
}

// NewWorkItemQueryFolderResource returns a new resource.Resource for betterado_workitemquery_folder.
func NewWorkItemQueryFolderResource() resource.Resource {
	return &WorkItemQueryFolderResource{}
}

// workItemQueryFolderModel is the Terraform state model for betterado_workitemquery_folder.
type workItemQueryFolderModel struct {
	wiqfFolderFields
	ProjectID types.String `tfsdk:"project_id"`
	ParentID  types.String `tfsdk:"parent_id"`
	Area      types.String `tfsdk:"area"`
}

// ── Plan modifiers ─────────────────────────────────────────────────────────────
// Only project_id forces replacement: name, parent_id and area are updated in place.

// wiqfStringRequiresReplace forces replacement when value changes (ForceNew equivalent).
type wiqfStringRequiresReplace struct{}

func (m wiqfStringRequiresReplace) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m wiqfStringRequiresReplace) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m wiqfStringRequiresReplace) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

// wiqfStringUseStateForUnknown copies the prior state value for computed attributes.
type wiqfStringUseStateForUnknown struct{}

func (m wiqfStringUseStateForUnknown) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m wiqfStringUseStateForUnknown) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m wiqfStringUseStateForUnknown) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	// Only copy state when there is a known prior state value.
	// On first apply state is null; leaving the plan as unknown allows the
	// provider to set the real value after creation without a consistency error.
	if req.StateValue.IsNull() || req.StateValue.IsUnknown() {
		return
	}
	resp.PlanValue = req.StateValue
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (r *WorkItemQueryFolderResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_workitemquery_folder"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (r *WorkItemQueryFolderResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a work item query folder in Azure DevOps. Renaming a folder or moving it to another parent happens in place: the folder keeps its id and every query inside it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the work item query folder.",
				PlanModifiers: []planmodifier.String{
					wiqfStringUseStateForUnknown{},
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
				PlanModifiers: []planmodifier.String{
					wiqfStringRequiresReplace{},
				},
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the work item query folder. Changing it renames the folder in place.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(nonWhitespaceRegexp, "value must not be empty or whitespace"),
				},
			},
			"parent_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID of the parent folder. Mutually exclusive with 'area'. Changing it moves the folder in place.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"area": schema.StringAttribute{
				Optional:    true,
				Description: "The root area for the folder ('Shared Queries' or 'My Queries'). Mutually exclusive with 'parent_id'. Changing it moves the folder in place.",
				Validators: []validator.String{
					stringvalidator.OneOf(wiqfAreaShared, wiqfAreaMy),
				},
			},
			"path": schema.StringAttribute{
				Computed:    true,
				Description: "The full path of the folder, for example 'Shared Queries/Team'.",
			},
			"is_public": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the folder is public (visible to every project member). The service derives it from the root area ('Shared Queries' is public, 'My Queries' is private) and ignores writes, so it is read-only.",
			},
			"is_deleted": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Whether the folder is soft-deleted (in the query recycle bin). A folder deleted outside Terraform is detected as true and, with the default of false, is restored together with its descendants on the next apply. Cannot be true on creation.",
			},
			"has_children": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the folder contains any query or sub-folder.",
			},
			"children": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The queries and sub-folders directly inside the folder.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Computed:    true,
							Description: "The ID of the child item.",
						},
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "The name of the child item.",
						},
						"is_folder": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the child item is a folder.",
						},
					},
				},
			},
			"created_by": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the identity that created the folder.",
				PlanModifiers: []planmodifier.String{
					wiqfStringUseStateForUnknown{},
				},
			},
			"created_date": schema.StringAttribute{
				Computed:    true,
				Description: "When the folder was created (RFC 3339).",
				PlanModifiers: []planmodifier.String{
					wiqfStringUseStateForUnknown{},
				},
			},
			"last_modified_by": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the identity that last modified the folder.",
			},
			"last_modified_date": schema.StringAttribute{
				Computed:    true,
				Description: "When the folder was last modified (RFC 3339).",
			},
		},
	}
}

// ── ConfigValidators ──────────────────────────────────────────────────────────

// ConfigValidators uses resourcevalidator.ExactlyOneOf from terraform-plugin-framework-validators
// to enforce that exactly one of parent_id or area is set.
func (r *WorkItemQueryFolderResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(
			path.MatchRoot("parent_id"),
			path.MatchRoot("area"),
		),
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (r *WorkItemQueryFolderResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	r.client = agg
}

// ── CRUD ──────────────────────────────────────────────────────────────────────

// wiqfParentTarget returns the route segment that names the folder's parent: the root area
// when "area" is set, otherwise the parent folder id.
func wiqfParentTarget(m *workItemQueryFolderModel) string {
	if !m.Area.IsNull() && !m.Area.IsUnknown() && m.Area.ValueString() != "" {
		return m.Area.ValueString()
	}
	return m.ParentID.ValueString()
}

func (r *WorkItemQueryFolderResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan workItemQueryFolderModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if plan.IsDeleted.ValueBool() {
		resp.Diagnostics.AddAttributeError(path.Root("is_deleted"),
			"Cannot create a deleted folder",
			"is_deleted can only be true on an existing folder; create it with is_deleted = false (the default).")
		return
	}

	projectID := plan.ProjectID.ValueString()
	parent := wiqfParentTarget(&plan)

	q, err := r.client.WorkItemTrackingClient.CreateQuery(r.client.Ctx, workitemtracking.CreateQueryArgs{
		Project: &projectID,
		Query:   &parent,
		PostedQuery: &workitemtracking.QueryHierarchyItem{
			Name:     converter.String(plan.Name.ValueString()),
			IsFolder: converter.Bool(true),
		},
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating work item query folder", err.Error())
		return
	}
	if q == nil || q.Id == nil {
		resp.Diagnostics.AddError("Error creating work item query folder", "API returned nil response or nil ID")
		return
	}

	// State comes from the create response: a read straight after the write can still be stale.
	resp.Diagnostics.Append(wiqfFlattenFolder(ctx, q, &plan.wiqfFolderFields, wiqfFlattenOptions{})...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *WorkItemQueryFolderResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state workItemQueryFolderModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.ID.ValueString()
	projectID := state.ProjectID.ValueString()

	q, err := r.client.WorkItemTrackingClient.GetQuery(r.client.Ctx, workitemtracking.GetQueryArgs{
		Project:        &projectID,
		Query:          &id,
		Depth:          converter.Int(1),
		IncludeDeleted: converter.Bool(true),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Error reading work item query folder",
			fmt.Sprintf("GetQuery(%s): %v", id, err),
		)
		return
	}

	if q == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	// Validate that this is actually a folder.
	if q.IsFolder != nil && !*q.IsFolder {
		resp.Diagnostics.AddError(
			"Unexpected item type",
			fmt.Sprintf("item %s is not a folder", id),
		)
		return
	}

	resp.Diagnostics.Append(wiqfFlattenFolder(ctx, q, &state.wiqfFolderFields, wiqfFlattenOptions{withChildren: true})...)
	if err := r.resolveParent(projectID, q, &state); err != nil {
		resp.Diagnostics.AddError("Error reading work item query folder", err.Error())
	}
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// resolveParent derives parent_id / area from the folder's server path, so a folder moved
// outside Terraform shows up as drift. A configuration that names the parent by id keeps
// naming it by id, even when that parent is a root area.
func (r *WorkItemQueryFolderResource) resolveParent(projectID string, q *workitemtracking.QueryHierarchyItem, m *workItemQueryFolderModel) error {
	if q.Path == nil {
		return nil
	}
	parentPath := wiqfParentPath(*q.Path)
	if parentPath == "" {
		return fmt.Errorf("folder path %q has no parent", *q.Path)
	}

	namesParentByID := !m.ParentID.IsNull() && !m.ParentID.IsUnknown()
	if !namesParentByID && wiqfIsRootArea(parentPath) {
		m.Area = types.StringValue(parentPath)
		m.ParentID = types.StringNull()
		return nil
	}

	parent, err := r.client.WorkItemTrackingClient.GetQuery(r.client.Ctx, workitemtracking.GetQueryArgs{
		Project:        &projectID,
		Query:          &parentPath,
		IncludeDeleted: converter.Bool(true),
	})
	if err != nil {
		return fmt.Errorf("GetQuery(%s) for the parent folder: %w", parentPath, err)
	}
	if parent == nil || parent.Id == nil {
		return fmt.Errorf("parent folder %q has no id", parentPath)
	}
	m.ParentID = types.StringValue(parent.Id.String())
	m.Area = types.StringNull()
	return nil
}

func (r *WorkItemQueryFolderResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state workItemQueryFolderModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.ID.ValueString()
	projectID := state.ProjectID.ValueString()
	folderID, err := uuid.Parse(id)
	if err != nil {
		resp.Diagnostics.AddError("Error updating work item query folder", fmt.Sprintf("folder id %q is not a UUID: %v", id, err))
		return
	}

	wasDeleted := state.IsDeleted.ValueBool()
	restore := wasDeleted && !plan.IsDeleted.ValueBool()
	remove := !wasDeleted && plan.IsDeleted.ValueBool()

	// A write response is the source of truth for the folder's new name, path and metadata.
	var latest *workitemtracking.QueryHierarchyItem

	patch := &workitemtracking.QueryHierarchyItem{}
	patched := false
	if !plan.Name.Equal(state.Name) {
		patch.Name = converter.String(plan.Name.ValueString())
		patched = true
	}
	if restore {
		patch.IsDeleted = converter.Bool(false)
		patched = true
	}
	if patched {
		args := workitemtracking.UpdateQueryArgs{Project: &projectID, Query: &id, QueryUpdate: patch}
		if restore {
			args.UndeleteDescendants = converter.Bool(true)
		}
		latest, err = r.client.WorkItemTrackingClient.UpdateQuery(r.client.Ctx, args)
		if err != nil {
			resp.Diagnostics.AddError("Error updating work item query folder", err.Error())
			return
		}
	}

	if target := wiqfParentTarget(&plan); target != wiqfParentTarget(&state) {
		latest, err = r.client.WorkItemTrackingClient.CreateQuery(r.client.Ctx, workitemtracking.CreateQueryArgs{
			Project:     &projectID,
			Query:       &target,
			PostedQuery: &workitemtracking.QueryHierarchyItem{Id: &folderID},
		})
		if err != nil {
			resp.Diagnostics.AddError("Error moving work item query folder", err.Error())
			return
		}
	}

	if remove {
		if err := r.client.WorkItemTrackingClient.DeleteQuery(r.client.Ctx, workitemtracking.DeleteQueryArgs{
			Project: &projectID,
			Query:   &id,
		}); err != nil && !utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Error soft-deleting work item query folder", err.Error())
			return
		}
	}

	// Values a write response does not carry: keep what the last refresh recorded.
	plan.ID = state.ID
	if plan.Children.IsUnknown() {
		plan.Children = state.Children
	}
	if plan.HasChildren.IsUnknown() {
		plan.HasChildren = state.HasChildren
	}
	if latest == nil {
		plan.Path = state.Path
		plan.LastModifiedBy = state.LastModifiedBy
		plan.LastModifiedDate = state.LastModifiedDate
		if plan.IsPublic.IsUnknown() {
			plan.IsPublic = state.IsPublic
		}
	}
	resp.Diagnostics.Append(wiqfFlattenFolder(ctx, latest, &plan.wiqfFolderFields, wiqfFlattenOptions{})...)
	plan.IsDeleted = types.BoolValue(plan.IsDeleted.ValueBool())
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *WorkItemQueryFolderResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state workItemQueryFolderModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.ID.ValueString()
	projectID := state.ProjectID.ValueString()

	err := r.client.WorkItemTrackingClient.DeleteQuery(r.client.Ctx, workitemtracking.DeleteQueryArgs{
		Project: &projectID,
		Query:   &id,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return // already gone
		}
		resp.Diagnostics.AddError("Error deleting work item query folder", err.Error())
	}
}

// ImportState accepts "<project_id>/<folder_id>". parent_id / area are derived by the
// Read that follows the import.
func (r *WorkItemQueryFolderResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	if len(parts) != 2 || !uuidRegexp.MatchString(parts[0]) || !uuidRegexp.MatchString(parts[1]) {
		resp.Diagnostics.AddError(
			"Invalid import ID",
			fmt.Sprintf(`Expected "<project_id>/<folder_id>" with both parts UUIDs, got: %q`, req.ID),
		)
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[1])...)
}
