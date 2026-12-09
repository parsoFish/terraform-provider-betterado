package workitemtracking

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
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
	_ resource.Resource                   = (*IterationResource)(nil)
	_ resource.ResourceWithConfigure      = (*IterationResource)(nil)
	_ resource.ResourceWithImportState    = (*IterationResource)(nil)
	_ resource.ResourceWithValidateConfig = (*IterationResource)(nil)
)

// IterationResource is the terraform-plugin-framework implementation of betterado_iteration.
type IterationResource struct {
	client *client.AggregatedClient
}

// NewIterationResource returns a new resource.Resource for betterado_iteration.
func NewIterationResource() resource.Resource {
	return &IterationResource{}
}

// iterationModel is the Terraform state model for betterado_iteration.
type iterationModel struct {
	ID         types.String `tfsdk:"id"`
	ProjectID  types.String `tfsdk:"project_id"`
	Name       types.String `tfsdk:"name"`
	Path       types.String `tfsdk:"path"`
	FullPath   types.String `tfsdk:"full_path"`
	NodeID     types.Int64  `tfsdk:"node_id"`
	StartDate  types.String `tfsdk:"start_date"`
	FinishDate types.String `tfsdk:"finish_date"`
}

// iterationStringValidator adapts a "message or empty" check to a framework string validator.
type iterationStringValidator struct {
	description string
	check       func(string) string
}

func (v iterationStringValidator) Description(_ context.Context) string { return v.description }
func (v iterationStringValidator) MarkdownDescription(_ context.Context) string {
	return v.description
}

func (v iterationStringValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if msg := v.check(req.ConfigValue.ValueString()); msg != "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid value", msg)
	}
}

func (r *IterationResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_iteration"
}

func (r *IterationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an iteration (sprint path, a classification node) in an Azure DevOps project, " +
			"with optional start and finish dates. Renaming and moving an iteration keep the same node, " +
			"so work items stay classified under it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The GUID identifier of the iteration node.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project the iteration belongs to. Changing it forces a new resource.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the iteration. Renaming updates the iteration in place.",
				Validators: []validator.String{
					iterationStringValidator{description: "value must be a valid iteration name", check: iterationValidateName},
				},
			},
			"path": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString(iterationRootPath),
				Description: "The path of the parent iteration, such as \"/Release 1\". Defaults to \"/\", directly under the project's " +
					"root iteration. The parent must exist. Changing it moves the iteration (and its children) in place.",
				Validators: []validator.String{
					iterationStringValidator{description: "value must be \"/\" or an absolute iteration path", check: iterationValidateParentPath},
				},
			},
			"full_path": schema.StringAttribute{
				Computed:    true,
				Description: "The full path of the iteration, as the betterado_iteration data source reports it, such as \"/Release 1/Sprint 1\".",
			},
			"node_id": schema.Int64Attribute{
				Computed:    true,
				Description: "The integer id of the iteration node, as used by work item reclassification and some REST calls.",
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
			"start_date": schema.StringAttribute{
				Optional:    true,
				Description: "The start of the iteration as an RFC 3339 timestamp in UTC, such as \"2026-01-05T00:00:00Z\". Removing it clears the date.",
				Validators: []validator.String{
					iterationStringValidator{description: "value must be an RFC 3339 timestamp", check: iterationValidateDate},
				},
			},
			"finish_date": schema.StringAttribute{
				Optional:    true,
				Description: "The end of the iteration as an RFC 3339 timestamp in UTC, such as \"2026-01-16T00:00:00Z\". It must not be before start_date. Removing it clears the date.",
				Validators: []validator.String{
					iterationStringValidator{description: "value must be an RFC 3339 timestamp", check: iterationValidateDate},
				},
			},
		},
	}
}

// ValidateConfig rejects a finish_date earlier than start_date, which the API refuses at apply.
func (r *IterationResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg iterationModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if cfg.StartDate.IsNull() || cfg.StartDate.IsUnknown() || cfg.FinishDate.IsNull() || cfg.FinishDate.IsUnknown() {
		return
	}
	start, errS := time.Parse(time.RFC3339, cfg.StartDate.ValueString())
	finish, errF := time.Parse(time.RFC3339, cfg.FinishDate.ValueString())
	if errS != nil || errF != nil {
		return // the attribute validators report the malformed value
	}
	if finish.Before(start) {
		resp.Diagnostics.AddAttributeError(
			path.Root("finish_date"), "Invalid finish_date",
			fmt.Sprintf("finish_date %s is before start_date %s.", cfg.FinishDate.ValueString(), cfg.StartDate.ValueString()),
		)
	}
}

func (r *IterationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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
	iterationPollInterval = 2 * time.Second
	iterationPollAttempts = 10
)

// iterationConfirmed returns id when it already satisfies want. Otherwise the write
// response did not reflect what was written, so the read is polled (bounded, stopping
// with the context) until it does.
func (r *IterationResource) iterationConfirmed(ctx context.Context, projectID string, id iterationNodeIdentity, want func(iterationNodeIdentity) bool) (iterationNodeIdentity, error) {
	if want(id) {
		return id, nil
	}
	reads := 0
	seen, err := retry.UntilValue(ctx, retry.Options{
		What: fmt.Sprintf("iteration node %d to show the change", id.NodeID),
		// The first read waits: the write response did not show the change yet.
		Delay:    iterationPollInterval,
		Interval: iterationPollInterval,
	}, func(ctx context.Context) (iterationNodeIdentity, bool, error) {
		reads++
		node, err := r.readNode(ctx, projectID, id.NodeID)
		if err != nil {
			return id, false, err
		}
		if node != nil {
			seen, err := iterationIdentityOf(node)
			if err != nil {
				return id, false, err
			}
			if want(seen) {
				return seen, true, nil
			}
		}
		if reads >= iterationPollAttempts {
			return id, false, fmt.Errorf("iteration node %d did not show the change after %d reads (it is at %q)", id.NodeID, iterationPollAttempts, id.FullPath)
		}
		return id, false, nil
	})
	if err != nil {
		return id, err
	}
	return seen, nil
}

// iterationStateFrom returns a copy of model carrying what the API reported. project_id is kept as
// configured; the parent path is derived from the node's path. A date keeps the planned spelling
// when the API reports the same instant, and is null when the API reports none.
func iterationStateFrom(model iterationModel, id iterationNodeIdentity) iterationModel {
	model.ID = types.StringValue(id.Identifier)
	model.NodeID = types.Int64Value(id.NodeID)
	model.Name = types.StringValue(id.Name)
	model.FullPath = types.StringValue(id.FullPath)
	model.Path = types.StringValue(iterationParentOf(id.FullPath))
	model.StartDate = iterationDateValue(model.StartDate, id.StartDate)
	model.FinishDate = iterationDateValue(model.FinishDate, id.FinishDate)
	return model
}

func iterationDateValue(planned types.String, reported string) types.String {
	if reported == "" {
		return types.StringNull()
	}
	if planned.IsNull() || planned.IsUnknown() {
		return types.StringValue(reported)
	}
	return types.StringValue(iterationDateForState(planned.ValueString(), reported))
}

// iterationDatesMatch reports whether the node carries the planned dates.
func iterationDatesMatch(plan iterationModel, seen iterationNodeIdentity) bool {
	return iterationSameInstant(plan.StartDate.ValueString(), seen.StartDate) &&
		iterationSameInstant(plan.FinishDate.ValueString(), seen.FinishDate)
}

func (r *IterationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_iteration Create: provider client not configured")
		return
	}
	var plan iterationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := plan.ProjectID.ValueString()
	structure := workitemtracking.TreeStructureGroupValues.Iterations
	posted := &workitemtracking.WorkItemClassificationNode{Name: converter.String(plan.Name.ValueString())}
	if !plan.StartDate.IsNull() || !plan.FinishDate.IsNull() {
		posted.Attributes = iterationAttributesBody(plan.StartDate.ValueString(), plan.FinishDate.ValueString())
	}
	args := workitemtracking.CreateOrUpdateClassificationNodeArgs{
		Project:        &projectID,
		StructureGroup: &structure,
		PostedNode:     posted,
	}
	if parent := iterationAPIPath(plan.Path.ValueString()); parent != "" {
		args.Path = &parent
	}

	// The write's own response is the source of the state: a read straight after the
	// write can still answer with the tree as it was.
	node, err := r.client.WorkItemTrackingClient.CreateOrUpdateClassificationNode(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error creating iteration", fmt.Sprintf("creating iteration %q under %q: %v", plan.Name.ValueString(), plan.Path.ValueString(), err))
		return
	}
	id, err := iterationIdentityOf(node)
	if err != nil {
		resp.Diagnostics.AddError("Error creating iteration", err.Error())
		return
	}
	wantPath := iterationJoinPath(plan.Path.ValueString(), plan.Name.ValueString())
	id, err = r.iterationConfirmed(ctx, projectID, id, func(seen iterationNodeIdentity) bool {
		return strings.EqualFold(seen.FullPath, wantPath) && iterationDatesMatch(plan, seen)
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating iteration", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, iterationStateFrom(plan, id))...)
}

func (r *IterationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_iteration Read: provider client not configured")
		return
	}
	var state iterationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	node, err := r.readNode(ctx, state.ProjectID.ValueString(), state.NodeID.ValueInt64())
	if err != nil {
		resp.Diagnostics.AddError("Error reading iteration", err.Error())
		return
	}
	if node == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	id, err := iterationIdentityOf(node)
	if err != nil {
		resp.Diagnostics.AddError("Error reading iteration", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, iterationStateFrom(state, id))...)
}

// readNode fetches an iteration node by its integer id. It returns nil, nil when the
// node (or its project) no longer exists, and an error for every other failure.
func (r *IterationResource) readNode(ctx context.Context, projectID string, nodeID int64) (*workitemtracking.WorkItemClassificationNode, error) {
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
		return nil, fmt.Errorf("reading iteration node %d in project %s: %w", nodeID, projectID, err)
	}
	if nodes == nil {
		return nil, nil
	}
	for i := range *nodes {
		n := &(*nodes)[i]
		if n.Id == nil || int64(*n.Id) != nodeID {
			continue
		}
		if n.StructureType != nil && *n.StructureType != workitemtracking.TreeNodeStructureTypeValues.Iteration {
			return nil, fmt.Errorf("node %d in project %s is a %s node, not an iteration", nodeID, projectID, *n.StructureType)
		}
		return n, nil
	}
	return nil, nil
}

func (r *IterationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_iteration Update: provider client not configured")
		return
	}
	var plan, state iterationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := plan.ProjectID.ValueString()
	structure := workitemtracking.TreeStructureGroupValues.Iterations
	current := state

	// Rename and re-date first, in place: PATCH the node at its current path.
	renamed := plan.Name.ValueString() != state.Name.ValueString()
	redated := !iterationSameInstant(plan.StartDate.ValueString(), state.StartDate.ValueString()) ||
		!iterationSameInstant(plan.FinishDate.ValueString(), state.FinishDate.ValueString())
	if renamed || redated {
		oldPath := iterationAPIPath(state.FullPath.ValueString())
		posted := &workitemtracking.WorkItemClassificationNode{Name: converter.String(plan.Name.ValueString())}
		if redated {
			posted.Attributes = iterationAttributesBody(plan.StartDate.ValueString(), plan.FinishDate.ValueString())
		}
		node, err := r.client.WorkItemTrackingClient.UpdateClassificationNode(ctx, workitemtracking.UpdateClassificationNodeArgs{
			Project:        &projectID,
			StructureGroup: &structure,
			Path:           &oldPath,
			PostedNode:     posted,
		})
		if err != nil {
			resp.Diagnostics.AddError("Error updating iteration", fmt.Sprintf("updating iteration %q: %v", state.FullPath.ValueString(), err))
			return
		}
		id, err := iterationIdentityOf(node)
		if err != nil {
			resp.Diagnostics.AddError("Error updating iteration", err.Error())
			return
		}
		wantName := plan.Name.ValueString()
		id, err = r.iterationConfirmed(ctx, projectID, id, func(seen iterationNodeIdentity) bool {
			return strings.EqualFold(seen.Name, wantName) && iterationDatesMatch(plan, seen)
		})
		if err != nil {
			resp.Diagnostics.AddError("Error updating iteration", err.Error())
			return
		}
		current = iterationStateFrom(withPlannedDates(current, plan), id)
		// Keep what the update did if the move below fails.
		resp.Diagnostics.Append(resp.State.Set(ctx, current)...)
	}

	// Then move: POST the node's id to the new parent.
	if plan.Path.ValueString() != current.Path.ValueString() {
		newParent := iterationAPIPath(plan.Path.ValueString())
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
			resp.Diagnostics.AddError("Error moving iteration", fmt.Sprintf("moving iteration %q under %q: %v", current.FullPath.ValueString(), plan.Path.ValueString(), err))
			return
		}
		id, err := iterationIdentityOf(node)
		if err != nil {
			resp.Diagnostics.AddError("Error moving iteration", err.Error())
			return
		}
		wantParent := plan.Path.ValueString()
		id, err = r.iterationConfirmed(ctx, projectID, id, func(seen iterationNodeIdentity) bool {
			return strings.EqualFold(iterationParentOf(seen.FullPath), wantParent) && iterationDatesMatch(plan, seen)
		})
		if err != nil {
			resp.Diagnostics.AddError("Error moving iteration", err.Error())
			return
		}
		current = iterationStateFrom(withPlannedDates(current, plan), id)
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, current)...)
}

// withPlannedDates returns a copy of model carrying the planned dates, so the state built from
// the API's answer keeps the planned spelling.
func withPlannedDates(model, plan iterationModel) iterationModel {
	model.StartDate = plan.StartDate
	model.FinishDate = plan.FinishDate
	return model
}

func (r *IterationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_iteration Delete: provider client not configured")
		return
	}
	var state iterationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := state.ProjectID.ValueString()
	structure := workitemtracking.TreeStructureGroupValues.Iterations

	// Work items classified under a deleted iteration move to the project's root iteration.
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
		resp.Diagnostics.AddError("Error deleting iteration", fmt.Sprintf("reading the root iteration of project %s: %v", projectID, err))
		return
	}
	if root == nil || root.Id == nil {
		resp.Diagnostics.AddError("Error deleting iteration", "the API returned no root iteration to reclassify work items to")
		return
	}

	nodePath := iterationAPIPath(state.FullPath.ValueString())
	err = r.client.WorkItemTrackingClient.DeleteClassificationNode(ctx, workitemtracking.DeleteClassificationNodeArgs{
		Project:        &projectID,
		StructureGroup: &structure,
		Path:           &nodePath,
		ReclassifyId:   root.Id,
	})
	if err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Error deleting iteration", fmt.Sprintf("deleting iteration %q: %v", state.FullPath.ValueString(), err))
	}
}

// ImportState accepts "<project_id>/<iteration path>", for example
// "00000000-0000-0000-0000-000000000000/Release 1/Sprint 1". Read fills in the rest.
func (r *IterationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, iterationPath, ok := strings.Cut(strings.TrimSpace(req.ID), "/")
	iterationPath = strings.Trim(iterationPath, "/")
	if _, err := uuid.Parse(projectID); err != nil || !ok || iterationPath == "" {
		resp.Diagnostics.AddError(
			"Invalid import ID",
			fmt.Sprintf("Expected \"<project_id>/<iteration path>\", for example \"00000000-0000-0000-0000-000000000000/Release 1/Sprint 1\", got %q.", req.ID),
		)
		return
	}
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_iteration ImportState: provider client not configured")
		return
	}

	structure := workitemtracking.TreeStructureGroupValues.Iterations
	depth := 0
	node, err := r.client.WorkItemTrackingClient.GetClassificationNode(ctx, workitemtracking.GetClassificationNodeArgs{
		Project:        &projectID,
		StructureGroup: &structure,
		Path:           &iterationPath,
		Depth:          &depth,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Iteration not found", fmt.Sprintf("No iteration %q in project %s.", iterationPath, projectID))
			return
		}
		resp.Diagnostics.AddError("Error reading iteration for import", err.Error())
		return
	}
	id, err := iterationIdentityOf(node)
	if err != nil {
		resp.Diagnostics.AddError("Error reading iteration for import", err.Error())
		return
	}
	state := iterationStateFrom(iterationModel{ProjectID: types.StringValue(projectID), StartDate: types.StringNull(), FinishDate: types.StringNull()}, id)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}
