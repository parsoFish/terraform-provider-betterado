package taskagent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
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
	_ resource.ResourceWithImportState  = (*TaskGroupResource)(nil)
	_ resource.ResourceWithModifyPlan   = (*TaskGroupResource)(nil)
)

// TaskGroupResource is the terraform-plugin-framework implementation of
// betterado_task_group.
type TaskGroupResource struct {
	client *client.AggregatedClient

	// visibleTimeout and visibleInterval override the wait for a new task group
	// to become visible; tests set them, zero means the defaults.
	visibleTimeout  time.Duration
	visibleInterval time.Duration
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

	Comment                types.String `tfsdk:"comment"`
	DeleteComment          types.String `tfsdk:"delete_comment"`
	DisablePriorVersions   types.Bool   `tfsdk:"disable_prior_versions"`
	CreatedBy              types.String `tfsdk:"created_by"`
	CreatedOn              types.String `tfsdk:"created_on"`
	ModifiedBy             types.String `tfsdk:"modified_by"`
	ModifiedOn             types.String `tfsdk:"modified_on"`
	Deleted                types.Bool   `tfsdk:"deleted"`
	Deprecated             types.Bool   `tfsdk:"deprecated"`
	Disabled               types.Bool   `tfsdk:"disabled"`
	ContentsUploaded       types.Bool   `tfsdk:"contents_uploaded"`
	ContributionIdentifier types.String `tfsdk:"contribution_identifier"`
	ContributionVersion    types.String `tfsdk:"contribution_version"`
	HelpMarkdown           types.String `tfsdk:"help_markdown"`
	HelpURL                types.String `tfsdk:"help_url"`
	HostType               types.String `tfsdk:"host_type"`
	MinimumAgentVersion    types.String `tfsdk:"minimum_agent_version"`
	AgentExecution         types.String `tfsdk:"agent_execution"`
	Execution              types.String `tfsdk:"execution"`
	Demands                types.String `tfsdk:"demands"`
	Groups                 types.String `tfsdk:"groups"`
	DataSourceBindings     types.String `tfsdk:"data_source_bindings"`
	OutputVariables        types.String `tfsdk:"output_variables"`
	Owner                  types.String `tfsdk:"owner"`
	PackageLocation        types.String `tfsdk:"package_location"`
	PackageType            types.String `tfsdk:"package_type"`
	ParentDefinitionID     types.String `tfsdk:"parent_definition_id"`
	PostJobExecution       types.String `tfsdk:"post_job_execution"`
	PreJobExecution        types.String `tfsdk:"pre_job_execution"`
	Preview                types.Bool   `tfsdk:"preview"`
	ReleaseNotes           types.String `tfsdk:"release_notes"`
	Restrictions           types.String `tfsdk:"restrictions"`
	Satisfies              types.List   `tfsdk:"satisfies"`
	ServerOwned            types.Bool   `tfsdk:"server_owned"`
	ShowEnvironmentVars    types.Bool   `tfsdk:"show_environment_variables"`
	SourceDefinitions      types.String `tfsdk:"source_definitions"`
	SourceLocation         types.String `tfsdk:"source_location"`
	Visibility             types.List   `tfsdk:"visibility"`
}

// ── CRUD ──────────────────────────────────────────────────────────────────────

// Create adds the task group and builds state from the service's own response:
// a read issued straight after the write can still show the previous state.
// The create call has no comment parameter, so a configured comment is recorded
// with a follow-up update of the new group.
func (r *TaskGroupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan taskGroupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := plan.ProjectID.ValueString()
	createParam, diags := expandTaskGroupFrameworkCreate(ctx, &plan)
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
	if created == nil || created.Id == nil {
		resp.Diagnostics.AddError("Error creating task group", "the service returned no task group")
		return
	}

	model := plan
	resp.Diagnostics.Append(flattenTaskGroupResource(ctx, &model, created)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// State is saved before the comment update: if that fails the group exists
	// and is tainted rather than orphaned.
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
	if resp.Diagnostics.HasError() || !taskGroupHasComment(plan.Comment) {
		return
	}

	// The create call has no comment, and the plan may leave version, input and
	// runs_on unknown: the follow-up update is built from the group as created.
	followUp := model
	followUp.Comment = plan.Comment
	updateParam, diags := expandTaskGroupFrameworkUpdate(ctx, &followUp)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	updated, err := r.putNewTaskGroup(ctx, projectID, *created.Id, updateParam, created.Revision)
	if err != nil {
		resp.Diagnostics.AddError("Error recording the task group comment", err.Error())
		return
	}
	resp.Diagnostics.Append(flattenTaskGroupResource(ctx, &model, updated)...)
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

// Update writes the task group and builds state from the service's response.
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

	tgID, err := uuid.Parse(stateModel.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid task group ID", err.Error())
		return
	}
	projectID := plan.ProjectID.ValueString()

	// delete_comment and disable_prior_versions are only ever sent with a delete
	// or a publish: changing them alone must not write a new revision.
	publish := taskGroupPublishWanted(plan.Preview, stateModel.Preview)
	if taskGroupContentUnchanged(&plan, &stateModel) {
		stateModel.DeleteComment = plan.DeleteComment
		stateModel.DisablePriorVersions = plan.DisablePriorVersions
		if publish {
			r.publishIntoState(ctx, projectID, tgID, &stateModel, resp)
			return
		}
		resp.Diagnostics.Append(resp.State.Set(ctx, &stateModel)...)
		return
	}
	if publish {
		resp.Diagnostics.AddAttributeError(path.Root("preview"), "Publish and change in one apply",
			"A preview task group is published as it stands: apply the change to the task group first, then set preview to false.")
		return
	}

	// version, input and runs_on are Optional and Computed: when the
	// configuration omits them the plan may leave them unknown, and an update
	// that left them out would drop them from the group.
	if plan.Version.IsUnknown() {
		plan.Version = stateModel.Version
	}
	if plan.Input.IsUnknown() {
		plan.Input = stateModel.Input
	}
	if plan.RunsOn.IsUnknown() {
		plan.RunsOn = stateModel.RunsOn
	}

	updateParam, diags := expandTaskGroupFrameworkUpdate(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	var revision *int
	if !stateModel.Revision.IsNull() && !stateModel.Revision.IsUnknown() {
		rev := int(stateModel.Revision.ValueInt64())
		revision = &rev
	}

	updated, err := r.putTaskGroup(projectID, tgID, updateParam, revision)
	if err != nil {
		resp.Diagnostics.AddError("Error updating task group", err.Error())
		return
	}

	plan.ID = stateModel.ID
	resp.Diagnostics.Append(flattenTaskGroupResource(ctx, &plan, updated)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// putTaskGroup updates a task group at the given revision and returns the
// service's response. A stale revision (HTTP 400 naming the revision) is
// retried once against the revision the service holds now.
func (r *TaskGroupResource) putTaskGroup(projectID string, tgID uuid.UUID, param *taskagent.TaskGroupUpdateParameter, revision *int) (*taskagent.TaskGroup, error) {
	param.Id = &tgID
	param.Revision = revision
	put := func() (*taskagent.TaskGroup, error) {
		return r.client.TaskAgentClient.UpdateTaskGroup(r.client.Ctx, taskagent.UpdateTaskGroupArgs{
			TaskGroup:   param,
			Project:     &projectID,
			TaskGroupId: &tgID,
		})
	}

	updated, err := put()
	if err != nil && utils.ResponseWasStatusCode(err, 400) && strings.Contains(err.Error(), "revision") {
		fresh, rerr := r.client.TaskAgentClient.GetTaskGroups(r.client.Ctx, taskagent.GetTaskGroupsArgs{
			Project:     &projectID,
			TaskGroupId: &tgID,
		})
		if rerr == nil && fresh != nil && len(*fresh) > 0 {
			param.Revision = (*fresh)[0].Revision
			updated, err = put()
		}
	}
	if err != nil {
		return nil, err
	}
	if updated == nil {
		return nil, fmt.Errorf("the service returned no task group")
	}
	return updated, nil
}

// Bounds for waiting until a task group that was just created can be updated.
const (
	taskGroupVisibleTimeout  = 60 * time.Second
	taskGroupVisibleInterval = 2 * time.Second
)

// putNewTaskGroup updates a task group created moments ago. The service is
// eventually consistent: for a short while the update answers "not found" for
// a group it just created, so a 404 is retried until the group is visible, the
// timeout passes or the context ends.
func (r *TaskGroupResource) putNewTaskGroup(ctx context.Context, projectID string, tgID uuid.UUID, param *taskagent.TaskGroupUpdateParameter, revision *int) (*taskagent.TaskGroup, error) {
	timeout, interval := taskGroupVisibleTimeout, taskGroupVisibleInterval
	if r.visibleTimeout > 0 {
		timeout, interval = r.visibleTimeout, r.visibleInterval
	}
	deadline := time.Now().Add(timeout)
	for {
		updated, err := r.putTaskGroup(projectID, tgID, param, revision)
		if err == nil || !utils.ResponseWasNotFound(err) {
			return updated, err
		}
		if !time.Now().Before(deadline) {
			return nil, fmt.Errorf("task group %s was still not visible after %s: %w", tgID, timeout, err)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(interval):
		}
	}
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

	args := taskagent.DeleteTaskGroupArgs{
		Project:     &projectID,
		TaskGroupId: &tgID,
	}
	if taskGroupHasComment(model.DeleteComment) {
		args.Comment = converter.String(model.DeleteComment.ValueString())
	}
	if err = r.client.TaskAgentClient.DeleteTaskGroup(r.client.Ctx, args); err != nil {
		resp.Diagnostics.AddError("Error deleting task group", err.Error())
	}
}

// ImportState imports a task group by "<project id or name>/<task group id>".
func (r *TaskGroupResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := splitImportID(req.ID)
	if len(parts) != 2 || parts[0] == "" {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected <project id or name>/<task group id>, got %q", req.ID))
		return
	}
	tgID, err := uuid.Parse(parts[1])
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("The task group id %q is not a UUID: %s", parts[1], err))
		return
	}

	projectID := parts[0]
	if _, perr := uuid.Parse(projectID); perr != nil {
		project, gerr := r.client.CoreClient.GetProject(r.client.Ctx, core.GetProjectArgs{ProjectId: &projectID})
		if gerr != nil {
			resp.Diagnostics.AddError("Error resolving the project", gerr.Error())
			return
		}
		if project == nil || project.Id == nil {
			resp.Diagnostics.AddError("Error resolving the project", fmt.Sprintf("project %q was not found", projectID))
			return
		}
		projectID = project.Id.String()
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), tgID.String())...)
}

// ModifyPlan keeps a task group whose configuration did not change out of the
// plan. Terraform proposes a null for an unset Optional+Computed nested list
// (version, input), and the framework then marks every unset computed
// attribute unknown, so a configuration that leaves version out would show an
// update on every plan. When nothing but delete_comment and disable_prior_versions
// differs from the state, the plan is the state with their new values.
func (r *TaskGroupResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var plan, state taskGroupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if req.State.Raw.IsNull() {
		taskGroupRejectPreviewOn(&plan, nil, resp)
		return
	}
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	taskGroupRejectPreviewOn(&plan, &state, resp)
	if resp.Diagnostics.HasError() || !taskGroupContentUnchanged(&plan, &state) || taskGroupPublishWanted(plan.Preview, state.Preview) {
		return
	}
	state.DeleteComment = plan.DeleteComment
	state.DisablePriorVersions = plan.DisablePriorVersions
	resp.Diagnostics.Append(resp.Plan.Set(ctx, &state)...)
}

// taskGroupHasComment reports whether an optional comment carries text.
func taskGroupHasComment(v types.String) bool {
	return !v.IsNull() && !v.IsUnknown() && v.ValueString() != ""
}

// taskGroupContentUnchanged reports whether the plan leaves everything that is
// written to the service as the state has it. Unknown planned values (computed
// attributes the framework could not carry over) count as unchanged.
func taskGroupContentUnchanged(plan, state *taskGroupModel) bool {
	same := func(p, s attr.Value) bool {
		pv, perr := p.ToTerraformValue(context.Background())
		sv, serr := s.ToTerraformValue(context.Background())
		return perr == nil && serr == nil && taskGroupEqualIgnoringUnknown(pv, sv)
	}
	return same(plan.ProjectID, state.ProjectID) &&
		same(plan.Name, state.Name) &&
		same(plan.FriendlyName, state.FriendlyName) &&
		same(plan.Description, state.Description) &&
		same(plan.Category, state.Category) &&
		same(plan.Author, state.Author) &&
		same(plan.IconURL, state.IconURL) &&
		same(plan.InstanceNameFormat, state.InstanceNameFormat) &&
		same(plan.RunsOn, state.RunsOn) &&
		same(plan.Version, state.Version) &&
		same(plan.Input, state.Input) &&
		same(plan.Task, state.Task) &&
		same(plan.Comment, state.Comment) &&
		same(plan.ParentDefinitionID, state.ParentDefinitionID)
}

// taskGroupEqualIgnoringUnknown compares a planned value with the stored one,
// skipping every part of the plan that is still unknown.
func taskGroupEqualIgnoringUnknown(planned, stored tftypes.Value) bool {
	if !planned.IsKnown() {
		return true
	}
	if planned.IsNull() || stored.IsNull() || !stored.IsKnown() {
		return planned.IsNull() == stored.IsNull() && stored.IsKnown()
	}
	switch {
	case planned.Type().Is(tftypes.Object{}):
		var p, s map[string]tftypes.Value
		if planned.As(&p) != nil || stored.As(&s) != nil || len(p) != len(s) {
			return false
		}
		for k, pv := range p {
			if sv, ok := s[k]; !ok || !taskGroupEqualIgnoringUnknown(pv, sv) {
				return false
			}
		}
		return true
	case planned.Type().Is(tftypes.Map{}):
		var p, s map[string]tftypes.Value
		if planned.As(&p) != nil || stored.As(&s) != nil || len(p) != len(s) {
			return false
		}
		for k, pv := range p {
			if sv, ok := s[k]; !ok || !taskGroupEqualIgnoringUnknown(pv, sv) {
				return false
			}
		}
		return true
	case planned.Type().Is(tftypes.List{}):
		var p, s []tftypes.Value
		if planned.As(&p) != nil || stored.As(&s) != nil || len(p) != len(s) {
			return false
		}
		for i := range p {
			if !taskGroupEqualIgnoringUnknown(p[i], s[i]) {
				return false
			}
		}
		return true
	default:
		return planned.Equal(stored)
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
	diags.Append(flattenTaskGroupResource(ctx, model, &tg)...)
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
