package workitemtrackingprocess

// resource_page_framework.go — terraform-plugin-framework implementation of
// betterado_workitemtrackingprocess_page.

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = &pageResource{}
	_ resource.ResourceWithConfigure   = &pageResource{}
	_ resource.ResourceWithImportState = &pageResource{}
)

// ── Inline plan modifiers and defaults ────────────────────────────────────────
// (stringplanmodifier / booldefault sub-packages are not vendored in this project.)

type pageUseStateForUnknownString struct{}

func (pageUseStateForUnknownString) Description(_ context.Context) string { return "use prior state" }

func (pageUseStateForUnknownString) MarkdownDescription(_ context.Context) string {
	return "use prior state"
}

func (pageUseStateForUnknownString) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

type pageRequiresReplaceString struct{}

func (pageRequiresReplaceString) Description(_ context.Context) string {
	return "requires replacement if changed"
}

func (pageRequiresReplaceString) MarkdownDescription(_ context.Context) string {
	return "requires replacement if changed"
}

func (pageRequiresReplaceString) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

type pageStaticBoolDefault struct{ value bool }

func (d pageStaticBoolDefault) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %v", d.value)
}

func (d pageStaticBoolDefault) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("defaults to `%v`", d.value)
}

func (d pageStaticBoolDefault) DefaultBool(_ context.Context, _ defaults.BoolRequest, resp *defaults.BoolResponse) {
	resp.PlanValue = types.BoolValue(d.value)
}

// ── resource struct ────────────────────────────────────────────────────────────

type pageResource struct {
	client *client.AggregatedClient
}

// NewPageResource returns a new resource.Resource for betterado_workitemtrackingprocess_page.
func NewPageResource() resource.Resource {
	return &pageResource{}
}

// ── Model ──────────────────────────────────────────────────────────────────────

type pageResourceModel struct {
	ID             types.String `tfsdk:"id"`
	ProcessID      types.String `tfsdk:"process_id"`
	WorkItemTypeID types.String `tfsdk:"work_item_type_id"`
	Label          types.String `tfsdk:"label"`
	Order          types.Int64  `tfsdk:"order"`
	Visible        types.Bool   `tfsdk:"visible"`
	Sections       types.List   `tfsdk:"sections"`
	PageType       types.String `tfsdk:"page_type"`
	Locked         types.Bool   `tfsdk:"locked"`
	Inherited      types.Bool   `tfsdk:"inherited"`
	Overridden     types.Bool   `tfsdk:"overridden"`
	IsContribution types.Bool   `tfsdk:"is_contribution"`
	Contribution   types.List   `tfsdk:"contribution"`
}

// ── Metadata ───────────────────────────────────────────────────────────────────

func (r *pageResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemtrackingprocess_page"
}

// ── Schema ─────────────────────────────────────────────────────────────────────

func (r *pageResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a page in the layout of a work item type in an Azure DevOps process.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the page.",
				PlanModifiers: []planmodifier.String{
					pageUseStateForUnknownString{},
				},
			},
			"process_id": schema.StringAttribute{
				Required:    true,
				Validators:  []validator.String{validate.UUIDString()},
				Description: "The ID of the process.",
				PlanModifiers: []planmodifier.String{
					pageRequiresReplaceString{},
				},
			},
			"work_item_type_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID (reference name) of the work item type.",
				PlanModifiers: []planmodifier.String{
					pageRequiresReplaceString{},
				},
			},
			"label": schema.StringAttribute{
				Required:    true,
				Description: "The label for the page.",
			},
			"order": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "Order in which the page should appear in the layout.",
			},
			"visible": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     pageStaticBoolDefault{value: true},
				Description: "A value indicating if the page should be visible or not.",
			},
			"sections": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The sections of the page.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Computed:    true,
							Description: "The ID of the section.",
						},
						"overridden": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the section has been overridden by a child layout.",
						},
						"groups": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The groups in the section, in the order the service returns them.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"id":              schema.StringAttribute{Computed: true, Description: "The ID of the group."},
									"label":           schema.StringAttribute{Computed: true, Description: "The label of the group."},
									"order":           schema.Int64Attribute{Computed: true, Description: "The order of the group in the section."},
									"visible":         schema.BoolAttribute{Computed: true, Description: "Whether the group is visible."},
									"height":          schema.Int64Attribute{Computed: true, Description: "The height of the group when it is a contribution."},
									"inherited":       schema.BoolAttribute{Computed: true, Description: "Whether the group was inherited from a parent layout."},
									"overridden":      schema.BoolAttribute{Computed: true, Description: "Whether the group has been overridden by a child layout."},
									"is_contribution": schema.BoolAttribute{Computed: true, Description: "Whether the group is an extension contribution."},
								},
							},
						},
					},
				},
			},
			"page_type": schema.StringAttribute{
				Computed:    true,
				Description: "The type of the page as the service reports it (`custom`, `history`, `links` or `attachments`). Pages created by this resource are always `custom`.",
				PlanModifiers: []planmodifier.String{
					pageUseStateForUnknownString{},
				},
			},
			"locked": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether user operations on the page and its contents are not permitted.",
			},
			"inherited": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the page has been inherited from a parent layout.",
			},
			"overridden": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the page has been overridden by a child layout.",
			},
			"is_contribution": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     pageStaticBoolDefault{value: false},
				Description: "Whether the page is an extension contribution. Set it together with `contribution`.",
			},
			"contribution": schema.ListNestedAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The extension contribution that renders the page. At most one block.",
				Validators: []validator.List{
					listvalidator.SizeAtMost(1),
				},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"contribution_id": schema.StringAttribute{
							Required:    true,
							Description: "The id of the contribution.",
						},
						"height": schema.Int64Attribute{
							Optional:    true,
							Computed:    true,
							Description: "The height of the contribution.",
						},
						"inputs": schema.MapAttribute{
							Optional:    true,
							Computed:    true,
							ElementType: types.StringType,
							Description: "Key value pairs for the contribution inputs.",
						},
						"show_on_deleted_work_item": schema.BoolAttribute{
							Optional:    true,
							Computed:    true,
							Default:     pageStaticBoolDefault{value: false},
							Description: "Whether the contribution is shown on deleted work items.",
						},
					},
				},
			},
		},
	}
}

// ── Configure ──────────────────────────────────────────────────────────────────

func (r *pageResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *pageResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_page Create: provider client not configured")
		return
	}

	var model pageResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	processID, processIDParsed := validate.ParseUUIDAttributePtr(&resp.Diagnostics, path.Root("process_id"), model.ProcessID.ValueString())
	if !processIDParsed {
		return
	}

	page, diags := pageFromModel(ctx, model, true)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	witRefName := model.WorkItemTypeID.ValueString()

	createdPage, err := r.client.WorkItemTrackingProcessClient.AddPage(ctx, workitemtrackingprocess.AddPageArgs{
		ProcessId:  processID,
		WitRefName: &witRefName,
		Page:       &page,
	})
	if err != nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("creating page: %s", err))
		return
	}
	if createdPage == nil || createdPage.Id == nil {
		resp.Diagnostics.AddError("Create error", "created page has no ID")
		return
	}

	model.ID = types.StringValue(*createdPage.Id)

	// State comes from the write's own response; the service can serve a stale
	// layout straight after a write, so a read-back is only a polled fallback.
	state, err := r.pageStateAfterWrite(ctx, model, createdPage)
	if err != nil {
		resp.Diagnostics.AddError("Create error (read-back)", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// ── Read ───────────────────────────────────────────────────────────────────────

func (r *pageResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_page Read: provider client not configured")
		return
	}

	var model pageResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, parsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("process_id"), model.ProcessID.ValueString()); !parsed {
		return
	}

	state, err := r.readPage(ctx, model)
	if err != nil {
		if errors.Is(err, errPageNotFound) {
			// The page is gone: deleted outside Terraform.
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// ── Update ─────────────────────────────────────────────────────────────────────

func (r *pageResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_page Update: provider client not configured")
		return
	}

	var plan, currentState pageResourceModel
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
	pageID := plan.ID.ValueString()

	updatePage, diags := pageFromModel(ctx, plan, false)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	updatePage.Id = &pageID

	witRefName := plan.WorkItemTypeID.ValueString()

	updated, err := r.client.WorkItemTrackingProcessClient.UpdatePage(ctx, workitemtrackingprocess.UpdatePageArgs{
		ProcessId:  processID,
		WitRefName: &witRefName,
		Page:       &updatePage,
	})
	if err != nil {
		resp.Diagnostics.AddError("Update error", fmt.Sprintf("updating page: %s", err))
		return
	}

	state, err := r.pageStateAfterWrite(ctx, plan, updated)
	if err != nil {
		resp.Diagnostics.AddError("Update error (read-back)", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// ── Delete ─────────────────────────────────────────────────────────────────────

func (r *pageResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_page Delete: provider client not configured")
		return
	}

	var model pageResourceModel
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
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("deleting page: %s", err))
	}
}

// ── ImportState ────────────────────────────────────────────────────────────────

// ImportState imports by "process_id/work_item_type_id/page_id".
func (r *pageResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.SplitN(req.ID, "/", 3)
	if len(parts) != 3 {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected process_id/work_item_type_id/page_id, got %q", req.ID))
		return
	}
	if _, err := uuid.Parse(parts[0]); err != nil {
		resp.Diagnostics.AddError("Invalid process_id", fmt.Sprintf("process_id must be a UUID: %s", err))
		return
	}

	model := pageResourceModel{
		ProcessID:      types.StringValue(parts[0]),
		WorkItemTypeID: types.StringValue(parts[1]),
		ID:             types.StringValue(parts[2]),
	}

	state, err := r.readPage(ctx, model)
	if err != nil {
		resp.Diagnostics.AddError("Import error", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// findPageByIDFramework walks the layout pages and returns the one matching pageID.
func findPageByIDFramework(layout *workitemtrackingprocess.FormLayout, pageID string) *workitemtrackingprocess.Page {
	if layout == nil || layout.Pages == nil {
		return nil
	}
	for _, page := range *layout.Pages {
		if page.Id != nil && *page.Id == pageID {
			p := page
			return &p
		}
	}
	return nil
}
