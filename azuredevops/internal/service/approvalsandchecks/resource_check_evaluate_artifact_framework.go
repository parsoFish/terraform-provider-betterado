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

// evaluateArtifactCheckDefinition is the server definition behind the Evaluate artifact check
// (the checks page of the service lists it as "Evaluate artifact (preview)"). The service
// accepts the policy as the PolicyContent input of this definition.
var evaluateArtifactCheckDefinition = taskCheckDefinitionRef{
	ID:      "1b4fdd02-b979-480d-9a7e-0b7af7fe471f",
	Name:    "evaluateArtifact",
	Version: "0.0.1",
}

// evaluateArtifactPolicyInput is the task input that carries the Rego policy.
const evaluateArtifactPolicyInput = "PolicyContent"

var (
	_ resource.Resource                = (*EvaluateArtifactCheckResource)(nil)
	_ resource.ResourceWithConfigure   = (*EvaluateArtifactCheckResource)(nil)
	_ resource.ResourceWithImportState = (*EvaluateArtifactCheckResource)(nil)
)

// EvaluateArtifactCheckResource manages an Evaluate artifact check: betterado_check_evaluate_artifact.
type EvaluateArtifactCheckResource struct {
	client *client.AggregatedClient
}

// NewEvaluateArtifactCheckResource returns the betterado_check_evaluate_artifact resource.
func NewEvaluateArtifactCheckResource() resource.Resource {
	return &EvaluateArtifactCheckResource{}
}

type evaluateArtifactCheckModel struct {
	ID                 types.String `tfsdk:"id"`
	ProjectID          types.String `tfsdk:"project_id"`
	TargetResourceID   types.String `tfsdk:"target_resource_id"`
	TargetResourceType types.String `tfsdk:"target_resource_type"`
	DisplayName        types.String `tfsdk:"display_name"`
	PolicyContent      types.String `tfsdk:"policy_content"`
	Timeout            types.Int64  `tfsdk:"timeout"`
	Version            types.Int64  `tfsdk:"version"`
}

func (r *EvaluateArtifactCheckResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_check_evaluate_artifact"
}

func (r *EvaluateArtifactCheckResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *EvaluateArtifactCheckResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	resp.Schema = schema.Schema{
		Description: "Manages an Evaluate artifact check on a pipeline resource: the check evaluates the container " +
			"image artifacts of a pipeline run against a Rego policy and passes when the policy reports no error. " +
			"The service offers this check for container images only (preview).",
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
				Description:   "The id of the resource the check is configured on, for example a container registry service connection.",
				PlanModifiers: []planmodifier.String{checkRequiresReplace()},
				Validators:    nonEmpty,
			},
			"target_resource_type": schema.StringAttribute{
				Required:      true,
				Description:   "The type of the resource the check is configured on, for example `endpoint` or `environment`.",
				PlanModifiers: []planmodifier.String{checkRequiresReplace()},
				Validators:    nonEmpty,
			},
			"display_name": schema.StringAttribute{
				Required:    true,
				Description: "The name shown for the check.",
				Validators:  nonEmpty,
			},
			"policy_content": schema.StringAttribute{
				Required:    true,
				Description: "The Rego policy the artifacts are evaluated against.",
				Validators:  nonEmpty,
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

func (r *EvaluateArtifactCheckResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan evaluateArtifactCheckModel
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

func (r *EvaluateArtifactCheckResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state evaluateArtifactCheckModel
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

func (r *EvaluateArtifactCheckResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state evaluateArtifactCheckModel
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
		resp.Diagnostics.AddError("Error reading Evaluate artifact check", err.Error())
		return
	}
	if notFound {
		resp.State.RemoveResource(ctx)
		return
	}
	if err := flattenEvaluateArtifactCheck(&state, check); err != nil {
		resp.Diagnostics.AddError("Error reading Evaluate artifact check", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *EvaluateArtifactCheckResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state evaluateArtifactCheckModel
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
		resp.Diagnostics.AddError("Error deleting Evaluate artifact check", err.Error())
	}
}

func (r *EvaluateArtifactCheckResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importCheckState(ctx, req, resp)
}

func (r *EvaluateArtifactCheckResource) write(ctx context.Context, plan *evaluateArtifactCheckModel) diag.Diagnostics {
	var diags diag.Diagnostics
	check, err := expandEvaluateArtifactCheck(plan)
	if err != nil {
		diags.AddError("Invalid Evaluate artifact check configuration", err.Error())
		return diags
	}
	written, err := taskCheckWrite(ctx, r.client.PipelinesChecksClientExtras, plan.ProjectID.ValueString(), check, taskCheckDefaultPoller())
	if err != nil {
		diags.AddError("Error writing Evaluate artifact check", err.Error())
		return diags
	}
	if err := flattenEvaluateArtifactCheck(plan, written); err != nil {
		diags.AddError("Error reading Evaluate artifact check", err.Error())
	}
	return diags
}

func expandEvaluateArtifactCheck(m *evaluateArtifactCheckModel) (*pipelineschecksextras.CheckConfiguration, error) {
	env := taskCheckEnvelope{
		ID:                 m.ID.ValueString(),
		TargetResourceID:   m.TargetResourceID.ValueString(),
		TargetResourceType: m.TargetResourceType.ValueString(),
		Timeout:            m.Timeout.ValueInt64(),
		Version:            m.Version.ValueInt64(),
	}
	return taskCheckBuildConfiguration(env, taskCheckSettings{
		DisplayName: m.DisplayName.ValueString(),
		Definition:  evaluateArtifactCheckDefinition,
		Inputs:      map[string]string{evaluateArtifactPolicyInput: m.PolicyContent.ValueString()},
	})
}

func flattenEvaluateArtifactCheck(m *evaluateArtifactCheckModel, check *pipelineschecksextras.CheckConfiguration) error {
	env := taskCheckEnvelope{}
	if err := taskCheckApplyEnvelope(&env, check); err != nil {
		return err
	}
	settings, err := taskCheckDecodeSettings(check)
	if err != nil {
		return err
	}
	m.ID = types.StringValue(env.ID)
	m.TargetResourceID = types.StringValue(env.TargetResourceID)
	m.TargetResourceType = types.StringValue(env.TargetResourceType)
	m.Timeout = types.Int64Value(env.Timeout)
	m.Version = types.Int64Value(env.Version)
	m.DisplayName = types.StringValue(settings.DisplayName)
	m.PolicyContent = types.StringValue(settings.Inputs[evaluateArtifactPolicyInput])
	return nil
}
