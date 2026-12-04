package workitemtracking

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// uuidRegexp matches a canonical UUID (8-4-4-4-12 hex digits).
var uuidRegexp = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// nonWhitespaceRegexp matches any string containing at least one non-whitespace character.
var nonWhitespaceRegexp = regexp.MustCompile(`\S`)

const (
	customFieldsPrefix = "Custom."
)

// Compile-time interface checks.
var (
	_ resource.Resource                     = (*WorkItemResource)(nil)
	_ resource.ResourceWithConfigure        = (*WorkItemResource)(nil)
	_ resource.ResourceWithImportState      = (*WorkItemResource)(nil)
	_ resource.ResourceWithConfigValidators = (*WorkItemResource)(nil)
)

// WorkItemResource is the terraform-plugin-framework implementation of betterado_workitem.
type WorkItemResource struct {
	client *client.AggregatedClient
}

// NewWorkItemResource returns a new resource.Resource for betterado_workitem.
func NewWorkItemResource() resource.Resource {
	return &WorkItemResource{}
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (r *WorkItemResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_workitem"
}

// ── planmodifier helpers ──────────────────────────────────────────────────────

// workItemStringRequiresReplace is a String plan modifier that forces replacement
// when the attribute value changes (equivalent to SDKv2 ForceNew).
type workItemStringRequiresReplace struct{}

func workItemRequiresReplace() planmodifier.String { return workItemStringRequiresReplace{} }

func (m workItemStringRequiresReplace) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m workItemStringRequiresReplace) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m workItemStringRequiresReplace) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

// workItemStringUseStateForUnknown copies the prior state value when the plan
// value is unknown (prevents perpetual diffs for computed-only attributes).
type workItemStringUseStateForUnknown struct{}

func workItemUseStateForUnknown() planmodifier.String { return workItemStringUseStateForUnknown{} }

func (m workItemStringUseStateForUnknown) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m workItemStringUseStateForUnknown) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m workItemStringUseStateForUnknown) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// ConfigValidators returns resource-level config validators.
// Uses resourcevalidator.Conflicting from terraform-plugin-framework-validators
// to enforce that custom_fields and additional_fields_json are mutually exclusive.
func (r *WorkItemResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.Conflicting(
			path.MatchRoot("custom_fields"),
			path.MatchRoot("additional_fields_json"),
		),
	}
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (r *WorkItemResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = workItemSchema()
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (r *WorkItemResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	r.client = agg
}

// ── helpers ───────────────────────────────────────────────────────────────────

func workItemBoolPtr(v types.Bool) *bool {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	return converter.Bool(v.ValueBool())
}

// workItemGet reads a work item with its fields and relations.
func workItemGet(clients *client.AggregatedClient, project string, id int) (*workitemtracking.WorkItem, error) {
	return clients.WorkItemTrackingClient.GetWorkItem(clients.Ctx, workitemtracking.GetWorkItemArgs{
		Project: converter.String(project),
		Id:      &id,
		Expand:  converter.ToPtr(workitemtracking.WorkItemExpandValues.All),
	})
}

// ── Create ────────────────────────────────────────────────────────────────────

func (r *WorkItemResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan workItemModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	orgURL, err := workItemOrgURL(r.client.OrganizationURL)
	if err != nil {
		resp.Diagnostics.AddError("Error creating work item", err.Error())
		return
	}
	project := plan.ProjectID.ValueString()

	var ops []webapi.JsonPatchOperation
	ops = fwExpandSystemFields(plan, ops, nil)
	ops = fwExpandCustomFields(plan, ops)
	if ops, err = fwExpandAdditionalFieldsCreate(plan, ops); err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("additional_fields_json"), "Invalid additional_fields_json", err.Error())
		return
	}
	ops = fwExpandTags(plan, ops, webapi.OperationValues.Add)

	links := &workItemRelationPatch{}
	workItemPlanParentLinks(links, orgURL, &plan, nil, nil)
	workItemPlanRelations(links, orgURL, plan.Relation, workItemNullModel().Relation, nil)
	if err := workItemPlanAttachments(r.client.Ctx, r.client, links, project, plan.Attachment, workItemNullModel().Attachment, nil); err != nil {
		resp.Diagnostics.AddError("Error attaching files to the work item", err.Error())
		return
	}
	ops = append(ops, links.operations()...)

	workItem, err := r.client.WorkItemTrackingClient.CreateWorkItem(r.client.Ctx, workitemtracking.CreateWorkItemArgs{
		Project:               converter.String(project),
		Type:                  converter.String(plan.Type.ValueString()),
		Document:              &ops,
		BypassRules:           workItemBoolPtr(plan.BypassRules),
		SuppressNotifications: workItemBoolPtr(plan.SuppressNotifications),
		Expand:                converter.ToPtr(workitemtracking.WorkItemExpandValues.All),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating work item", err.Error())
		return
	}
	if workItem == nil || workItem.Id == nil {
		resp.Diagnostics.AddError("Error creating work item", "the service returned no work item")
		return
	}

	// State comes from the write's own response: a read issued straight after a write
	// can still return the previous revision.
	plan.ID = types.StringValue(strconv.Itoa(*workItem.Id))
	resp.Diagnostics.Append(workItemApply(ctx, &plan, workItem)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// ── Read ──────────────────────────────────────────────────────────────────────

func (r *WorkItemResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state workItemModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid work item ID", err.Error())
		return
	}
	workItem, err := workItemGet(r.client, state.ProjectID.ValueString(), id)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading work item", err.Error())
		return
	}
	resp.Diagnostics.Append(workItemApply(ctx, &state, workItem)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// ── Update ────────────────────────────────────────────────────────────────────

func (r *WorkItemResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state workItemModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid work item ID", err.Error())
		return
	}
	orgURL, err := workItemOrgURL(r.client.OrganizationURL)
	if err != nil {
		resp.Diagnostics.AddError("Error updating work item", err.Error())
		return
	}
	project := plan.ProjectID.ValueString()

	// The work item as it is now: link removals address a link by its index, and an
	// additional field is replaced or added depending on whether it exists.
	current, err := workItemGet(r.client, project, id)
	if err != nil {
		resp.Diagnostics.AddError("Error fetching work item during update", err.Error())
		return
	}
	var currentFields map[string]interface{}
	if current != nil && current.Fields != nil {
		currentFields = *current.Fields
	}
	var currentRelations []workitemtracking.WorkItemRelation
	if current != nil && current.Relations != nil {
		currentRelations = *current.Relations
	}

	var ops []webapi.JsonPatchOperation
	ops = fwExpandSystemFields(plan, ops, &state)
	ops = fwExpandCustomFields(plan, ops)
	if ops, err = fwExpandAdditionalFieldsUpdate(plan, state, currentFields, ops); err != nil {
		resp.Diagnostics.AddError("Error updating work item", err.Error())
		return
	}
	ops = fwExpandTags(plan, ops, webapi.OperationValues.Replace)

	links := &workItemRelationPatch{}
	workItemPlanParentLinks(links, orgURL, &plan, &state, currentRelations)
	workItemPlanRelations(links, orgURL, plan.Relation, state.Relation, currentRelations)
	if err := workItemPlanAttachments(r.client.Ctx, r.client, links, project, plan.Attachment, state.Attachment, currentRelations); err != nil {
		resp.Diagnostics.AddError("Error attaching files to the work item", err.Error())
		return
	}
	ops = append(ops, links.operations()...)

	workItem, err := r.client.WorkItemTrackingClient.UpdateWorkItem(r.client.Ctx, workitemtracking.UpdateWorkItemArgs{
		Id:                    &id,
		Project:               &project,
		Document:              &ops,
		BypassRules:           workItemBoolPtr(plan.BypassRules),
		SuppressNotifications: workItemBoolPtr(plan.SuppressNotifications),
		Expand:                converter.ToPtr(workitemtracking.WorkItemExpandValues.All),
	})
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating work item",
			fmt.Sprintf("Project ID: %s, Work Item: %d, Error: %v", project, id, err),
		)
		return
	}

	plan.ID = state.ID
	resp.Diagnostics.Append(workItemApply(ctx, &plan, workItem)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// ── Delete ────────────────────────────────────────────────────────────────────

func (r *WorkItemResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state workItemModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid work item ID", err.Error())
		return
	}

	project := state.ProjectID.ValueString()
	destroy := !state.DestroyOnDelete.IsNull() && !state.DestroyOnDelete.IsUnknown() && state.DestroyOnDelete.ValueBool()

	// The service answers a delete with destroy=true with an empty body the client cannot
	// parse, so a permanent delete is the soft delete followed by destroying the recycle
	// bin entry.
	_, err = r.client.WorkItemTrackingClient.DeleteWorkItem(r.client.Ctx, workitemtracking.DeleteWorkItemArgs{
		Id:      &id,
		Project: converter.String(project),
	})
	if err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Error deleting work item", err.Error())
		return
	}
	if !destroy {
		return
	}
	err = r.client.WorkItemTrackingClient.DestroyWorkItem(r.client.Ctx, workitemtracking.DestroyWorkItemArgs{
		Id:      &id,
		Project: converter.String(project),
	})
	if err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Error permanently deleting work item", err.Error())
	}
}

// ── ImportState ───────────────────────────────────────────────────────────────

func (r *WorkItemResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// Import ID format: <project_id>/<work_item_id>
	parts := strings.SplitN(req.ID, "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		resp.Diagnostics.AddError(
			"Invalid import ID",
			fmt.Sprintf("Expected format <project_id>/<work_item_id>, got: %q", req.ID),
		)
		return
	}
	id, err := strconv.Atoi(parts[1])
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("work item id %q is not a number", parts[1]))
		return
	}

	state := workItemNullModel()
	state.ProjectID = types.StringValue(parts[0])
	state.ID = types.StringValue(parts[1])
	state.DestroyOnDelete = types.BoolValue(false)
	// Zero out optional collections so the read can populate them cleanly.
	state.CustomFields = types.MapValueMust(types.StringType, map[string]attr.Value{})
	state.Tags = types.SetValueMust(types.StringType, []attr.Value{})

	workItem, err := workItemGet(r.client, parts[0], id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading work item", err.Error())
		return
	}
	resp.Diagnostics.Append(workItemApply(ctx, &state, workItem)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
