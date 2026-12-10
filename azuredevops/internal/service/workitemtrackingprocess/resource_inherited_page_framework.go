package workitemtrackingprocess

// resource_inherited_page_framework.go — terraform-plugin-framework implementation of
// betterado_workitemtrackingprocess_inherited_page.
//
// An "inherited page" is a page that exists on an inherited work item type. It
// cannot be created or destroyed — it can only be customised (label changed) and
// reverted.  "Create" means: record the page_id and apply the label customisation.
// "Delete" means: call RemovePage which reverts the page back to its inherited
// defaults (the page still exists in ADO; only the customisation is gone).

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = &inheritedPageResource{}
	_ resource.ResourceWithConfigure   = &inheritedPageResource{}
	_ resource.ResourceWithImportState = &inheritedPageResource{}
)

// ── Inline plan modifiers ─────────────────────────────────────────────────────
// (stringplanmodifier sub-package is not vendored in this project.)

type inheritedPageUseStateForUnknownString struct{}

func (inheritedPageUseStateForUnknownString) Description(_ context.Context) string {
	return "use prior state"
}

func (inheritedPageUseStateForUnknownString) MarkdownDescription(_ context.Context) string {
	return "use prior state"
}

func (inheritedPageUseStateForUnknownString) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

type inheritedPageRequiresReplaceString struct{}

func (inheritedPageRequiresReplaceString) Description(_ context.Context) string {
	return "requires replacement if changed"
}

func (inheritedPageRequiresReplaceString) MarkdownDescription(_ context.Context) string {
	return "requires replacement if changed"
}

func (inheritedPageRequiresReplaceString) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

// ── resource struct ────────────────────────────────────────────────────────────

type inheritedPageResource struct {
	client *client.AggregatedClient
}

// NewInheritedPageResource returns a new resource.Resource for betterado_workitemtrackingprocess_inherited_page.
func NewInheritedPageResource() resource.Resource {
	return &inheritedPageResource{}
}

// ── Model ──────────────────────────────────────────────────────────────────────

type inheritedPageResourceModel struct {
	ID             types.String `tfsdk:"id"`
	ProcessID      types.String `tfsdk:"process_id"`
	WorkItemTypeID types.String `tfsdk:"work_item_type_id"`
	PageID         types.String `tfsdk:"page_id"`
	Label          types.String `tfsdk:"label"`
	PageType       types.String `tfsdk:"page_type"`
	Locked         types.Bool   `tfsdk:"locked"`
	Inherited      types.Bool   `tfsdk:"inherited"`
	Overridden     types.Bool   `tfsdk:"overridden"`
	IsContribution types.Bool   `tfsdk:"is_contribution"`
	Contribution   types.Object `tfsdk:"contribution"`
	Sections       types.List   `tfsdk:"sections"`
}

// ── Metadata ───────────────────────────────────────────────────────────────────

func (r *inheritedPageResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemtrackingprocess_inherited_page"
}

// ── Schema ─────────────────────────────────────────────────────────────────────

func (r *inheritedPageResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the customisation of an inherited page in an Azure DevOps process work item type layout.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the page (same as page_id).",
				PlanModifiers: []planmodifier.String{
					inheritedPageUseStateForUnknownString{},
				},
			},
			"process_id": schema.StringAttribute{
				Required:    true,
				Validators:  []validator.String{validate.UUIDString()},
				Description: "The ID of the process.",
				PlanModifiers: []planmodifier.String{
					inheritedPageRequiresReplaceString{},
				},
			},
			"work_item_type_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID (reference name) of the work item type.",
				PlanModifiers: []planmodifier.String{
					inheritedPageRequiresReplaceString{},
				},
			},
			"page_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the inherited page to customise.",
				PlanModifiers: []planmodifier.String{
					inheritedPageRequiresReplaceString{},
				},
			},
			"label": schema.StringAttribute{
				Required:    true,
				Description: "Label for the page.",
			},
			"page_type": schema.StringAttribute{
				Computed:      true,
				Description:   "The type of the page (custom, history, links or attachments).",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"locked": schema.BoolAttribute{
				Computed:      true,
				Description:   "Whether user operations on the page and its contents are blocked.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"inherited": schema.BoolAttribute{
				Computed:      true,
				Description:   "Whether the page is inherited from the parent layout.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"overridden": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the page has been customised (true once the inherited page is overridden).",
			},
			"is_contribution": schema.BoolAttribute{
				Computed:      true,
				Description:   "Whether the page is a contribution.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"contribution": schema.SingleNestedAttribute{
				Computed:      true,
				Description:   "The contribution of the page, when it is one.",
				Attributes:    witResourceAttributes(witContributionFields),
				PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
			},
			"sections": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The sections of the page, with their groups and controls.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: witResourceAttributes(witSectionFields),
				},
			},
		},
	}
}

// ── Configure ──────────────────────────────────────────────────────────────────

func (r *inheritedPageResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// Create sets the label on an existing inherited page and records it in state.
func (r *inheritedPageResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_inherited_page Create: provider client not configured")
		return
	}

	var model inheritedPageResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, parsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("process_id"), model.ProcessID.ValueString()); !parsed {
		return
	}

	pageID := model.PageID.ValueString()

	// Verify the page exists and is inherited before applying customisation.
	page, err := r.getPage(ctx, model.ProcessID.ValueString(), model.WorkItemTypeID.ValueString(), pageID)
	if err != nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("finding page %q: %s", pageID, err))
		return
	}
	if page == nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("page %q not found in work item type layout", pageID))
		return
	}
	if page.Inherited == nil || !*page.Inherited {
		resp.Diagnostics.AddError("Create error",
			fmt.Sprintf("page %q is not inherited; use betterado_workitemtrackingprocess_page to manage custom pages", pageID))
		return
	}

	// The ID is the page_id.
	model.ID = types.StringValue(pageID)

	// Apply the label customisation and build state from what the service reports once it
	// reflects the write.
	if err := r.applyCustomisation(ctx, &model); err != nil {
		resp.Diagnostics.AddError("Create error (customise page)", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Read ───────────────────────────────────────────────────────────────────────

func (r *inheritedPageResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_inherited_page Read: provider client not configured")
		return
	}

	var model inheritedPageResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, parsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("process_id"), model.ProcessID.ValueString()); !parsed {
		return
	}

	if err := r.readIntoModel(ctx, &model); err != nil {
		if errors.Is(err, errInheritedPageGone) {
			// Deleted outside Terraform.
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Update ─────────────────────────────────────────────────────────────────────

func (r *inheritedPageResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_inherited_page Update: provider client not configured")
		return
	}

	var plan, currentState inheritedPageResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &currentState)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, parsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("process_id"), plan.ProcessID.ValueString()); !parsed {
		return
	}

	plan.ID = currentState.ID

	if err := r.applyCustomisation(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Update error", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// ── Delete ─────────────────────────────────────────────────────────────────────

// Delete reverts the inherited page customisation back to default by calling
// RemovePage. The page still exists in ADO; only the custom label is removed.
func (r *inheritedPageResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_inherited_page Delete: provider client not configured")
		return
	}

	var model inheritedPageResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	processID, processIDParsed := validate.ParseUUIDAttributePtr(&resp.Diagnostics, path.Root("process_id"), model.ProcessID.ValueString())
	if !processIDParsed {
		return
	}

	pageID := model.ID.ValueString()
	witRefName := model.WorkItemTypeID.ValueString()

	err := r.client.WorkItemTrackingProcessClient.RemovePage(ctx, workitemtrackingprocess.RemovePageArgs{
		ProcessId:  processID,
		WitRefName: &witRefName,
		PageId:     &pageID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("reverting inherited page: %s", err))
	}
}

// ── ImportState ────────────────────────────────────────────────────────────────

// ImportState imports by "process_id/work_item_type_id/page_id".
func (r *inheritedPageResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.SplitN(req.ID, "/", 3)
	if len(parts) != 3 {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected process_id/work_item_type_id/page_id, got %q", req.ID))
		return
	}
	if _, err := uuid.Parse(parts[0]); err != nil {
		resp.Diagnostics.AddError("Invalid process_id", fmt.Sprintf("process_id must be a UUID: %s", err))
		return
	}

	model := inheritedPageResourceModel{
		ProcessID:      types.StringValue(parts[0]),
		WorkItemTypeID: types.StringValue(parts[1]),
		PageID:         types.StringValue(parts[2]),
		ID:             types.StringValue(parts[2]),
	}

	if err := r.readIntoModel(ctx, &model); err != nil {
		resp.Diagnostics.AddError("Import error", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Helpers ────────────────────────────────────────────────────────────────────

// getPage fetches the work item type layout and returns the page with the given ID (or nil).
func (r *inheritedPageResource) getPage(ctx context.Context, processID, witRefName, pageID string) (*workitemtrackingprocess.Page, error) {
	processUUID, uuidErr := validate.ParseUUIDPtr("process_id", processID)
	if uuidErr != nil {
		return nil, uuidErr
	}
	workItemType, err := r.client.WorkItemTrackingProcessClient.GetProcessWorkItemType(ctx, workitemtrackingprocess.GetProcessWorkItemTypeArgs{
		ProcessId:  processUUID,
		WitRefName: &witRefName,
		Expand:     &workitemtrackingprocess.GetWorkItemTypeExpandValues.Layout,
	})
	if err != nil {
		return nil, err
	}
	return findPageByIDFramework(workItemType.Layout, pageID), nil
}

// errInheritedPageGone means the page (or its work item type or process) no longer exists.
var errInheritedPageGone = errors.New("inherited page not found")

// inheritedPageMinPollInterval is the wait between reads while the service catches up with a
// write. Set to 0 in tests.
var inheritedPageMinPollInterval = 2 * time.Second

// readIntoModel fetches the page and writes its fields into model. A page that no longer exists
// is reported as errInheritedPageGone; every other failure is returned as is.
func (r *inheritedPageResource) readIntoModel(ctx context.Context, model *inheritedPageResourceModel) error {
	pageID := model.ID.ValueString()

	page, err := r.getPage(ctx, model.ProcessID.ValueString(), model.WorkItemTypeID.ValueString(), pageID)
	if err != nil {
		if witNotFound(err) {
			return fmt.Errorf("%w: %s", errInheritedPageGone, err)
		}
		return fmt.Errorf("getting page %q: %w", pageID, err)
	}
	if page == nil {
		return fmt.Errorf("%w: page %q is not in the layout", errInheritedPageGone, pageID)
	}

	if diags := inheritedPageFlatten(model, page); diags.HasError() {
		return fmt.Errorf("flattening page %q: %s", pageID, diags)
	}
	return nil
}

// inheritedPageFlatten writes the API page into model. Nothing is mutated but model.
func inheritedPageFlatten(model *inheritedPageResourceModel, page *workitemtrackingprocess.Page) diag.Diagnostics {
	var b witBuilder
	if page.Label != nil {
		model.Label = types.StringValue(*page.Label)
	}
	model.PageType = types.StringNull()
	if page.PageType != nil {
		model.PageType = types.StringValue(string(*page.PageType))
	}
	// The service leaves a false flag out of the response.
	model.Locked = types.BoolValue(page.Locked != nil && *page.Locked)
	model.Inherited = types.BoolValue(page.Inherited != nil && *page.Inherited)
	model.Overridden = types.BoolValue(page.Overridden != nil && *page.Overridden)
	model.IsContribution = types.BoolValue(page.IsContribution != nil && *page.IsContribution)
	model.Contribution = b.contribution(page.Contribution)
	model.Sections = b.sections(page.Sections)
	// Ensure page_id matches id in state.
	model.PageID = model.ID
	return b.diags
}

// inheritedPageReflects reports whether page carries the label the model asks for.
func inheritedPageReflects(page *workitemtrackingprocess.Page, want inheritedPageResourceModel) bool {
	return page != nil && page.Label != nil && *page.Label == want.Label.ValueString()
}

// applyCustomisation sends the desired label and fills model from the service once a read of
// the layout reflects it. The PATCH response is a partial page (no order, locked, inherited or
// overridden), so state is never built from it.
//
// The service accepts visible and order in the PATCH body of an inherited page but never applies
// them to the layout it serves (verified live: a page patched with visible=false and order=3
// still reads visible=true and its original order), so neither is exposed as a setting.
func (r *inheritedPageResource) applyCustomisation(ctx context.Context, model *inheritedPageResourceModel) error {
	processID, uuidErr := validate.ParseUUIDPtr("process_id", model.ProcessID.ValueString())
	if uuidErr != nil {
		return uuidErr
	}
	pageID := model.ID.ValueString()
	witRefName := model.WorkItemTypeID.ValueString()

	if _, err := r.client.WorkItemTrackingProcessClient.UpdatePage(ctx, workitemtrackingprocess.UpdatePageArgs{
		ProcessId:  processID,
		WitRefName: &witRefName,
		Page:       &workitemtrackingprocess.Page{Id: &pageID, Label: converter.String(model.Label.ValueString())},
	}); err != nil {
		return fmt.Errorf("updating page %q: %w", pageID, err)
	}

	want := *model
	settled, err := retry.UntilValue(ctx, retry.Options{
		What:     fmt.Sprintf("page %q to reflect the update", pageID),
		Timeout:  inheritedPageSettleTimeout,
		Interval: inheritedPageMinPollInterval,
	}, func(ctx context.Context) (*workitemtrackingprocess.Page, bool, error) {
		page, err := r.getPage(ctx, model.ProcessID.ValueString(), witRefName, pageID)
		if err != nil {
			return nil, false, fmt.Errorf("getting page %q: %w", pageID, err)
		}
		if page == nil {
			return nil, false, fmt.Errorf("page %q is not in the layout after the update", pageID)
		}
		return page, inheritedPageReflects(page, want), nil
	})
	if err != nil {
		return retry.Wrapf(err, "waiting for page %q to reflect the update", pageID)
	}
	if diags := inheritedPageFlatten(model, settled); diags.HasError() {
		return fmt.Errorf("flattening page %q: %s", pageID, diags)
	}
	return nil
}

// inheritedPageSettleTimeout bounds the wait for a write to become visible.
const inheritedPageSettleTimeout = 2 * time.Minute
