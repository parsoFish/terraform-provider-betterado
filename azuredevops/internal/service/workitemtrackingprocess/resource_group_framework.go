package workitemtrackingprocess

// resource_group_framework.go — terraform-plugin-framework implementation of
// betterado_workitemtrackingprocess_group.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = &groupResource{}
	_ resource.ResourceWithConfigure   = &groupResource{}
	_ resource.ResourceWithImportState = &groupResource{}
)

// ── Inline plan modifiers ─────────────────────────────────────────────────────

type groupUseStateForUnknownString struct{}

func (groupUseStateForUnknownString) Description(_ context.Context) string { return "use prior state" }

func (groupUseStateForUnknownString) MarkdownDescription(_ context.Context) string {
	return "use prior state"
}

func (groupUseStateForUnknownString) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

type groupRequiresReplaceString struct{}

func (groupRequiresReplaceString) Description(_ context.Context) string {
	return "requires replacement if changed"
}

func (groupRequiresReplaceString) MarkdownDescription(_ context.Context) string {
	return "requires replacement if changed"
}

func (groupRequiresReplaceString) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

// ── validators ─────────────────────────────────────────────────────────────────

type groupNonWhiteSpaceValidator struct{}

func (v groupNonWhiteSpaceValidator) Description(_ context.Context) string {
	return "value must not be empty or whitespace-only"
}

func (v groupNonWhiteSpaceValidator) MarkdownDescription(_ context.Context) string {
	return "value must not be empty or whitespace-only"
}

func (v groupNonWhiteSpaceValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if strings.TrimSpace(req.ConfigValue.ValueString()) == "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid value", "Value must not be empty or whitespace-only")
	}
}

// ── inline bool default ────────────────────────────────────────────────────────

type groupStaticBoolDefault struct{ value bool }

func (d groupStaticBoolDefault) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %v", d.value)
}

func (d groupStaticBoolDefault) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("defaults to `%v`", d.value)
}

func (d groupStaticBoolDefault) DefaultBool(_ context.Context, _ defaults.BoolRequest, resp *defaults.BoolResponse) {
	resp.PlanValue = types.BoolValue(d.value)
}

// ── resource struct ────────────────────────────────────────────────────────────

type groupResource struct {
	client *client.AggregatedClient
}

// NewGroupResource returns a new resource.Resource for betterado_workitemtrackingprocess_group.
func NewGroupResource() resource.Resource {
	return &groupResource{}
}

// ── Model ──────────────────────────────────────────────────────────────────────

// groupControlModel represents a control nested inside a group.
type groupControlModel struct {
	ID             types.String `tfsdk:"id"`
	Label          types.String `tfsdk:"label"`
	ControlType    types.String `tfsdk:"control_type"`
	Visible        types.Bool   `tfsdk:"visible"`
	ReadOnly       types.Bool   `tfsdk:"read_only"`
	Order          types.Int64  `tfsdk:"order"`
	Metadata       types.String `tfsdk:"metadata"`
	Watermark      types.String `tfsdk:"watermark"`
	Inherited      types.Bool   `tfsdk:"inherited"`
	Overridden     types.Bool   `tfsdk:"overridden"`
	IsContribution types.Bool   `tfsdk:"is_contribution"`
	Contribution   types.List   `tfsdk:"contribution"`
}

// groupContributionModel is the nested contribution block.
type groupContributionModel struct {
	ContributionID        types.String `tfsdk:"contribution_id"`
	Height                types.Int64  `tfsdk:"height"`
	Inputs                types.Map    `tfsdk:"inputs"`
	ShowOnDeletedWorkItem types.Bool   `tfsdk:"show_on_deleted_work_item"`
}

type groupResourceModel struct {
	ID             types.String `tfsdk:"id"`
	ProcessID      types.String `tfsdk:"process_id"`
	WorkItemTypeID types.String `tfsdk:"work_item_type_reference_name"`
	PageID         types.String `tfsdk:"page_id"`
	SectionID      types.String `tfsdk:"section_id"`
	Label          types.String `tfsdk:"label"`
	Order          types.Int64  `tfsdk:"order"`
	Visible        types.Bool   `tfsdk:"visible"`
	Height         types.Int64  `tfsdk:"height"`
	IsContribution types.Bool   `tfsdk:"is_contribution"`
	Inherited      types.Bool   `tfsdk:"inherited"`
	Overridden     types.Bool   `tfsdk:"overridden"`
	Contribution   types.List   `tfsdk:"contribution"`
	Controls       types.List   `tfsdk:"control"`
}

// ── contribution object type ───────────────────────────────────────────────────

var groupContributionAttrTypes = map[string]attr.Type{
	"contribution_id":           types.StringType,
	"height":                    types.Int64Type,
	"inputs":                    types.MapType{ElemType: types.StringType},
	"show_on_deleted_work_item": types.BoolType,
}

var groupContributionObjectType = types.ObjectType{AttrTypes: groupContributionAttrTypes}

// ── control object type ────────────────────────────────────────────────────────

var groupControlAttrTypes = map[string]attr.Type{
	"id":              types.StringType,
	"label":           types.StringType,
	"control_type":    types.StringType,
	"visible":         types.BoolType,
	"read_only":       types.BoolType,
	"order":           types.Int64Type,
	"metadata":        types.StringType,
	"watermark":       types.StringType,
	"inherited":       types.BoolType,
	"overridden":      types.BoolType,
	"is_contribution": types.BoolType,
	"contribution":    types.ListType{ElemType: groupContributionObjectType},
}

var groupControlObjectType = types.ObjectType{AttrTypes: groupControlAttrTypes}

// ── Metadata ───────────────────────────────────────────────────────────────────

func (r *groupResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemtrackingprocess_group"
}

// ── Schema ─────────────────────────────────────────────────────────────────────

func (r *groupResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	contributionSchema := func(description string) schema.ListNestedAttribute {
		return schema.ListNestedAttribute{
			Optional:    true,
			Description: description,
			NestedObject: schema.NestedAttributeObject{
				Attributes: map[string]schema.Attribute{
					"contribution_id": schema.StringAttribute{
						Required:    true,
						Description: "The id for the contribution.",
					},
					"height": schema.Int64Attribute{
						Optional:    true,
						Computed:    true,
						Description: "The height for the contribution.",
					},
					"inputs": schema.MapAttribute{
						Optional:    true,
						ElementType: types.StringType,
						Description: "A dictionary holding key value pairs for contribution inputs.",
					},
					"show_on_deleted_work_item": schema.BoolAttribute{
						Optional:    true,
						Computed:    true,
						Default:     groupStaticBoolDefault{value: false},
						Description: "A value indicating if the contribution should be shown on deleted work item.",
					},
				},
			},
		}
	}

	resp.Schema = schema.Schema{
		Description: "Manages a group in an Azure DevOps process work item type layout.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the group.",
				PlanModifiers: []planmodifier.String{
					groupUseStateForUnknownString{},
				},
			},
			"process_id": schema.StringAttribute{
				Required:    true,
				Validators:  []validator.String{validate.UUIDString()},
				Description: "The ID of the process.",
				PlanModifiers: []planmodifier.String{
					groupRequiresReplaceString{},
				},
			},
			"work_item_type_reference_name": schema.StringAttribute{
				Required:    true,
				Description: "The reference name of the work item type.",
				PlanModifiers: []planmodifier.String{
					groupRequiresReplaceString{},
				},
				Validators: []validator.String{
					groupNonWhiteSpaceValidator{},
				},
			},
			"page_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the page to add the group to.",
				Validators: []validator.String{
					groupNonWhiteSpaceValidator{},
				},
			},
			"section_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the section to add the group to.",
				Validators: []validator.String{
					groupNonWhiteSpaceValidator{},
				},
			},
			"label": schema.StringAttribute{
				Required:    true,
				Description: "Label for the group.",
				Validators: []validator.String{
					groupNonWhiteSpaceValidator{},
				},
			},
			"order": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "Order in which the group should appear in the section.",
			},
			"visible": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     groupStaticBoolDefault{value: true},
				Description: "A value indicating if the group should be hidden or not.",
			},
			"height": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "The height for the contribution group. Only meaningful for a contribution group.",
			},
			"is_contribution": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     groupStaticBoolDefault{value: false},
				Description: "Whether the group is a contribution (an extension group).",
			},
			"inherited": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the group is inherited from a parent layout.",
			},
			"overridden": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the group is overridden by a child layout.",
			},
			"contribution": contributionSchema("Contribution for the group (an extension group)."),
			"control": schema.ListNestedAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Controls to be created with the group. Required for HTML controls which cannot be added to existing groups. The group update API cannot change controls: changing this list replaces the group.",
				PlanModifiers: []planmodifier.List{
					groupControlsRequireReplace{},
				},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Required:    true,
							Description: "The ID of the control (field reference name).",
						},
						"label": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Description: "Label for the control.",
						},
						"control_type": schema.StringAttribute{
							Computed:    true,
							Description: "Type of the control.",
						},
						"visible": schema.BoolAttribute{
							Optional:    true,
							Computed:    true,
							Default:     groupStaticBoolDefault{value: true},
							Description: "Whether the control is visible.",
						},
						"read_only": schema.BoolAttribute{
							Optional:    true,
							Computed:    true,
							Default:     groupStaticBoolDefault{value: false},
							Description: "Whether the control is read-only.",
						},
						"order": schema.Int64Attribute{
							Computed:    true,
							Description: "Order of the control in the group.",
						},
						"metadata": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Description: "Inner text of the control.",
						},
						"watermark": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Description: "Watermark text for the textbox.",
						},
						"inherited": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the control is inherited.",
						},
						"overridden": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the control is overridden.",
						},
						"is_contribution": schema.BoolAttribute{
							Optional:    true,
							Computed:    true,
							Default:     groupStaticBoolDefault{value: false},
							Description: "Whether the control is a contribution.",
						},
						"contribution": contributionSchema("Contribution for the control."),
					},
				},
			},
		},
	}
}

// ── Configure ──────────────────────────────────────────────────────────────────

func (r *groupResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// The service is eventually consistent after a write: Create and Update poll
// the layout until it reflects what was written. Variables so tests can poll fast.
var (
	groupPollTimeout  time.Duration // zero: the retry package's default
	groupPollInterval time.Duration // zero: the retry package's default
)

const (
	groupSettledReads         = 2 // consecutive matching reads after a write
	groupSettledReadsControls = 4 // controls settle more slowly across nodes
)

func (r *groupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_group Create: provider client not configured")
		return
	}

	var model groupResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	processID, processIDParsed := validate.ParseUUIDAttributePtr(&resp.Diagnostics, path.Root("process_id"), model.ProcessID.ValueString())
	if !processIDParsed {
		return
	}

	group, diags := expandGroupWrite(ctx, model)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	controls, diags := expandGroupControls(ctx, model.Controls)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	group.Controls = controls

	witRefName := model.WorkItemTypeID.ValueString()
	pageID := model.PageID.ValueString()
	sectionID := model.SectionID.ValueString()

	createdGroup, err := r.client.WorkItemTrackingProcessClient.AddGroup(ctx, workitemtrackingprocess.AddGroupArgs{
		ProcessId:  processID,
		WitRefName: &witRefName,
		PageId:     &pageID,
		SectionId:  &sectionID,
		Group:      &group,
	})
	if err != nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("creating group: %s", err))
		return
	}
	if createdGroup == nil || createdGroup.Id == nil {
		resp.Diagnostics.AddError("Create error", "created group has no ID")
		return
	}

	model.ID = types.StringValue(*createdGroup.Id)

	expectedControls, settled := 0, groupSettledReads
	if controls != nil {
		expectedControls, settled = len(*controls), groupSettledReadsControls
	}
	settledModel, err := r.groupReadUntilWritten(ctx, model, expectedControls, settled)
	if err != nil {
		resp.Diagnostics.AddError("Create error (read-back)", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &settledModel)...)
}

// groupReadUntilWritten reads the group until the layout reflects want (what was
// just written) and returns the settled model. The wait is bounded by
// groupPollTimeout and the context; a group that is not visible yet counts as
// not settled, any other read error aborts.
func (r *groupResource) groupReadUntilWritten(ctx context.Context, want groupResourceModel, expectedControls, settledReads int) (groupResourceModel, error) {
	settled, err := retry.UntilValue(ctx, retry.Options{
		What:      fmt.Sprintf("group %q to reflect the write", want.ID.ValueString()),
		Timeout:   groupPollTimeout,
		Interval:  groupPollInterval,
		Stable:    settledReads,
		Retryable: func(err error) bool { return errors.Is(err, errGroupNotFound) },
	}, func(ctx context.Context) (groupResourceModel, bool, error) {
		current := want
		if err := r.readGroupIntoModel(ctx, &current); err != nil {
			return current, false, err
		}
		return current, groupReflectsWrite(want, current, expectedControls), nil
	})
	if err != nil {
		return want, fmt.Errorf("waiting for group %q to reflect the write: %w", want.ID.ValueString(), err)
	}
	return settled, nil
}

// groupReflectsWrite reports whether got (a read of the layout) shows every
// value that was written (want). Values the plan left unknown are not checked.
func groupReflectsWrite(want, got groupResourceModel, expectedControls int) bool {
	if want.Label.ValueString() != got.Label.ValueString() {
		return false
	}
	if groupKnown(want.Visible) && want.Visible.ValueBool() != got.Visible.ValueBool() {
		return false
	}
	if groupKnown(want.Order) && want.Order.ValueInt64() != got.Order.ValueInt64() {
		return false
	}
	if groupKnown(want.IsContribution) && want.IsContribution.ValueBool() != got.IsContribution.ValueBool() {
		return false
	}
	if groupKnown(want.Height) && want.Height.ValueInt64() != 0 && want.Height.ValueInt64() != got.Height.ValueInt64() {
		return false
	}
	return len(got.Controls.Elements()) >= expectedControls
}

// groupKnown reports whether a plan value carries a concrete value.
func groupKnown(v attr.Value) bool { return !v.IsNull() && !v.IsUnknown() }

// ── Read ───────────────────────────────────────────────────────────────────────

func (r *groupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_group Read: provider client not configured")
		return
	}

	var model groupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, parsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("process_id"), model.ProcessID.ValueString()); !parsed {
		return
	}

	if err := r.readGroupIntoModel(ctx, &model); err != nil {
		if errors.Is(err, errGroupNotFound) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading group %q: %s", model.ID.ValueString(), err))
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Update ─────────────────────────────────────────────────────────────────────

func (r *groupResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_group Update: provider client not configured")
		return
	}

	var plan, currentState groupResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &currentState)...)
	if resp.Diagnostics.HasError() {
		return
	}
	processID, processIDParsed := validate.ParseUUIDAttributePtr(&resp.Diagnostics, path.Root("process_id"), plan.ProcessID.ValueString())
	if !processIDParsed {
		return
	}

	plan.ID = currentState.ID
	groupID := plan.ID.ValueString()
	witRefName := plan.WorkItemTypeID.ValueString()
	pageID := plan.PageID.ValueString()
	sectionID := plan.SectionID.ValueString()

	updateGroup, diags := expandGroupWrite(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// If page_id or section_id changed, we need to move the group
	oldPageID := currentState.PageID.ValueString()
	oldSectionID := currentState.SectionID.ValueString()

	if pageID != oldPageID || sectionID != oldSectionID {
		_, err := r.client.WorkItemTrackingProcessClient.MoveGroupToPage(ctx, workitemtrackingprocess.MoveGroupToPageArgs{
			ProcessId:           processID,
			WitRefName:          &witRefName,
			PageId:              &pageID,
			SectionId:           &sectionID,
			GroupId:             &groupID,
			Group:               &updateGroup,
			RemoveFromPageId:    &oldPageID,
			RemoveFromSectionId: &oldSectionID,
		})
		if err != nil {
			resp.Diagnostics.AddError("Update error", fmt.Sprintf("moving group: %s", err))
			return
		}
	} else {
		_, err := r.client.WorkItemTrackingProcessClient.UpdateGroup(ctx, workitemtrackingprocess.UpdateGroupArgs{
			ProcessId:  processID,
			WitRefName: &witRefName,
			PageId:     &pageID,
			SectionId:  &sectionID,
			GroupId:    &groupID,
			Group:      &updateGroup,
		})
		if err != nil {
			resp.Diagnostics.AddError("Update error", fmt.Sprintf("updating group: %s", err))
			return
		}
	}

	settledModel, err := r.groupReadUntilWritten(ctx, plan, 0, groupSettledReads)
	if err != nil {
		resp.Diagnostics.AddError("Update error (read-back)", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &settledModel)...)
}

// groupDeleteRetryTimeout bounds the retry of a group delete the service refuses with TF401349.
const groupDeleteRetryTimeout = 10 * time.Minute

// ── Delete ─────────────────────────────────────────────────────────────────────

func (r *groupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_group Delete: provider client not configured")
		return
	}

	var model groupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	processID, processIDParsed := validate.ParseUUIDAttributePtr(&resp.Diagnostics, path.Root("process_id"), model.ProcessID.ValueString())
	if !processIDParsed {
		return
	}

	groupID := model.ID.ValueString()
	witRefName := model.WorkItemTypeID.ValueString()
	pageID := model.PageID.ValueString()
	sectionID := model.SectionID.ValueString()

	// The service answers TF401349 while a control that was just moved out of
	// the group is still settling; retry that (as the control resource does).
	err := utils.RetryOnUnexpectedException(ctx, groupDeleteRetryTimeout, func() error {
		return r.client.WorkItemTrackingProcessClient.RemoveGroup(ctx, workitemtrackingprocess.RemoveGroupArgs{
			ProcessId:  processID,
			WitRefName: &witRefName,
			PageId:     &pageID,
			SectionId:  &sectionID,
			GroupId:    &groupID,
		})
	})
	if err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("deleting group %q: %s", model.Label.ValueString(), err))
	}
}

// ── ImportState ────────────────────────────────────────────────────────────────

// ImportState imports by "process_id/work_item_type_reference_name/page_id/section_id/group_id".
func (r *groupResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.SplitN(req.ID, "/", 5)
	if len(parts) != 5 {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected process_id/work_item_type_reference_name/page_id/section_id/group_id, got %q", req.ID))
		return
	}
	if _, err := uuid.Parse(parts[0]); err != nil {
		resp.Diagnostics.AddError("Invalid process_id", fmt.Sprintf("process_id must be a UUID: %s", err))
		return
	}

	model := groupResourceModel{
		ProcessID:      types.StringValue(parts[0]),
		WorkItemTypeID: types.StringValue(parts[1]),
		PageID:         types.StringValue(parts[2]),
		SectionID:      types.StringValue(parts[3]),
		ID:             types.StringValue(parts[4]),
	}

	if err := r.readGroupIntoModel(ctx, &model); err != nil {
		resp.Diagnostics.AddError("Import error", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
