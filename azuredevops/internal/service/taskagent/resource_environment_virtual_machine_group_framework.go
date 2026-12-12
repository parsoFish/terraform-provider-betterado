package taskagent

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*EnvironmentVirtualMachineGroupResource)(nil)
	_ resource.ResourceWithConfigure   = (*EnvironmentVirtualMachineGroupResource)(nil)
	_ resource.ResourceWithImportState = (*EnvironmentVirtualMachineGroupResource)(nil)
)

// EnvironmentVirtualMachineGroupResource is the terraform-plugin-framework
// implementation of betterado_environment_virtual_machine_group.
type EnvironmentVirtualMachineGroupResource struct {
	client *client.AggregatedClient

	// settleInterval and settleTimeout bound the wait for the service to catch
	// up with a write; zero uses the package defaults (unit tests shorten them).
	settleInterval time.Duration
	settleTimeout  time.Duration
}

// NewEnvironmentVirtualMachineGroupResource returns a new resource.Resource for
// betterado_environment_virtual_machine_group.
func NewEnvironmentVirtualMachineGroupResource() resource.Resource {
	return &EnvironmentVirtualMachineGroupResource{}
}

// environmentVirtualMachineGroupModel is the Terraform state model.
type environmentVirtualMachineGroupModel struct {
	ID              types.String `tfsdk:"id"`
	ProjectID       types.String `tfsdk:"project_id"`
	EnvironmentID   types.Int64  `tfsdk:"environment_id"`
	Name            types.String `tfsdk:"name"`
	PoolID          types.Int64  `tfsdk:"pool_id"`
	VirtualMachines types.List   `tfsdk:"virtual_machines"`
}

func (r *EnvironmentVirtualMachineGroupResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_environment_virtual_machine_group"
}

func (r *EnvironmentVirtualMachineGroupResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a virtual machine group of an Azure DevOps Environment. " +
			"The service can create and delete a group but not change it, so every argument forces a new group. " +
			"Machines join a group by running the environment registration script on the machine; they are listed in `virtual_machines`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The ID of the virtual machine group.",
				PlanModifiers: []planmodifier.String{useStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the project.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
			},
			"environment_id": schema.Int64Attribute{
				Required:      true,
				Description:   "The ID of the environment the group belongs to.",
				PlanModifiers: []planmodifier.Int64{requiresReplaceInt64()},
			},
			"name": schema.StringAttribute{
				Required:      true,
				Description:   "The name of the virtual machine group.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
			},
			"pool_id": schema.Int64Attribute{
				Computed:      true,
				Description:   "The ID of the agent pool that backs the group.",
				PlanModifiers: []planmodifier.Int64{useStateForUnknownInt64Queue()},
			},
			"virtual_machines": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The machines registered in the group, ordered by id. Empty until a machine runs the environment registration script.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: environmentVMMachineAttributes(),
				},
			},
		},
	}
}

func (r *EnvironmentVirtualMachineGroupResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = environmentVMConfigure(req.ProviderData, &resp.Diagnostics)
}

func (r *EnvironmentVirtualMachineGroupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan environmentVirtualMachineGroupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.client.EnvironmentVMClient.CreateVirtualMachineGroup(ctx,
		plan.ProjectID.ValueString(), int(plan.EnvironmentID.ValueInt64()), plan.Name.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error creating virtual machine group",
			fmt.Sprintf("creating group %q in environment %d: %+v", plan.Name.ValueString(), plan.EnvironmentID.ValueInt64(), err))
		return
	}
	if created.Id == nil {
		resp.Diagnostics.AddError("Error creating virtual machine group", "the service returned a group without an id")
		return
	}

	// The create response is the written object: state starts from it, so a
	// failure while the service catches up still leaves the group tracked.
	state := plan
	state.ID = types.StringValue(strconv.Itoa(*created.Id))
	environmentVMGroupFromAPI(&state, created)
	state.VirtualMachines = types.ListValueMust(environmentVMMachineObjectType, nil)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var settled *taskagent.VirtualMachineGroup
	err = environmentVMWaitUntil(ctx, r.settleInterval, r.settleTimeout,
		fmt.Sprintf("virtual machine group %d to be readable", *created.Id), func() (bool, error) {
			got, getErr := r.client.EnvironmentVMClient.GetVirtualMachineGroup(ctx,
				state.ProjectID.ValueString(), int(state.EnvironmentID.ValueInt64()), *created.Id)
			if getErr != nil {
				if environmentVMIsNotFound(getErr) {
					return false, nil
				}
				return false, getErr
			}
			settled = got
			return true, nil
		})
	if err != nil {
		resp.Diagnostics.AddError("Error reading virtual machine group after creating it", err.Error())
		return
	}
	environmentVMGroupFromAPI(&state, settled)
	resp.Diagnostics.Append(r.readMachines(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *EnvironmentVirtualMachineGroupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state environmentVirtualMachineGroupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	found, diags := r.readIntoModel(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update is not used: every argument forces a new group.
func (r *EnvironmentVirtualMachineGroupResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Update not supported",
		"betterado_environment_virtual_machine_group does not support in-place updates; all arguments require replacement.")
}

func (r *EnvironmentVirtualMachineGroupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state environmentVirtualMachineGroupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	groupID, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid virtual machine group id", fmt.Sprintf("parse id %q: %v", state.ID.ValueString(), err))
		return
	}
	project, environmentID := state.ProjectID.ValueString(), int(state.EnvironmentID.ValueInt64())

	if err := r.client.EnvironmentVMClient.DeleteVirtualMachineGroup(ctx, project, environmentID, groupID); err != nil {
		if environmentVMIsNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Error deleting virtual machine group", fmt.Sprintf("deleting group %d: %+v", groupID, err))
		return
	}
	// The service can keep serving a deleted group for a few seconds, which
	// would block deleting the environment that holds it.
	err = environmentVMWaitUntil(ctx, r.settleInterval, r.settleTimeout,
		fmt.Sprintf("virtual machine group %d to be gone", groupID), func() (bool, error) {
			_, getErr := r.client.EnvironmentVMClient.GetVirtualMachineGroup(ctx, project, environmentID, groupID)
			if getErr == nil {
				return false, nil
			}
			if environmentVMIsNotFound(getErr) {
				return true, nil
			}
			return false, getErr
		})
	if err != nil {
		resp.Diagnostics.AddError("Error confirming virtual machine group deletion", err.Error())
	}
}

// ImportState accepts <project_id>/<environment_id>/<group_id>.
func (r *EnvironmentVirtualMachineGroupResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parsed, err := environmentVMParseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), strconv.FormatInt(parsed.resourceID, 10))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), parsed.project)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("environment_id"), parsed.environmentID)...)
}

// readIntoModel refreshes model from the service. found is false when the group
// no longer exists.
func (r *EnvironmentVirtualMachineGroupResource) readIntoModel(ctx context.Context, model *environmentVirtualMachineGroupModel) (found bool, diags diag.Diagnostics) {
	groupID, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		diags.AddError("Invalid virtual machine group id", fmt.Sprintf("parse id %q: %v", model.ID.ValueString(), err))
		return false, diags
	}
	got, err := r.client.EnvironmentVMClient.GetVirtualMachineGroup(ctx,
		model.ProjectID.ValueString(), int(model.EnvironmentID.ValueInt64()), groupID)
	if err != nil {
		if environmentVMIsNotFound(err) {
			return false, diags
		}
		diags.AddError("Error reading virtual machine group",
			fmt.Sprintf("looking up group %d in environment %d: %+v", groupID, model.EnvironmentID.ValueInt64(), err))
		return false, diags
	}
	environmentVMGroupFromAPI(model, got)
	diags.Append(r.readMachines(ctx, model)...)
	return !diags.HasError(), diags
}

// readMachines fills virtual_machines from the group's machine list.
func (r *EnvironmentVirtualMachineGroupResource) readMachines(ctx context.Context, model *environmentVirtualMachineGroupModel) diag.Diagnostics {
	var diags diag.Diagnostics
	groupID, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		diags.AddError("Invalid virtual machine group id", fmt.Sprintf("parse id %q: %v", model.ID.ValueString(), err))
		return diags
	}
	machines, err := r.client.EnvironmentVMClient.ListGroupVirtualMachines(ctx,
		model.ProjectID.ValueString(), int(model.EnvironmentID.ValueInt64()), groupID)
	if err != nil {
		diags.AddError("Error reading the virtual machines of a group",
			fmt.Sprintf("listing machines of group %d: %+v", groupID, err))
		return diags
	}
	list, listDiags := environmentVMFlattenMachines(machines)
	diags.Append(listDiags...)
	model.VirtualMachines = list
	return diags
}

// environmentVMGroupFromAPI copies what the service reports about a group into
// model; an attribute the response omits is left as it was, except pool_id,
// which becomes null rather than staying unknown.
func environmentVMGroupFromAPI(model *environmentVirtualMachineGroupModel, group *taskagent.VirtualMachineGroup) {
	if group.Id != nil {
		model.ID = types.StringValue(strconv.Itoa(*group.Id))
	}
	if group.Name != nil {
		model.Name = types.StringValue(*group.Name)
	}
	if group.EnvironmentReference != nil && group.EnvironmentReference.Id != nil {
		model.EnvironmentID = types.Int64Value(int64(*group.EnvironmentReference.Id))
	}
	switch {
	case group.PoolId != nil:
		model.PoolID = types.Int64Value(int64(*group.PoolId))
	case model.PoolID.IsUnknown():
		model.PoolID = types.Int64Null()
	}
}
