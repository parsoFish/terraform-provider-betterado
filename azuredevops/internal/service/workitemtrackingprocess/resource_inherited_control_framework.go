package workitemtrackingprocess

// resource_inherited_control_framework.go — terraform-plugin-framework implementation of
// betterado_workitemtrackingprocess_inherited_control.

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = &inheritedControlResource{}
	_ resource.ResourceWithConfigure   = &inheritedControlResource{}
	_ resource.ResourceWithImportState = &inheritedControlResource{}
)

// ── Inline plan modifiers ─────────────────────────────────────────────────────

type inheritedControlUseStateForUnknownString struct{}

func (inheritedControlUseStateForUnknownString) Description(_ context.Context) string {
	return "use prior state"
}

func (inheritedControlUseStateForUnknownString) MarkdownDescription(_ context.Context) string {
	return "use prior state"
}

func (inheritedControlUseStateForUnknownString) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

type inheritedControlRequiresReplaceString struct{}

func (inheritedControlRequiresReplaceString) Description(_ context.Context) string {
	return "requires replacement if changed"
}

func (inheritedControlRequiresReplaceString) MarkdownDescription(_ context.Context) string {
	return "requires replacement if changed"
}

func (inheritedControlRequiresReplaceString) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

// How long, and how often, applyAndSettle polls the layout after a write.
// Variables so unit tests do not sleep.
var (
	inheritedControlSettleTimeout  time.Duration // zero: the retry package's default
	inheritedControlSettleInterval time.Duration // zero: the retry package's default
)

// ── resource struct ────────────────────────────────────────────────────────────

type inheritedControlResource struct {
	client *client.AggregatedClient
}

// NewInheritedControlResource returns a new resource.Resource for betterado_workitemtrackingprocess_inherited_control.
func NewInheritedControlResource() resource.Resource {
	return &inheritedControlResource{}
}

// ── Model ──────────────────────────────────────────────────────────────────────

type inheritedControlResourceModel struct {
	ID             types.String `tfsdk:"id"`
	ProcessID      types.String `tfsdk:"process_id"`
	WorkItemTypeID types.String `tfsdk:"work_item_type_id"`
	GroupID        types.String `tfsdk:"group_id"`
	ControlID      types.String `tfsdk:"control_id"`
	Label          types.String `tfsdk:"label"`
	Visible        types.Bool   `tfsdk:"visible"`
	ControlType    types.String `tfsdk:"control_type"`
	Inherited      types.Bool   `tfsdk:"inherited"`
	Overridden     types.Bool   `tfsdk:"overridden"`
	IsContribution types.Bool   `tfsdk:"is_contribution"`
	Height         types.Int64  `tfsdk:"height"`
	Contribution   types.List   `tfsdk:"contribution"`
}

// ── Metadata ───────────────────────────────────────────────────────────────────

func (r *inheritedControlResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemtrackingprocess_inherited_control"
}

// ── Schema ─────────────────────────────────────────────────────────────────────

func (r *inheritedControlResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the customisation of an inherited control in an Azure DevOps process work item type layout.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the control (same as control_id).",
				PlanModifiers: []planmodifier.String{
					inheritedControlUseStateForUnknownString{},
				},
			},
			"process_id": schema.StringAttribute{
				Required:    true,
				Validators:  []validator.String{validate.UUIDString()},
				Description: "The ID of the process.",
				PlanModifiers: []planmodifier.String{
					inheritedControlRequiresReplaceString{},
				},
			},
			"work_item_type_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID (reference name) of the work item type.",
				PlanModifiers: []planmodifier.String{
					inheritedControlRequiresReplaceString{},
				},
			},
			"group_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the group containing the control.",
				PlanModifiers: []planmodifier.String{
					inheritedControlRequiresReplaceString{},
				},
			},
			"control_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the inherited control to customize.",
				PlanModifiers: []planmodifier.String{
					inheritedControlRequiresReplaceString{},
				},
			},
			"label": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Label for the control.",
				PlanModifiers: []planmodifier.String{
					inheritedControlUseStateForUnknownString{},
				},
			},
			"visible": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Whether the control should be visible.",
			},
			"control_type": schema.StringAttribute{
				Computed:    true,
				Description: "Type of the control.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"inherited": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether this layout node has been inherited from a parent layout.",
			},
			"overridden": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether this layout node has been overridden by a child layout (true once customised).",
			},
			"is_contribution": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the layout node is a contribution.",
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},
			"height": schema.Int64Attribute{
				Computed:    true,
				Description: "Height of the control, for html controls.",
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
			"contribution": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Contribution for the control.",
				PlanModifiers: []planmodifier.List{
					listplanmodifier.UseStateForUnknown(),
				},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"contribution_id": schema.StringAttribute{
							Computed:    true,
							Description: "The id for the contribution.",
						},
						"height": schema.Int64Attribute{
							Computed:    true,
							Description: "The height for the contribution.",
						},
						"inputs": schema.MapAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "Key value pairs for contribution inputs.",
						},
						"show_on_deleted_work_item": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the contribution shows on deleted work items.",
						},
					},
				},
			},
		},
	}
}

// ── Configure ──────────────────────────────────────────────────────────────────

func (r *inheritedControlResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ── Create ─────────────────────────────────────────────────────────────────────

func (r *inheritedControlResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_inherited_control Create: provider client not configured")
		return
	}

	var model inheritedControlResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	processUUID, processUUIDParsed := validate.ParseUUIDAttributePtr(&resp.Diagnostics, path.Root("process_id"), model.ProcessID.ValueString())
	if !processUUIDParsed {
		return
	}

	controlID := model.ControlID.ValueString()
	witRefName := model.WorkItemTypeID.ValueString()
	groupID := model.GroupID.ValueString()

	// Verify control is inherited
	workItemType, err := r.client.WorkItemTrackingProcessClient.GetProcessWorkItemType(ctx, workitemtrackingprocess.GetProcessWorkItemTypeArgs{
		ProcessId:  processUUID,
		WitRefName: &witRefName,
		Expand:     &workitemtrackingprocess.GetWorkItemTypeExpandValues.Layout,
	})
	if err != nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("getting work item type: %s", err))
		return
	}

	group := findGroupById(workItemType.Layout, groupID)
	if group == nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("group %s not found in layout", groupID))
		return
	}

	existingControl := findControlInGroup(group, controlID)
	if existingControl == nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("control %s not found in group %s", controlID, groupID))
		return
	}

	if existingControl.Inherited == nil || !*existingControl.Inherited {
		resp.Diagnostics.AddError("Create error",
			fmt.Sprintf("control %s is not inherited, use betterado_workitemtrackingprocess_control to manage custom controls", controlID))
		return
	}

	model.ID = types.StringValue(controlID)

	// Apply customisation and wait until the layout read reflects it.
	if err := r.applyAndSettle(ctx, &model); err != nil {
		resp.Diagnostics.AddError("Create error (update)", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Read ───────────────────────────────────────────────────────────────────────

func (r *inheritedControlResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_inherited_control Read: provider client not configured")
		return
	}

	var model inheritedControlResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, parsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("process_id"), model.ProcessID.ValueString()); !parsed {
		return
	}

	if err := r.readIntoModel(ctx, &model); err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Update ─────────────────────────────────────────────────────────────────────

func (r *inheritedControlResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_inherited_control Update: provider client not configured")
		return
	}

	var plan, currentState inheritedControlResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &currentState)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, parsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("process_id"), plan.ProcessID.ValueString()); !parsed {
		return
	}

	plan.ID = currentState.ID

	if err := r.applyAndSettle(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Update error", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// ── Delete ─────────────────────────────────────────────────────────────────────

// Delete reverts the inherited control customisation by removing it from the group.
func (r *inheritedControlResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_inherited_control Delete: provider client not configured")
		return
	}

	var model inheritedControlResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	processID, processIDParsed := validate.ParseUUIDAttributePtr(&resp.Diagnostics, path.Root("process_id"), model.ProcessID.ValueString())
	if !processIDParsed {
		return
	}

	controlID := model.ID.ValueString()
	witRefName := model.WorkItemTypeID.ValueString()
	groupID := model.GroupID.ValueString()

	err := r.client.WorkItemTrackingProcessClient.RemoveControlFromGroup(ctx, workitemtrackingprocess.RemoveControlFromGroupArgs{
		ProcessId:  processID,
		WitRefName: &witRefName,
		GroupId:    &groupID,
		ControlId:  &controlID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("reverting inherited control: %s", err))
	}
}

// ── ImportState ────────────────────────────────────────────────────────────────

func (r *inheritedControlResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.SplitN(req.ID, "/", 4)
	if len(parts) != 4 {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected process_id/work_item_type_id/group_id/control_id, got %q", req.ID))
		return
	}
	if _, err := uuid.Parse(parts[0]); err != nil {
		resp.Diagnostics.AddError("Invalid process_id", fmt.Sprintf("process_id must be a UUID: %s", err))
		return
	}

	model := inheritedControlResourceModel{
		ProcessID:      types.StringValue(parts[0]),
		WorkItemTypeID: types.StringValue(parts[1]),
		GroupID:        types.StringValue(parts[2]),
		ControlID:      types.StringValue(parts[3]),
		ID:             types.StringValue(parts[3]),
	}

	if err := r.readIntoModel(ctx, &model); err != nil {
		resp.Diagnostics.AddError("Import error", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Helpers ────────────────────────────────────────────────────────────────────

// inheritedControlNotFoundError is the 404 the resource reports when the
// group or control is no longer in the layout (deleted outside Terraform).
func inheritedControlNotFoundError(format string, args ...any) error {
	return azuredevops.WrappedError{
		StatusCode: converter.Int(http.StatusNotFound),
		Message:    converter.String(fmt.Sprintf(format, args...)),
	}
}

func (r *inheritedControlResource) readIntoModel(ctx context.Context, model *inheritedControlResourceModel) error {
	processUUID, uuidErr := validate.ParseUUIDPtr("process_id", model.ProcessID.ValueString())
	if uuidErr != nil {
		return uuidErr
	}
	controlID := model.ID.ValueString()
	witRefName := model.WorkItemTypeID.ValueString()
	groupID := model.GroupID.ValueString()

	workItemType, err := r.client.WorkItemTrackingProcessClient.GetProcessWorkItemType(ctx, workitemtrackingprocess.GetProcessWorkItemTypeArgs{
		ProcessId:  processUUID,
		WitRefName: &witRefName,
		Expand:     &workitemtrackingprocess.GetWorkItemTypeExpandValues.Layout,
	})
	if err != nil {
		// Returned as is: the not-found check reads the SDK error's status code.
		return err
	}

	group := findGroupById(workItemType.Layout, groupID)
	if group == nil {
		return inheritedControlNotFoundError("group %s not found in layout", groupID)
	}

	control := findControlInGroup(group, controlID)
	if control == nil {
		return inheritedControlNotFoundError("control %s not found in group %s", controlID, groupID)
	}

	return flattenInheritedControl(model, control)
}

// applyAndSettle writes the customisation, then reads the layout until it
// reflects what was written. The PATCH response is only an echo of the request
// body (no inherited or overridden flag, no label of an untouched control), so
// state cannot be built from it, and the layout read straight after a write can
// still show the old values.
func (r *inheritedControlResource) applyAndSettle(ctx context.Context, model *inheritedControlResourceModel) error {
	if _, err := r.applyCustomisation(ctx, *model); err != nil {
		return err
	}

	want := *model
	err := retry.Until(ctx, retry.Options{
		What:      "the customisation to be readable",
		Timeout:   inheritedControlSettleTimeout,
		Interval:  inheritedControlSettleInterval,
		Retryable: utils.ResponseWasNotFound,
	}, func(ctx context.Context) (bool, error) {
		got := want
		if readErr := r.readIntoModel(ctx, &got); readErr != nil {
			return false, readErr
		}
		if !inheritedControlReflects(want, got) {
			return false, nil
		}
		*model = got
		return true, nil
	})
	if err != nil {
		return fmt.Errorf("waiting for the customisation to be readable: %w", err)
	}
	return nil
}

func (r *inheritedControlResource) applyCustomisation(ctx context.Context, model inheritedControlResourceModel) (*workitemtrackingprocess.Control, error) {
	processID, uuidErr := validate.ParseUUIDPtr("process_id", model.ProcessID.ValueString())
	if uuidErr != nil {
		return nil, uuidErr
	}
	controlID := model.ID.ValueString()
	witRefName := model.WorkItemTypeID.ValueString()
	groupID := model.GroupID.ValueString()

	return r.client.WorkItemTrackingProcessClient.UpdateControl(ctx, workitemtrackingprocess.UpdateControlArgs{
		ProcessId:  processID,
		WitRefName: &witRefName,
		GroupId:    &groupID,
		ControlId:  &controlID,
		Control:    expandInheritedControl(model),
	})
}
