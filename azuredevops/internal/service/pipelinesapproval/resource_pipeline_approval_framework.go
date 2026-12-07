package pipelinesapproval

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	adoApproval "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinesapproval"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// ── Compile-time interface checks ─────────────────────────────────────────────

var (
	_ resource.Resource                   = (*PipelineApprovalResource)(nil)
	_ resource.ResourceWithConfigure      = (*PipelineApprovalResource)(nil)
	_ resource.ResourceWithImportState    = (*PipelineApprovalResource)(nil)
	_ resource.ResourceWithValidateConfig = (*PipelineApprovalResource)(nil)
)

// PipelineApprovalResource is the terraform-plugin-framework implementation of
// betterado_pipeline_approval.
type PipelineApprovalResource struct {
	client *client.AggregatedClient
}

// NewPipelineApprovalResource returns a new resource.Resource for
// betterado_pipeline_approval.
func NewPipelineApprovalResource() resource.Resource {
	return &PipelineApprovalResource{}
}

func (r *PipelineApprovalResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_pipeline_approval"
}

func (r *PipelineApprovalResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = pipelineApprovalResourceSchema()
}

func (r *PipelineApprovalResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ValidateConfig rejects the combinations the service rejects: a decision needs a status, a
// deferral needs its date, a reassignment is not a decision.
func (r *PipelineApprovalResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var status, reassign, deferred types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("status"), &status)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("reassign_to"), &reassign)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("deferred_to"), &deferred)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(pipelineApprovalValidateCombination(status, reassign, deferred)...)
}

func pipelineApprovalValidateCombination(status, reassign, deferred types.String) diag.Diagnostics {
	var diags diag.Diagnostics
	if status.IsUnknown() || reassign.IsUnknown() || deferred.IsUnknown() {
		return diags
	}
	is := func(want adoApproval.ApprovalStatus) bool {
		return !status.IsNull() && status.ValueString() == string(want)
	}
	if is(adoApproval.ApprovalStatusValues.Pending) && reassign.IsNull() {
		diags.AddAttributeError(path.Root("reassign_to"), "Missing attribute",
			"reassign_to is required when status is \"pending\": a pending status only hands the approval to another approver.")
	}
	if !reassign.IsNull() && !is(adoApproval.ApprovalStatusValues.Pending) {
		diags.AddAttributeError(path.Root("reassign_to"), "Conflicting attributes",
			"reassign_to hands the approval to another approver and is not a decision: it is only valid when status is \"pending\".")
	}
	if is(adoApproval.ApprovalStatusValues.Deferred) && deferred.IsNull() {
		diags.AddAttributeError(path.Root("deferred_to"), "Missing attribute",
			"deferred_to is required when status is \"deferred\".")
	}
	if !is(adoApproval.ApprovalStatusValues.Deferred) && !deferred.IsNull() {
		diags.AddAttributeError(path.Root("deferred_to"), "Conflicting attributes",
			"deferred_to is only valid when status is \"deferred\".")
	}
	return diags
}

// ── Create / Read / Update / Delete ───────────────────────────────────────────

// Create records the decision with UpdateApprovals, waits until a read shows it, and builds the
// state from that read.
func (r *PipelineApprovalResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan pipelineApprovalModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	params := pipelineApprovalCreateParameters(&plan)
	resp.Diagnostics.Append(r.apply(ctx, &plan, params, &resp.State)...)
}

// Update sends only what changed. The service resolves an approval once, so a plan that changes
// a decision which was already taken fails with the service's own message.
func (r *PipelineApprovalResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state pipelineApprovalModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	params := pipelineApprovalUpdateParameters(&plan, &state)
	resp.Diagnostics.Append(r.apply(ctx, &plan, params, &resp.State)...)
}

// apply sends params (when they carry a change), waits for the read to show the write and
// stores the resulting state.
func (r *PipelineApprovalResource) apply(ctx context.Context, plan *pipelineApprovalModel, params adoApproval.ApprovalUpdateParameters, state interface {
	Set(context.Context, interface{}) diag.Diagnostics
},
) diag.Diagnostics {
	var diags diag.Diagnostics
	project := plan.ProjectID.ValueString()
	approvalID, err := uuid.Parse(plan.ApprovalID.ValueString())
	if err != nil {
		diags.AddError("Invalid approval_id", fmt.Sprintf("approval_id must be a valid UUID: %s", err))
		return diags
	}
	params.ApprovalId = &approvalID

	if params.Status != nil || params.ReassignTo != nil {
		if _, err := r.client.PipelinesApprovalClient.UpdateApprovals(ctx, adoApproval.UpdateApprovalsArgs{
			Project:          &project,
			UpdateParameters: &[]adoApproval.ApprovalUpdateParameters{params},
		}); err != nil {
			diags.AddError("Error recording the approval decision", err.Error())
			return diags
		}
	}

	approval, err := pipelineApprovalSettle(ctx, r.client, project, approvalID, params)
	if err != nil {
		diags.AddError("Error reading the approval after the update", err.Error())
		return diags
	}

	// A decision just recorded is the status of the resource, even while other approvers still
	// have to act and the overall status stays pending.
	if params.Status != nil {
		plan.Status = types.StringValue(string(*params.Status))
	} else {
		plan.Status = pipelineApprovalResolveStatus(plan.Status, approval)
	}
	diags.Append(pipelineApprovalFillModel(plan, approval)...)
	if diags.HasError() {
		return diags
	}
	plan.ID = plan.ApprovalID
	diags.Append(state.Set(ctx, plan)...)
	return diags
}

// Read refreshes the approval. A 404 means it is gone: the resource is removed from state.
func (r *PipelineApprovalResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model pipelineApprovalModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	approvalID, err := uuid.Parse(model.ApprovalID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid approval_id", fmt.Sprintf("approval_id must be a valid UUID: %s", err))
		return
	}

	approval, err := pipelineApprovalGet(ctx, r.client, model.ProjectID.ValueString(), approvalID)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading approval", err.Error())
		return
	}

	model.Status = pipelineApprovalResolveStatus(model.Status, approval)
	resp.Diagnostics.Append(pipelineApprovalFillModel(&model, approval)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// Delete is a no-op. The service keeps a recorded decision; the resource is removed from state.
func (r *PipelineApprovalResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

// ImportState imports by "<project_id>/<approval_id>".
func (r *PipelineApprovalResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	project, approvalID, err := pipelineApprovalParseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), approvalID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), project)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("approval_id"), approvalID)...)
}

func pipelineApprovalParseImportID(id string) (project, approvalID string, err error) {
	parts := strings.Split(id, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("import ID must be <project_id>/<approval_id>, got %q", id)
	}
	if !pipelineApprovalUUIDPattern.MatchString(parts[1]) {
		return "", "", fmt.Errorf("the approval id in the import ID must be a UUID, got %q", parts[1])
	}
	return parts[0], parts[1], nil
}

// ── Expand ────────────────────────────────────────────────────────────────────

func pipelineApprovalIdentityRef(id types.String) *webapi.IdentityRef {
	if id.IsNull() || id.IsUnknown() {
		return nil
	}
	v := id.ValueString()
	return &webapi.IdentityRef{Id: &v}
}

func pipelineApprovalKnown(v types.String) bool {
	return !v.IsNull() && !v.IsUnknown()
}

// pipelineApprovalCreateParameters is the update body for a first apply: everything configured.
func pipelineApprovalCreateParameters(plan *pipelineApprovalModel) adoApproval.ApprovalUpdateParameters {
	var params adoApproval.ApprovalUpdateParameters
	if pipelineApprovalKnown(plan.Status) {
		status := adoApproval.ApprovalStatus(plan.Status.ValueString())
		params.Status = &status
	}
	if pipelineApprovalKnown(plan.Comment) {
		comment := plan.Comment.ValueString()
		params.Comment = &comment
	}
	pipelineApprovalSetDeferral(&params, plan)
	params.AssignedApprover = pipelineApprovalIdentityRef(plan.AssignedApprover)
	params.ReassignTo = pipelineApprovalIdentityRef(plan.ReassignTo)
	return params
}

// pipelineApprovalUpdateParameters is the update body for a change: the decision when the
// status, the comment or the deferral changed, the reassignment when the new approver changed.
// A pending status carries no decision, so it is only ever sent with a reassignment.
func pipelineApprovalUpdateParameters(plan, state *pipelineApprovalModel) adoApproval.ApprovalUpdateParameters {
	var params adoApproval.ApprovalUpdateParameters
	changed := func(p, s types.String) bool { return pipelineApprovalKnown(p) && !p.Equal(s) }
	pending := adoApproval.ApprovalStatusValues.Pending
	isPending := pipelineApprovalKnown(plan.Status) && adoApproval.ApprovalStatus(plan.Status.ValueString()) == pending

	if pipelineApprovalKnown(plan.Status) && !isPending &&
		(changed(plan.Status, state.Status) || changed(plan.Comment, state.Comment) || changed(plan.DeferredTo, state.DeferredTo)) {
		status := adoApproval.ApprovalStatus(plan.Status.ValueString())
		params.Status = &status
		if pipelineApprovalKnown(plan.Comment) {
			comment := plan.Comment.ValueString()
			params.Comment = &comment
		}
		pipelineApprovalSetDeferral(&params, plan)
		params.AssignedApprover = pipelineApprovalIdentityRef(plan.AssignedApprover)
	}
	if changed(plan.ReassignTo, state.ReassignTo) {
		params.Status = &pending
		params.ReassignTo = pipelineApprovalIdentityRef(plan.ReassignTo)
		if pipelineApprovalKnown(plan.Comment) {
			comment := plan.Comment.ValueString()
			params.Comment = &comment
		}
	}
	return params
}

// pipelineApprovalSetDeferral adds the deferral date when the decision is a deferral. The date
// was validated as RFC 3339 at plan time.
func pipelineApprovalSetDeferral(params *adoApproval.ApprovalUpdateParameters, plan *pipelineApprovalModel) {
	if params.Status == nil || *params.Status != adoApproval.ApprovalStatusValues.Deferred || !pipelineApprovalKnown(plan.DeferredTo) {
		return
	}
	t, err := time.Parse(time.RFC3339, plan.DeferredTo.ValueString())
	if err != nil {
		return
	}
	params.DeferredTo = &azuredevops.Time{Time: t}
}

// pipelineApprovalFillModel copies what the service reports into the model, leaving the
// configured-only attributes (deferred_to, reassign_to, assigned_approver) as they are.
func pipelineApprovalFillModel(model *pipelineApprovalModel, a *adoApproval.Approval) diag.Diagnostics {
	server, diags := pipelineApprovalFlatten(a)
	if diags.HasError() {
		return diags
	}
	model.Comment = pipelineApprovalResolveComment(model.Comment, model.Status, a)
	model.CreatedOn = server.CreatedOn
	model.LastModifiedOn = server.LastModifiedOn
	model.ExecutionOrder = server.ExecutionOrder
	model.MinRequiredApprovers = server.MinRequiredApprovers
	model.Instructions = server.Instructions
	model.Permissions = server.Permissions
	model.BlockedApprovers = server.BlockedApprovers
	model.Pipeline = server.Pipeline
	model.Steps = server.Steps
	model.DeferredTo = pipelineApprovalKnownOrNull(model.DeferredTo)
	model.ReassignTo = pipelineApprovalKnownOrNull(model.ReassignTo)
	model.AssignedApprover = pipelineApprovalKnownOrNull(model.AssignedApprover)
	return diags
}
