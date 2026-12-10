package workitemtracking

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*AreaResource)(nil)
	_ resource.ResourceWithConfigure   = (*AreaResource)(nil)
	_ resource.ResourceWithImportState = (*AreaResource)(nil)
)

// AreaResource is the terraform-plugin-framework implementation of betterado_area.
type AreaResource struct {
	client *client.AggregatedClient
}

// NewAreaResource returns a new resource.Resource for betterado_area.
func NewAreaResource() resource.Resource {
	return &AreaResource{}
}

// areaModel is the Terraform state model for betterado_area.
type areaModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	Name      types.String `tfsdk:"name"`
	Path      types.String `tfsdk:"path"`
	FullPath  types.String `tfsdk:"full_path"`
	NodeID    types.Int64  `tfsdk:"node_id"`
}

// areaStringValidator adapts a "message or empty" check to a framework string validator.
type areaStringValidator struct {
	description string
	check       func(string) string
}

func (v areaStringValidator) Description(_ context.Context) string         { return v.description }
func (v areaStringValidator) MarkdownDescription(_ context.Context) string { return v.description }

func (v areaStringValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if msg := v.check(req.ConfigValue.ValueString()); msg != "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid value", msg)
	}
}

func (r *AreaResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_area"
}

func (r *AreaResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an area (classification node) in an Azure DevOps project. " +
			"Renaming and moving an area keep the same node, so work items stay classified under it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The GUID identifier of the area node.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project the area belongs to. Changing it forces a new resource.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the area. Renaming updates the area in place.",
				Validators: []validator.String{
					areaStringValidator{description: "value must be a valid area name", check: areaValidateName},
				},
			},
			"path": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString(areaRootPath),
				Description: "The path of the parent area, such as \"/Team\". Defaults to \"/\", directly under the project's root area. " +
					"The parent must exist. Changing it moves the area (and its children) in place.",
				Validators: []validator.String{
					areaStringValidator{description: "value must be \"/\" or an absolute area path", check: areaValidateParentPath},
				},
			},
			"full_path": schema.StringAttribute{
				Computed:    true,
				Description: "The full path of the area, as the betterado_area data source reports it, such as \"/Team/Sub\".",
			},
			"node_id": schema.Int64Attribute{
				Computed:    true,
				Description: "The integer id of the area node, as used by work item reclassification and some REST calls.",
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

func (r *AreaResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// Bounds of the wait for a write to show on a read. The write response already
// carries the node, so this only matters when it does not match what was written.
var (
	areaPollInterval = 2 * time.Second
	areaPollAttempts = 10
)

// areaConfirmed returns id when it already satisfies want. Otherwise the write
// response did not reflect what was written, so the read is polled (bounded, stopping
// with the context) until it does.
func (r *AreaResource) areaConfirmed(ctx context.Context, projectID string, id areaNodeIdentity, want func(areaNodeIdentity) bool) (areaNodeIdentity, error) {
	if want(id) {
		return id, nil
	}
	reads := 0
	seen, err := retry.UntilValue(ctx, retry.Options{
		What: fmt.Sprintf("area node %d to show the change", id.NodeID),
		// The first read waits: the write response did not show the change yet.
		Delay:    areaPollInterval,
		Interval: areaPollInterval,
	}, func(ctx context.Context) (areaNodeIdentity, bool, error) {
		reads++
		node, err := r.readNode(ctx, projectID, id.NodeID)
		if err != nil {
			return id, false, err
		}
		if node != nil {
			seen, err := areaIdentityOf(node)
			if err != nil {
				return id, false, err
			}
			if want(seen) {
				return seen, true, nil
			}
		}
		if reads >= areaPollAttempts {
			return id, false, fmt.Errorf("area node %d did not show the change after %d reads (it is at %q)", id.NodeID, areaPollAttempts, id.FullPath)
		}
		return id, false, nil
	})
	if err != nil {
		return id, err
	}
	return seen, nil
}

// areaStateFrom returns a copy of model carrying the identity the API reported.
// project_id is kept as configured; the parent path is derived from the node's path.
func areaStateFrom(model areaModel, id areaNodeIdentity) areaModel {
	model.ID = types.StringValue(id.Identifier)
	model.NodeID = types.Int64Value(id.NodeID)
	model.Name = types.StringValue(id.Name)
	model.FullPath = types.StringValue(id.FullPath)
	model.Path = types.StringValue(areaParentOf(id.FullPath))
	return model
}

func (r *AreaResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_area Create: provider client not configured")
		return
	}
	var plan areaModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := plan.ProjectID.ValueString()
	structure := workitemtracking.TreeStructureGroupValues.Areas
	args := workitemtracking.CreateOrUpdateClassificationNodeArgs{
		Project:        &projectID,
		StructureGroup: &structure,
		PostedNode:     &workitemtracking.WorkItemClassificationNode{Name: converter.String(plan.Name.ValueString())},
	}
	if parent := areaAPIPath(plan.Path.ValueString()); parent != "" {
		args.Path = &parent
	}

	// The write's own response is the source of the state: a read straight after the
	// write can still answer with the tree as it was.
	node, err := r.client.WorkItemTrackingClient.CreateOrUpdateClassificationNode(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error creating area", fmt.Sprintf("creating area %q under %q: %v", plan.Name.ValueString(), plan.Path.ValueString(), err))
		return
	}
	id, err := areaIdentityOf(node)
	if err != nil {
		resp.Diagnostics.AddError("Error creating area", err.Error())
		return
	}
	wantPath := areaJoinPath(plan.Path.ValueString(), plan.Name.ValueString())
	id, err = r.areaConfirmed(ctx, projectID, id, func(seen areaNodeIdentity) bool { return strings.EqualFold(seen.FullPath, wantPath) })
	if err != nil {
		resp.Diagnostics.AddError("Error creating area", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, areaStateFrom(plan, id))...)
}

func (r *AreaResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_area Read: provider client not configured")
		return
	}
	var state areaModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	node, err := r.readNode(ctx, state.ProjectID.ValueString(), state.NodeID.ValueInt64())
	if err != nil {
		resp.Diagnostics.AddError("Error reading area", err.Error())
		return
	}
	if node == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	id, err := areaIdentityOf(node)
	if err != nil {
		resp.Diagnostics.AddError("Error reading area", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, areaStateFrom(state, id))...)
}

// readNode fetches an area node by its integer id. It returns nil, nil when the
// node (or its project) no longer exists, and an error for every other failure.
func (r *AreaResource) readNode(ctx context.Context, projectID string, nodeID int64) (*workitemtracking.WorkItemClassificationNode, error) {
	ids := []int{int(nodeID)}
	depth := 0
	policy := workitemtracking.ClassificationNodesErrorPolicyValues.Omit
	nodes, err := r.client.WorkItemTrackingClient.GetClassificationNodes(ctx, workitemtracking.GetClassificationNodesArgs{
		Project:     &projectID,
		Ids:         &ids,
		Depth:       &depth,
		ErrorPolicy: &policy,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("reading area node %d in project %s: %w", nodeID, projectID, err)
	}
	if nodes == nil {
		return nil, nil
	}
	for i := range *nodes {
		n := &(*nodes)[i]
		if n.Id == nil || int64(*n.Id) != nodeID {
			continue
		}
		if n.StructureType != nil && *n.StructureType != workitemtracking.TreeNodeStructureTypeValues.Area {
			return nil, fmt.Errorf("node %d in project %s is a %s node, not an area", nodeID, projectID, *n.StructureType)
		}
		return n, nil
	}
	return nil, nil
}

func (r *AreaResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_area Update: provider client not configured")
		return
	}
	var plan, state areaModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := plan.ProjectID.ValueString()
	structure := workitemtracking.TreeStructureGroupValues.Areas
	current := state

	// Rename first, in place: PATCH the node at its current path.
	if plan.Name.ValueString() != state.Name.ValueString() {
		oldPath := areaAPIPath(state.FullPath.ValueString())
		node, err := r.client.WorkItemTrackingClient.UpdateClassificationNode(ctx, workitemtracking.UpdateClassificationNodeArgs{
			Project:        &projectID,
			StructureGroup: &structure,
			Path:           &oldPath,
			PostedNode:     &workitemtracking.WorkItemClassificationNode{Name: converter.String(plan.Name.ValueString())},
		})
		if err != nil {
			resp.Diagnostics.AddError("Error renaming area", fmt.Sprintf("renaming area %q to %q: %v", state.FullPath.ValueString(), plan.Name.ValueString(), err))
			return
		}
		id, err := areaIdentityOf(node)
		if err != nil {
			resp.Diagnostics.AddError("Error renaming area", err.Error())
			return
		}
		wantName := plan.Name.ValueString()
		id, err = r.areaConfirmed(ctx, projectID, id, func(seen areaNodeIdentity) bool { return strings.EqualFold(seen.Name, wantName) })
		if err != nil {
			resp.Diagnostics.AddError("Error renaming area", err.Error())
			return
		}
		current = areaStateFrom(current, id)
		// Keep what the rename did if the move below fails.
		resp.Diagnostics.Append(resp.State.Set(ctx, current)...)
	}

	// Then move: POST the node's id to the new parent.
	if plan.Path.ValueString() != current.Path.ValueString() {
		newParent := areaAPIPath(plan.Path.ValueString())
		args := workitemtracking.CreateOrUpdateClassificationNodeArgs{
			Project:        &projectID,
			StructureGroup: &structure,
			PostedNode:     &workitemtracking.WorkItemClassificationNode{Id: converter.Int(int(current.NodeID.ValueInt64()))},
		}
		if newParent != "" {
			args.Path = &newParent
		}
		node, err := r.client.WorkItemTrackingClient.CreateOrUpdateClassificationNode(ctx, args)
		if err != nil {
			resp.Diagnostics.AddError("Error moving area", fmt.Sprintf("moving area %q under %q: %v", current.FullPath.ValueString(), plan.Path.ValueString(), err))
			return
		}
		id, err := areaIdentityOf(node)
		if err != nil {
			resp.Diagnostics.AddError("Error moving area", err.Error())
			return
		}
		wantParent := plan.Path.ValueString()
		id, err = r.areaConfirmed(ctx, projectID, id, func(seen areaNodeIdentity) bool { return strings.EqualFold(areaParentOf(seen.FullPath), wantParent) })
		if err != nil {
			resp.Diagnostics.AddError("Error moving area", err.Error())
			return
		}
		current = areaStateFrom(current, id)
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, current)...)
}

func (r *AreaResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_area Delete: provider client not configured")
		return
	}
	var state areaModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := state.ProjectID.ValueString()
	structure := workitemtracking.TreeStructureGroupValues.Areas

	// Work items classified under a deleted area move to the project's root area.
	rootDepth := 0
	root, err := r.client.WorkItemTrackingClient.GetClassificationNode(ctx, workitemtracking.GetClassificationNodeArgs{
		Project:        &projectID,
		StructureGroup: &structure,
		Depth:          &rootDepth,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Error deleting area", fmt.Sprintf("reading the root area of project %s: %v", projectID, err))
		return
	}
	if root == nil || root.Id == nil {
		resp.Diagnostics.AddError("Error deleting area", "the API returned no root area to reclassify work items to")
		return
	}

	nodePath := areaAPIPath(state.FullPath.ValueString())
	err = r.client.WorkItemTrackingClient.DeleteClassificationNode(ctx, workitemtracking.DeleteClassificationNodeArgs{
		Project:        &projectID,
		StructureGroup: &structure,
		Path:           &nodePath,
		ReclassifyId:   root.Id,
	})
	if err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Error deleting area", fmt.Sprintf("deleting area %q: %v", state.FullPath.ValueString(), err))
	}
}

// ImportState accepts "<project_id>/<area path>", for example
// "00000000-0000-0000-0000-000000000000/Team/Sub". Read fills in the rest.
func (r *AreaResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, areaPath, ok := strings.Cut(strings.TrimSpace(req.ID), "/")
	areaPath = strings.Trim(areaPath, "/")
	if _, err := uuid.Parse(projectID); err != nil || !ok || areaPath == "" {
		resp.Diagnostics.AddError(
			"Invalid import ID",
			fmt.Sprintf("Expected \"<project_id>/<area path>\", for example \"00000000-0000-0000-0000-000000000000/Team/Sub\", got %q.", req.ID),
		)
		return
	}
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_area ImportState: provider client not configured")
		return
	}

	structure := workitemtracking.TreeStructureGroupValues.Areas
	depth := 0
	node, err := r.client.WorkItemTrackingClient.GetClassificationNode(ctx, workitemtracking.GetClassificationNodeArgs{
		Project:        &projectID,
		StructureGroup: &structure,
		Path:           &areaPath,
		Depth:          &depth,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Area not found", fmt.Sprintf("No area %q in project %s.", areaPath, projectID))
			return
		}
		resp.Diagnostics.AddError("Error reading area for import", err.Error())
		return
	}
	id, err := areaIdentityOf(node)
	if err != nil {
		resp.Diagnostics.AddError("Error reading area for import", err.Error())
		return
	}
	state := areaStateFrom(areaModel{ProjectID: types.StringValue(projectID)}, id)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}
