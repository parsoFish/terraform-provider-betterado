package taskagent

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// ── Static default helpers ────────────────────────────────────────────────────

// staticStringDefault implements defaults.String for a constant value.
type staticStringDefault struct{ value string }

func defaultString(v string) defaults.String { return staticStringDefault{v} }
func (d staticStringDefault) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %q", d.value)
}

func (d staticStringDefault) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("defaults to `%q`", d.value)
}

func (d staticStringDefault) DefaultString(_ context.Context, _ defaults.StringRequest, resp *defaults.StringResponse) {
	resp.PlanValue = types.StringValue(d.value)
}

// staticBoolDefault implements defaults.Bool for a constant value.
type staticBoolDefault struct{ value bool }

func defaultBool(v bool) defaults.Bool { return staticBoolDefault{v} }
func (d staticBoolDefault) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %v", d.value)
}

func (d staticBoolDefault) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("defaults to `%v`", d.value)
}

func (d staticBoolDefault) DefaultBool(_ context.Context, _ defaults.BoolRequest, resp *defaults.BoolResponse) {
	resp.PlanValue = types.BoolValue(d.value)
}

// staticInt64Default implements defaults.Int64 for a constant value.
type staticInt64Default struct{ value int64 }

func defaultInt64(v int64) defaults.Int64 { return staticInt64Default{v} }
func (d staticInt64Default) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %d", d.value)
}

func (d staticInt64Default) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("defaults to `%d`", d.value)
}

func (d staticInt64Default) DefaultInt64(_ context.Context, _ defaults.Int64Request, resp *defaults.Int64Response) {
	resp.PlanValue = types.Int64Value(d.value)
}

// ── Plan modifier helpers ─────────────────────────────────────────────────────

// requiresReplaceModifier is a plan modifier that marks the resource for
// replacement when the attribute value changes.
type requiresReplaceModifier struct{}

func requiresReplace() planmodifier.String { return requiresReplaceModifier{} }
func (m requiresReplaceModifier) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m requiresReplaceModifier) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m requiresReplaceModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

// useStateForUnknownModifier copies the prior state value when the plan value
// is unknown (prevents perpetual diffs for computed-only attributes).
type useStateForUnknownModifier struct{}

func useStateForUnknown() planmodifier.String { return useStateForUnknownModifier{} }
func (m useStateForUnknownModifier) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m useStateForUnknownModifier) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m useStateForUnknownModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// ── Resource struct ───────────────────────────────────────────────────────────

// Compile-time interface checks.
var (
	_ resource.Resource                 = (*TaskGroupResource)(nil)
	_ resource.ResourceWithConfigure    = (*TaskGroupResource)(nil)
	_ resource.ResourceWithUpgradeState = (*TaskGroupResource)(nil)
)

// TaskGroupResource is the terraform-plugin-framework implementation of
// betterado_task_group.
type TaskGroupResource struct {
	client *client.AggregatedClient
}

// NewTaskGroupResource returns a new resource.Resource for betterado_task_group.
func NewTaskGroupResource() resource.Resource {
	return &TaskGroupResource{}
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (r *TaskGroupResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_task_group"
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (r *TaskGroupResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ── State model ───────────────────────────────────────────────────────────────

// taskGroupModel is the Terraform state model for betterado_task_group.
type taskGroupModel struct {
	ID                 types.String `tfsdk:"id"`
	ProjectID          types.String `tfsdk:"project_id"`
	Name               types.String `tfsdk:"name"`
	FriendlyName       types.String `tfsdk:"friendly_name"`
	Description        types.String `tfsdk:"description"`
	Category           types.String `tfsdk:"category"`
	Author             types.String `tfsdk:"author"`
	IconURL            types.String `tfsdk:"icon_url"`
	InstanceNameFormat types.String `tfsdk:"instance_name_format"`
	RunsOn             types.List   `tfsdk:"runs_on"`
	Revision           types.Int64  `tfsdk:"revision"`
	DefinitionType     types.String `tfsdk:"definition_type"`
	Version            types.List   `tfsdk:"version"`
	Input              types.List   `tfsdk:"input"`
	Task               types.List   `tfsdk:"task"`
}

// ── CRUD ──────────────────────────────────────────────────────────────────────

func (r *TaskGroupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model taskGroupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	createParam, diags := expandTaskGroupFrameworkCreate(ctx, &model)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.client.TaskAgentClient.AddTaskGroup(r.client.Ctx, taskagent.AddTaskGroupArgs{
		TaskGroup: createParam,
		Project:   &projectID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating task group", err.Error())
		return
	}

	tgIDStr := created.Id.String()
	model.ID = types.StringValue(tgIDStr)

	readDiags := r.readIntoModel(ctx, &model, projectID, tgIDStr)
	resp.Diagnostics.Append(readDiags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *TaskGroupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model taskGroupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tgIDStr := model.ID.ValueString()
	projectID := model.ProjectID.ValueString()

	readDiags := r.readIntoModel(ctx, &model, projectID, tgIDStr)
	resp.Diagnostics.Append(readDiags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// If readIntoModel cleared ID it means resource was removed.
	if model.ID.IsNull() || model.ID.ValueString() == "" {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *TaskGroupResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan taskGroupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var stateModel taskGroupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &stateModel)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tgIDStr := stateModel.ID.ValueString()
	tgID, err := uuid.Parse(tgIDStr)
	if err != nil {
		resp.Diagnostics.AddError("Invalid task group ID", err.Error())
		return
	}
	projectID := plan.ProjectID.ValueString()

	updateParam, diags := expandTaskGroupFrameworkUpdate(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	updateParam.Id = &tgID
	if !stateModel.Revision.IsNull() && !stateModel.Revision.IsUnknown() {
		rev := int(stateModel.Revision.ValueInt64())
		updateParam.Revision = &rev
	}

	_, err = r.client.TaskAgentClient.UpdateTaskGroup(r.client.Ctx, taskagent.UpdateTaskGroupArgs{
		TaskGroup:   updateParam,
		Project:     &projectID,
		TaskGroupId: &tgID,
	})
	if err != nil {
		// On stale-revision (HTTP 400 with "revision" in error) try once more.
		if utils.ResponseWasStatusCode(err, 400) && strings.Contains(err.Error(), "revision") {
			freshGroups, rerr := r.client.TaskAgentClient.GetTaskGroups(r.client.Ctx, taskagent.GetTaskGroupsArgs{
				Project:     &projectID,
				TaskGroupId: &tgID,
			})
			if rerr == nil && freshGroups != nil && len(*freshGroups) > 0 {
				updateParam.Revision = (*freshGroups)[0].Revision
				_, err = r.client.TaskAgentClient.UpdateTaskGroup(r.client.Ctx, taskagent.UpdateTaskGroupArgs{
					TaskGroup:   updateParam,
					Project:     &projectID,
					TaskGroupId: &tgID,
				})
			}
		}
		if err != nil {
			resp.Diagnostics.AddError("Error updating task group", err.Error())
			return
		}
	}

	plan.ID = stateModel.ID
	readDiags := r.readIntoModel(ctx, &plan, projectID, tgIDStr)
	resp.Diagnostics.Append(readDiags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *TaskGroupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model taskGroupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tgID, err := uuid.Parse(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid task group ID", err.Error())
		return
	}
	projectID := model.ProjectID.ValueString()

	err = r.client.TaskAgentClient.DeleteTaskGroup(r.client.Ctx, taskagent.DeleteTaskGroupArgs{
		Project:     &projectID,
		TaskGroupId: &tgID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error deleting task group", err.Error())
	}
}

// ── Internal read helper ──────────────────────────────────────────────────────

// readIntoModel fetches the task group by ID and populates model. If resource
// is gone (404/empty), model.ID is set to null so callers can remove from state.
func (r *TaskGroupResource) readIntoModel(ctx context.Context, model *taskGroupModel, projectID, tgIDStr string) diag.Diagnostics {
	var diags diag.Diagnostics

	tgID, err := uuid.Parse(tgIDStr)
	if err != nil {
		diags.AddError("Invalid task group ID", err.Error())
		return diags
	}

	taskGroups, err := r.client.TaskAgentClient.GetTaskGroups(r.client.Ctx, taskagent.GetTaskGroupsArgs{
		Project:     &projectID,
		TaskGroupId: &tgID,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			model.ID = types.StringNull()
			return diags
		}
		diags.AddError("Error reading task group", err.Error())
		return diags
	}
	if taskGroups == nil || len(*taskGroups) == 0 {
		model.ID = types.StringNull()
		return diags
	}

	tg := (*taskGroups)[0]
	diags.Append(flattenTaskGroupFramework(ctx, model, &tg)...)
	return diags
}

// ── State upgraders ───────────────────────────────────────────────────────────

// UpgradeState implements resource.ResourceWithUpgradeState.
// Version 0 → 1: renames task.environment map to task.env (see state_upgrade_v0.go).
func (r *TaskGroupResource) UpgradeState(_ context.Context) map[int64]resource.StateUpgrader {
	return map[int64]resource.StateUpgrader{
		0: taskGroupStateUpgraderV0(),
	}
}
