package approvalsandchecks

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

var (
	_ resource.Resource                = (*TaskCheckResource)(nil)
	_ resource.ResourceWithConfigure   = (*TaskCheckResource)(nil)
	_ resource.ResourceWithImportState = (*TaskCheckResource)(nil)
)

// TaskCheckResource manages a task check whose definition is chosen by the caller:
// betterado_check_task.
type TaskCheckResource struct {
	client *client.AggregatedClient
}

// NewTaskCheckResource returns the betterado_check_task resource.
func NewTaskCheckResource() resource.Resource {
	return &TaskCheckResource{}
}

type taskCheckModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	TargetResourceID    types.String `tfsdk:"target_resource_id"`
	TargetResourceType  types.String `tfsdk:"target_resource_type"`
	DisplayName         types.String `tfsdk:"display_name"`
	DefinitionID        types.String `tfsdk:"definition_id"`
	DefinitionName      types.String `tfsdk:"definition_name"`
	DefinitionVersion   types.String `tfsdk:"definition_version"`
	Inputs              types.Map    `tfsdk:"inputs"`
	LinkedVariableGroup types.String `tfsdk:"linked_variable_group"`
	RetryInterval       types.Int64  `tfsdk:"retry_interval"`
	Timeout             types.Int64  `tfsdk:"timeout"`
	Version             types.Int64  `tfsdk:"version"`
}

func (r *TaskCheckResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_check_task"
}

func (r *TaskCheckResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data", fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	r.client = agg
}

func (r *TaskCheckResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	resp.Schema = schema.Schema{
		Description: "Manages a task check on a pipeline resource (service connection, variable group, environment, " +
			"agent queue, secure file, repository): a check that runs the server task named by `definition_id`, " +
			"`definition_name` and `definition_version` with the given `inputs`. A task definition that has its own " +
			"resource (Invoke Azure Function, Invoke REST API, Query Azure Monitor alerts, Evaluate artifact, branch control, " +
			"business hours) is refused: use that resource, which keeps the inputs the service returns in clear text, " +
			"such as a function key, out of plans and state.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The id of the check configuration.",
				PlanModifiers: []planmodifier.String{checkUseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The id of the project that holds the resource.",
				PlanModifiers: []planmodifier.String{checkRequiresReplace()},
			},
			"target_resource_id": schema.StringAttribute{
				Required:      true,
				Description:   "The id of the resource the check is configured on.",
				PlanModifiers: []planmodifier.String{checkRequiresReplace()},
				Validators:    nonEmpty,
			},
			"target_resource_type": schema.StringAttribute{
				Required:      true,
				Description:   "The type of the resource the check is configured on, for example `endpoint`, `environment`, `variablegroup`, `queue`, `securefile` or `repository`.",
				PlanModifiers: []planmodifier.String{checkRequiresReplace()},
				Validators:    nonEmpty,
			},
			"display_name": schema.StringAttribute{
				Required:    true,
				Description: "The name shown for the check.",
				Validators:  nonEmpty,
			},
			"definition_id": schema.StringAttribute{
				Required:    true,
				Description: "The id of the task definition the check runs.",
				Validators:  nonEmpty,
			},
			"definition_name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the task definition the check runs.",
				Validators:  nonEmpty,
			},
			"definition_version": schema.StringAttribute{
				Required:    true,
				Description: "The version of the task definition, as `major.minor.patch`.",
				Validators:  nonEmpty,
			},
			"inputs": schema.MapAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "The task inputs, keyed by input name. The service stores every input as a string.",
			},
			"linked_variable_group": schema.StringAttribute{
				Optional:    true,
				Description: "The name of a variable group whose variables the check can use.",
			},
			"retry_interval": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Default:     staticCheckInt64(0),
				Description: "The minutes between evaluations while the check has not passed. Defaults to `0`.",
				Validators:  []validator.Int64{int64validator.AtLeast(0)},
			},
			"timeout": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Default:     staticCheckInt64(taskCheckDefaultTimeoutMinutes),
				Description: "The minutes after which the check fails when it has not passed. Defaults to `1440`.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"version": schema.Int64Attribute{
				Computed:      true,
				Description:   "The version of the check configuration; the service increments it on every write.",
				PlanModifiers: []planmodifier.Int64{checkVersionPlanModifierFn()},
			},
		},
	}
}

func (r *TaskCheckResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan taskCheckModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.write(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *TaskCheckResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state taskCheckModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID
	plan.Version = state.Version
	resp.Diagnostics.Append(r.write(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *TaskCheckResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state taskCheckModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid check ID", err.Error())
		return
	}
	check, notFound, err := taskCheckRead(ctx, r.client.PipelinesChecksClientExtras, state.ProjectID.ValueString(), id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading task check", err.Error())
		return
	}
	if notFound {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(flattenTaskCheck(ctx, &state, check)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *TaskCheckResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state taskCheckModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid check ID", err.Error())
		return
	}
	if err := taskCheckDelete(ctx, r.client.PipelinesChecksClientExtras, state.ProjectID.ValueString(), id); err != nil {
		resp.Diagnostics.AddError("Error deleting task check", err.Error())
	}
}

func (r *TaskCheckResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importCheckState(ctx, req, resp)
}

// write creates or updates the check from the plan and rewrites the plan with the state the
// service answered with.
func (r *TaskCheckResource) write(ctx context.Context, plan *taskCheckModel) diag.Diagnostics {
	var diags diag.Diagnostics
	if refused := taskCheckTypedDiagnostics(plan.DefinitionID.ValueString(), "resource", "Task definition has a typed resource"); refused.HasError() {
		return refused
	}
	check, err := expandTaskCheck(ctx, plan)
	if err != nil {
		diags.AddError("Invalid task check configuration", err.Error())
		return diags
	}
	written, err := taskCheckWrite(ctx, r.client.PipelinesChecksClientExtras, plan.ProjectID.ValueString(), check, taskCheckDefaultPoller())
	if err != nil {
		diags.AddError("Error writing task check", err.Error())
		return diags
	}
	diags.Append(flattenTaskCheck(ctx, plan, written)...)
	return diags
}

func expandTaskCheck(ctx context.Context, m *taskCheckModel) (*pipelineschecksextras.CheckConfiguration, error) {
	inputs := map[string]string{}
	if !m.Inputs.IsNull() && !m.Inputs.IsUnknown() {
		if d := m.Inputs.ElementsAs(ctx, &inputs, false); d.HasError() {
			return nil, fmt.Errorf("reading inputs: %s", d.Errors()[0].Detail())
		}
	}
	env := taskCheckEnvelope{
		ID:                 m.ID.ValueString(),
		TargetResourceID:   m.TargetResourceID.ValueString(),
		TargetResourceType: m.TargetResourceType.ValueString(),
		Timeout:            m.Timeout.ValueInt64(),
		Version:            m.Version.ValueInt64(),
	}
	return taskCheckBuildConfiguration(env, taskCheckSettings{
		DisplayName: m.DisplayName.ValueString(),
		Definition: taskCheckDefinitionRef{
			ID: m.DefinitionID.ValueString(), Name: m.DefinitionName.ValueString(), Version: m.DefinitionVersion.ValueString(),
		},
		Inputs:              inputs,
		RetryInterval:       taskCheckRetryPtr(m.RetryInterval),
		LinkedVariableGroup: taskCheckPtrString(m.LinkedVariableGroup),
	})
}

func flattenTaskCheck(ctx context.Context, m *taskCheckModel, check *pipelineschecksextras.CheckConfiguration) diag.Diagnostics {
	var diags diag.Diagnostics
	env := taskCheckEnvelope{}
	if err := taskCheckApplyEnvelope(&env, check); err != nil {
		diags.AddError("Error reading task check", err.Error())
		return diags
	}
	settings, err := taskCheckDecodeSettings(check)
	if err != nil {
		diags.AddError("Error reading task check", err.Error())
		return diags
	}
	// Every path that puts a check into the state or the result of a data source passes here: a check
	// of a definition with a typed type is refused before anything is copied out of it.
	if refused := taskCheckTypedDiagnostics(settings.Definition.ID, "resource and data source", "Task definition has a typed type"); refused.HasError() {
		diags.Append(refused...)
		return diags
	}
	m.ID = types.StringValue(env.ID)
	m.TargetResourceID = types.StringValue(env.TargetResourceID)
	m.TargetResourceType = types.StringValue(env.TargetResourceType)
	m.Timeout = types.Int64Value(env.Timeout)
	m.Version = types.Int64Value(env.Version)
	m.DisplayName = types.StringValue(settings.DisplayName)
	m.DefinitionID = types.StringValue(settings.Definition.ID)
	m.DefinitionName = types.StringValue(settings.Definition.Name)
	m.DefinitionVersion = types.StringValue(settings.Definition.Version)
	m.LinkedVariableGroup = taskCheckVariableGroupValue(settings.LinkedVariableGroup)
	m.RetryInterval = taskCheckRetryValue(settings.RetryInterval)
	if len(settings.Inputs) == 0 && !m.Inputs.IsUnknown() && (m.Inputs.IsNull() || len(m.Inputs.Elements()) == 0) {
		// Keep an unset map unset and an explicit empty map empty.
		return diags
	}
	inputs, d := types.MapValueFrom(ctx, types.StringType, settings.Inputs)
	diags.Append(d...)
	m.Inputs = inputs
	return diags
}
