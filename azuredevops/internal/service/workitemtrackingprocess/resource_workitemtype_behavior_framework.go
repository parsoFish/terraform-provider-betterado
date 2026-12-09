package workitemtrackingprocess

// resource_workitemtype_behavior_framework.go — terraform-plugin-framework
// implementation of betterado_workitemtrackingprocess_workitemtype_behavior:
// the association between a work item type and a backlog behavior of an
// inherited process.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var (
	_ resource.Resource                = &workItemTypeBehaviorResource{}
	_ resource.ResourceWithConfigure   = &workItemTypeBehaviorResource{}
	_ resource.ResourceWithImportState = &workItemTypeBehaviorResource{}
)

// witTypeBehaviorPollTimeout and witTypeBehaviorPollInterval bound the wait for
// the service to serve an association it has just accepted. The interval is a
// variable so unit tests do not sleep.
var (
	witTypeBehaviorPollTimeout  = retry.DefaultTimeout
	witTypeBehaviorPollInterval time.Duration // zero: the retry package's default
)

type workItemTypeBehaviorResource struct {
	client *client.AggregatedClient
}

// NewWorkItemTypeBehaviorResource returns a new resource.Resource for
// betterado_workitemtrackingprocess_workitemtype_behavior.
func NewWorkItemTypeBehaviorResource() resource.Resource {
	return &workItemTypeBehaviorResource{}
}

type workItemTypeBehaviorResourceModel struct {
	ID              types.String `tfsdk:"id"`
	ProcessID       types.String `tfsdk:"process_id"`
	WorkItemTypeID  types.String `tfsdk:"work_item_type_id"`
	BehaviorRefName types.String `tfsdk:"behavior_ref_name"`
	IsDefault       types.Bool   `tfsdk:"is_default"`
	IsLegacyDefault types.Bool   `tfsdk:"is_legacy_default"`
	URL             types.String `tfsdk:"url"`
}

func (r *workItemTypeBehaviorResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemtrackingprocess_workitemtype_behavior"
}

func (r *workItemTypeBehaviorResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	resp.Schema = schema.Schema{
		Description: "Associates a work item type of an inherited process with a backlog behavior, " +
			"and optionally marks the work item type as the default one of that behavior.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the association: process_id/work_item_type_id/behavior_ref_name.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"process_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the process. Changing it forces a new association.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"work_item_type_id": schema.StringAttribute{
				Required:    true,
				Description: "The reference name of the work item type. Changing it forces a new association.",
				Validators:  nonEmpty,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"behavior_ref_name": schema.StringAttribute{
				Required: true,
				Description: "The reference name of the behavior, e.g. System.RequirementBacklogBehavior. " +
					"Changing it forces a new association.",
				Validators: nonEmpty,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"is_default": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Whether the work item type is the default work item type of the behavior.",
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},
			"is_legacy_default": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the work item type is the default work item type of the parent behavior.",
			},
			"url": schema.StringAttribute{
				Computed:    true,
				Description: "URL of the association.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

func (r *workItemTypeBehaviorResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func witTypeBehaviorKeyOf(m workItemTypeBehaviorResourceModel, process *uuid.UUID) witTypeBehaviorKey {
	return witTypeBehaviorKey{
		processID:    m.ProcessID.ValueString(),
		process:      process,
		workItemType: m.WorkItemTypeID.ValueString(),
		behavior:     m.BehaviorRefName.ValueString(),
	}
}

// witTypeBehaviorBody is the request body of an add or update: the behavior
// reference plus the default flag.
func witTypeBehaviorBody(key witTypeBehaviorKey, isDefault types.Bool) *workitemtrackingprocess.WorkItemTypeBehavior {
	body := &workitemtrackingprocess.WorkItemTypeBehavior{
		Behavior: &workitemtrackingprocess.WorkItemBehaviorReference{Id: converter.String(key.behavior)},
	}
	if !isDefault.IsNull() && !isDefault.IsUnknown() {
		body.IsDefault = converter.Bool(isDefault.ValueBool())
	}
	return body
}

// witTypeBehaviorNeedsRead reports whether state must come from a settled read
// rather than from the write response: when the response is incomplete, or when
// the plan names a default flag, because the service can serve the old flag
// to a read issued straight after the write and the apply must not finish
// until reads agree with what was written.
func witTypeBehaviorNeedsRead(written *workitemtrackingprocess.WorkItemTypeBehavior, isDefault types.Bool) bool {
	if written == nil || written.Behavior == nil || written.Behavior.Id == nil || written.IsDefault == nil {
		return true
	}
	return !isDefault.IsNull() && !isDefault.IsUnknown()
}

// applyWitTypeBehavior stores the API association in the model.
func applyWitTypeBehavior(m *workItemTypeBehaviorResourceModel, key witTypeBehaviorKey, b *workitemtrackingprocess.WorkItemTypeBehavior) {
	v := flattenWitTypeBehavior(b, key.behavior)
	key.behavior = v.behaviorRefName.ValueString()
	m.ID = types.StringValue(witTypeBehaviorID(key))
	m.ProcessID = types.StringValue(key.processID)
	m.WorkItemTypeID = types.StringValue(key.workItemType)
	m.BehaviorRefName = v.behaviorRefName
	m.IsDefault = v.isDefault
	m.IsLegacyDefault = v.isLegacyDefault
	m.URL = v.url
}

// witTypeBehaviorConsecutiveReads is how many reads in a row must agree with
// the write before it counts as visible: the service answers a read issued
// straight after a write from a replica that can still hold the old flag, and
// a single agreeing read can be followed by a stale one.
const witTypeBehaviorConsecutiveReads = 2

// witTypeBehaviorSettled polls the association until the service serves it with
// the wanted default flag (any flag when wantDefault is null or unknown).
func (r *workItemTypeBehaviorResource) witTypeBehaviorSettled(ctx context.Context, key witTypeBehaviorKey, wantDefault types.Bool) (*workitemtrackingprocess.WorkItemTypeBehavior, error) {
	got, err := retry.UntilValue(ctx, retry.Options{
		What:      "the work item type behavior association to be served",
		Timeout:   max(witTypeBehaviorPollTimeout, time.Nanosecond), // zero (a test's way to say "do not wait") is one read, not the default
		Interval:  witTypeBehaviorPollInterval,
		Stable:    witTypeBehaviorConsecutiveReads,
		Retryable: utils.ResponseWasNotFound,
	}, func(ctx context.Context) (*workitemtrackingprocess.WorkItemTypeBehavior, bool, error) {
		got, err := r.client.WorkItemTrackingProcessClient.GetBehaviorForWorkItemType(ctx, key.getArgs())
		if err != nil {
			return nil, false, err
		}
		if got == nil {
			return nil, false, nil
		}
		if !wantDefault.IsNull() && !wantDefault.IsUnknown() && (got.IsDefault == nil || *got.IsDefault != wantDefault.ValueBool()) {
			return got, false, nil
		}
		return got, true, nil
	})
	if err != nil {
		return nil, err
	}
	if got == nil {
		return nil, errors.New("association not returned by the service")
	}
	return got, nil
}

func (r *workItemTypeBehaviorResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_workitemtype_behavior Create: provider client not configured")
		return
	}
	var plan workItemTypeBehaviorResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	processUUID, processUUIDParsed := validate.ParseUUIDAttributePtr(&resp.Diagnostics, path.Root("process_id"), plan.ProcessID.ValueString())
	if !processUUIDParsed {
		return
	}
	key := witTypeBehaviorKeyOf(plan, processUUID)

	created, err := r.client.WorkItemTrackingProcessClient.AddBehaviorToWorkItemType(ctx, workitemtrackingprocess.AddBehaviorToWorkItemTypeArgs{
		ProcessId:              key.process,
		WitRefNameForBehaviors: converter.String(key.workItemType),
		Behavior:               witTypeBehaviorBody(key, plan.IsDefault),
	})
	if err != nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("adding behavior %s to work item type %s of process %s: %s", key.behavior, key.workItemType, key.processID, err))
		return
	}
	if witTypeBehaviorNeedsRead(created, plan.IsDefault) {
		settled, settleErr := r.witTypeBehaviorSettled(ctx, key, plan.IsDefault)
		if settleErr != nil {
			// The association exists: record it so Terraform taints it instead of orphaning it.
			applyWitTypeBehavior(&plan, key, created)
			resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
			resp.Diagnostics.AddError("Create error", fmt.Sprintf("waiting for behavior %s on work item type %s of process %s: %s", key.behavior, key.workItemType, key.processID, settleErr))
			return
		}
		created = settled
	}

	applyWitTypeBehavior(&plan, key, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *workItemTypeBehaviorResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_workitemtype_behavior Read: provider client not configured")
		return
	}
	var state workItemTypeBehaviorResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	processUUID, processUUIDParsed := validate.ParseUUIDAttributePtr(&resp.Diagnostics, path.Root("process_id"), state.ProcessID.ValueString())
	if !processUUIDParsed {
		return
	}
	key := witTypeBehaviorKeyOf(state, processUUID)

	got, err := r.client.WorkItemTrackingProcessClient.GetBehaviorForWorkItemType(ctx, key.getArgs())
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading behavior %s of work item type %s in process %s: %s", key.behavior, key.workItemType, key.processID, err))
		return
	}
	if got == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	applyWitTypeBehavior(&state, key, got)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *workItemTypeBehaviorResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_workitemtype_behavior Update: provider client not configured")
		return
	}
	var plan workItemTypeBehaviorResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	processUUID, processUUIDParsed := validate.ParseUUIDAttributePtr(&resp.Diagnostics, path.Root("process_id"), plan.ProcessID.ValueString())
	if !processUUIDParsed {
		return
	}
	key := witTypeBehaviorKeyOf(plan, processUUID)

	updated, err := r.client.WorkItemTrackingProcessClient.UpdateBehaviorToWorkItemType(ctx, workitemtrackingprocess.UpdateBehaviorToWorkItemTypeArgs{
		ProcessId:              key.process,
		WitRefNameForBehaviors: converter.String(key.workItemType),
		Behavior:               witTypeBehaviorBody(key, plan.IsDefault),
	})
	if err != nil {
		resp.Diagnostics.AddError("Update error", fmt.Sprintf("updating behavior %s of work item type %s in process %s: %s", key.behavior, key.workItemType, key.processID, err))
		return
	}
	if witTypeBehaviorNeedsRead(updated, plan.IsDefault) {
		updated, err = r.witTypeBehaviorSettled(ctx, key, plan.IsDefault)
		if err != nil {
			resp.Diagnostics.AddError("Update error", fmt.Sprintf("waiting for behavior %s on work item type %s of process %s: %s", key.behavior, key.workItemType, key.processID, err))
			return
		}
	}

	applyWitTypeBehavior(&plan, key, updated)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *workItemTypeBehaviorResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_workitemtype_behavior Delete: provider client not configured")
		return
	}
	var state workItemTypeBehaviorResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	processUUID, processUUIDParsed := validate.ParseUUIDAttributePtr(&resp.Diagnostics, path.Root("process_id"), state.ProcessID.ValueString())
	if !processUUIDParsed {
		return
	}
	key := witTypeBehaviorKeyOf(state, processUUID)

	if err := r.client.WorkItemTrackingProcessClient.RemoveBehaviorFromWorkItemType(ctx, key.removeArgs()); err != nil {
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("removing behavior %s from work item type %s in process %s: %s", key.behavior, key.workItemType, key.processID, err))
	}
}

// ImportState imports an association by "process_id/work_item_type_id/behavior_ref_name".
func (r *workItemTypeBehaviorResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	key, err := parseWitTypeBehaviorID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	var model workItemTypeBehaviorResourceModel
	model.ID = types.StringValue(witTypeBehaviorID(key))
	model.ProcessID = types.StringValue(key.processID)
	model.WorkItemTypeID = types.StringValue(key.workItemType)
	model.BehaviorRefName = types.StringValue(key.behavior)
	model.IsDefault = types.BoolNull()
	model.IsLegacyDefault = types.BoolNull()
	model.URL = types.StringNull()
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
