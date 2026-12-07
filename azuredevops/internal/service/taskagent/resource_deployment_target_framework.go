package taskagent

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*DeploymentTargetResource)(nil)
	_ resource.ResourceWithConfigure   = (*DeploymentTargetResource)(nil)
	_ resource.ResourceWithImportState = (*DeploymentTargetResource)(nil)
)

// DeploymentTargetResource is the terraform-plugin-framework implementation of
// betterado_deployment_target.
//
// A deployment target is registered by the deployment agent software: the
// service has no call that creates one. The resource therefore adopts a target
// that is already registered in a deployment group, manages its tags and
// removes the registration on destroy.
type DeploymentTargetResource struct {
	client *client.AggregatedClient
	// settleInterval and settleTimeout bound the wait for a read to reflect a
	// tag write; zero means the package defaults (tests shorten them).
	settleInterval time.Duration
	settleTimeout  time.Duration
}

// NewDeploymentTargetResource returns a new resource.Resource for betterado_deployment_target.
func NewDeploymentTargetResource() resource.Resource {
	return &DeploymentTargetResource{}
}

// deploymentTargetModel is the Terraform state model for betterado_deployment_target.
type deploymentTargetModel struct {
	ID                types.String `tfsdk:"id"`
	ProjectID         types.String `tfsdk:"project_id"`
	DeploymentGroupID types.Int64  `tfsdk:"deployment_group_id"`
	TargetID          types.Int64  `tfsdk:"target_id"`
	Name              types.String `tfsdk:"name"`
	Tags              types.Set    `tfsdk:"tags"`
	Agent             types.Object `tfsdk:"agent"`
	Properties        types.Map    `tfsdk:"properties"`
}

func (r *DeploymentTargetResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_deployment_target"
}

func (r *DeploymentTargetResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Adopts and manages a deployment target that is already registered in an Azure DevOps " +
			"deployment group. Targets are registered by the deployment agent software, so this resource does " +
			"not create one: it sets the target's tags and, on destroy, removes the target's registration " +
			"from the deployment group.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The ID of the deployment target.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the project that holds the deployment group.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"deployment_group_id": schema.Int64Attribute{
				Required:      true,
				Description:   "The ID of the deployment group the target is registered in.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"target_id": schema.Int64Attribute{
				Required:      true,
				Description:   "The ID of the registered deployment target.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the deployment target (the name of its agent).",
			},
			"tags": schema.SetAttribute{
				Optional:      true,
				Computed:      true,
				ElementType:   types.StringType,
				Description:   "The tags of the deployment target, used to filter targets in deployment jobs. When not set, the tags the target already has are kept.",
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
			},
			"agent": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The deployment agent behind the target.",
				Attributes: map[string]schema.Attribute{
					"id":             schema.Int64Attribute{Computed: true, Description: "The ID of the agent."},
					"name":           schema.StringAttribute{Computed: true, Description: "The name of the agent."},
					"status":         schema.StringAttribute{Computed: true, Description: "Whether the agent is online."},
					"version":        schema.StringAttribute{Computed: true, Description: "The version of the agent."},
					"enabled":        schema.BoolAttribute{Computed: true, Description: "Whether the agent runs jobs."},
					"os_description": schema.StringAttribute{Computed: true, Description: "The operating system of the agent."},
				},
			},
			"properties": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The property bag of the deployment target; values that are not strings are given as JSON text.",
			},
		},
	}
}

func (r *DeploymentTargetResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// Create adopts the registered target: it fixes the target's tags when they are
// configured and reads the rest.
func (r *DeploymentTargetResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan deploymentTargetModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	current, err := r.getTarget(ctx, plan)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Deployment target not found",
				fmt.Sprintf("deployment target %d is not registered in deployment group %d of project %s: "+
					"targets are registered by the deployment agent software, install and register the agent first",
					plan.TargetID.ValueInt64(), plan.DeploymentGroupID.ValueInt64(), plan.ProjectID.ValueString()))
			return
		}
		resp.Diagnostics.AddError("Error reading deployment target", err.Error())
		return
	}

	settled, diags := r.applyTags(ctx, plan, current)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.setState(ctx, plan, settled, &resp.State, &resp.Diagnostics)
}

func (r *DeploymentTargetResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state deploymentTargetModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	machine, err := r.getTarget(ctx, state)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading deployment target", err.Error())
		return
	}
	r.setState(ctx, state, machine, &resp.State, &resp.Diagnostics)
}

func (r *DeploymentTargetResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan deploymentTargetModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	current, err := r.getTarget(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Error reading deployment target", err.Error())
		return
	}
	settled, diags := r.applyTags(ctx, plan, current)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.setState(ctx, plan, settled, &resp.State, &resp.Diagnostics)
}

// Delete removes the registration of the target from its deployment group.
func (r *DeploymentTargetResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state deploymentTargetModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := state.ProjectID.ValueString()
	groupID := int(state.DeploymentGroupID.ValueInt64())
	targetID := int(state.TargetID.ValueInt64())
	err := r.client.TaskAgentClient.DeleteDeploymentTarget(ctx, taskagent.DeleteDeploymentTargetArgs{
		Project:           &project,
		DeploymentGroupId: &groupID,
		TargetId:          &targetID,
	})
	if err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Error deleting deployment target",
			fmt.Sprintf("removing deployment target %d from deployment group %d: %v", targetID, groupID, err))
	}
}

// ImportState imports by "<project_id>/<deployment_group_id>/<target_id>".
func (r *DeploymentTargetResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	if len(parts) != 3 || parts[0] == "" {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("expected <project_id>/<deployment_group_id>/<target_id>, got %q", req.ID))
		return
	}
	groupID, groupErr := strconv.ParseInt(parts[1], 10, 64)
	targetID, targetErr := strconv.ParseInt(parts[2], 10, 64)
	if groupErr != nil || targetErr != nil {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("the deployment group and target IDs of %q must be integers", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("deployment_group_id"), groupID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("target_id"), targetID)...)
}

// getTarget reads the target the model points at.
func (r *DeploymentTargetResource) getTarget(ctx context.Context, m deploymentTargetModel) (*taskagent.DeploymentMachine, error) {
	return readDeploymentTarget(ctx, r.client, m.ProjectID.ValueString(), int(m.DeploymentGroupID.ValueInt64()), int(m.TargetID.ValueInt64()))
}

// readDeploymentTarget reads one deployment target with its agent.
func readDeploymentTarget(ctx context.Context, c *client.AggregatedClient, project string, groupID, targetID int) (*taskagent.DeploymentMachine, error) {
	machine, err := c.TaskAgentClient.GetDeploymentTarget(ctx, taskagent.GetDeploymentTargetArgs{
		Project:           &project,
		DeploymentGroupId: &groupID,
		TargetId:          &targetID,
	})
	if err != nil {
		return nil, err
	}
	if machine == nil {
		return nil, fmt.Errorf("the service returned no deployment target %d", targetID)
	}
	return machine, nil
}

// modelFrom builds the state of the target from an API object, keeping the
// identity attributes of prior.
func (r *DeploymentTargetResource) modelFrom(prior deploymentTargetModel, machine *taskagent.DeploymentMachine) (*deploymentTargetModel, diag.Diagnostics) {
	values, diags := deploymentTargetFlattenMachine(machine)
	out := prior
	out.ID = types.StringValue(strconv.Itoa(int(prior.TargetID.ValueInt64())))
	out.Name = values.Name
	out.Tags = values.Tags
	out.Agent = values.Agent
	out.Properties = values.Properties
	return &out, diags
}

// setState stores the target built from the API object in state.
func (r *DeploymentTargetResource) setState(ctx context.Context, prior deploymentTargetModel, machine *taskagent.DeploymentMachine, state *tfsdk.State, diags *diag.Diagnostics) {
	model, d := r.modelFrom(prior, machine)
	diags.Append(d...)
	if d.HasError() {
		return
	}
	diags.Append(state.Set(ctx, model)...)
}

// applyTags writes the planned tags when they are known and differ from the
// target's, and returns the target as the service holds it after the write.
func (r *DeploymentTargetResource) applyTags(ctx context.Context, plan deploymentTargetModel, current *taskagent.DeploymentMachine) (*taskagent.DeploymentMachine, diag.Diagnostics) {
	var diags diag.Diagnostics
	if plan.Tags.IsNull() || plan.Tags.IsUnknown() {
		return current, diags
	}
	want, d := deploymentTargetTagsFromSet(ctx, plan.Tags)
	diags.Append(d...)
	if diags.HasError() {
		return nil, diags
	}
	if deploymentTargetSameTags(want, deploymentTargetTagList(current)) {
		return current, diags
	}

	project := plan.ProjectID.ValueString()
	groupID := int(plan.DeploymentGroupID.ValueInt64())
	targetID := int(plan.TargetID.ValueInt64())
	updated, err := r.client.TaskAgentClient.UpdateDeploymentTargets(ctx, taskagent.UpdateDeploymentTargetsArgs{
		Project:           &project,
		DeploymentGroupId: &groupID,
		Machines: &[]taskagent.DeploymentTargetUpdateParameter{
			{Id: &targetID, Tags: &want},
		},
	})
	if err != nil {
		diags.AddError("Error updating deployment target tags",
			fmt.Sprintf("setting the tags of deployment target %d in deployment group %d: %v", targetID, groupID, err))
		return nil, diags
	}

	// The write answers with the updated target: take it as is when it carries
	// the written tags and the agent, otherwise wait for a read that does.
	if answer := deploymentTargetFromAnswer(updated, targetID); answer != nil &&
		answer.Agent != nil && deploymentTargetSameTags(want, deploymentTargetTagList(answer)) {
		return answer, diags
	}
	settled, err := r.settleTags(ctx, plan, want)
	if err != nil {
		diags.AddError("Error waiting for deployment target tags", err.Error())
		return nil, diags
	}
	return settled, diags
}

// deploymentTargetFromAnswer picks the target out of the list a tag write returns.
func deploymentTargetFromAnswer(answer *[]taskagent.DeploymentMachine, targetID int) *taskagent.DeploymentMachine {
	if answer == nil {
		return nil
	}
	for i := range *answer {
		if (*answer)[i].Id != nil && *(*answer)[i].Id == targetID {
			return &(*answer)[i]
		}
	}
	return nil
}
