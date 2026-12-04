package taskagent

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/environmentvm"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*EnvironmentResourceVirtualMachineResource)(nil)
	_ resource.ResourceWithConfigure   = (*EnvironmentResourceVirtualMachineResource)(nil)
	_ resource.ResourceWithImportState = (*EnvironmentResourceVirtualMachineResource)(nil)
)

// EnvironmentResourceVirtualMachineResource is the terraform-plugin-framework
// implementation of betterado_environment_resource_virtual_machine.
type EnvironmentResourceVirtualMachineResource struct {
	client *client.AggregatedClient

	// settleInterval and settleTimeout bound the wait for the service to catch
	// up with a write; zero uses the package defaults (unit tests shorten them).
	settleInterval time.Duration
	settleTimeout  time.Duration
}

// NewEnvironmentResourceVirtualMachineResource returns a new resource.Resource
// for betterado_environment_resource_virtual_machine.
func NewEnvironmentResourceVirtualMachineResource() resource.Resource {
	return &EnvironmentResourceVirtualMachineResource{}
}

// environmentResourceVirtualMachineModel is the Terraform state model.
type environmentResourceVirtualMachineModel struct {
	ID            types.String `tfsdk:"id"`
	ProjectID     types.String `tfsdk:"project_id"`
	EnvironmentID types.Int64  `tfsdk:"environment_id"`
	Name          types.String `tfsdk:"name"`
	AgentVersion  types.String `tfsdk:"agent_version"`
	AgentName     types.String `tfsdk:"agent_name"`
	AgentOS       types.String `tfsdk:"agent_os_description"`
	AgentID       types.Int64  `tfsdk:"agent_id"`
	Tags          types.Set    `tfsdk:"tags"`
	PoolID        types.Int64  `tfsdk:"pool_id"`
}

func (r *EnvironmentResourceVirtualMachineResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_environment_resource_virtual_machine"
}

func (r *EnvironmentResourceVirtualMachineResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a virtual machine resource of an Azure DevOps Environment. " +
			"Only the tags can be changed in place; every other argument forces a new resource.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The ID of the virtual machine resource.",
				PlanModifiers: []planmodifier.String{useStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the project.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
			},
			"environment_id": schema.Int64Attribute{
				Required:      true,
				Description:   "The ID of the environment the machine belongs to.",
				PlanModifiers: []planmodifier.Int64{requiresReplaceInt64()},
			},
			"name": schema.StringAttribute{
				Required:      true,
				Description:   "The name of the virtual machine resource.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
			},
			"agent_version": schema.StringAttribute{
				Required: true,
				Description: "The version of the agent registered on the machine, as major.minor.patch (for example 2.220.0). " +
					"The service refuses a four-part version and a version older than 2.102.0.",
				Validators:    []validator.String{environmentVMAgentVersionValidator()},
				PlanModifiers: []planmodifier.String{requiresReplace()},
			},
			"agent_name": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "The name of the agent registered on the machine. Defaults to the service's choice.",
				PlanModifiers: []planmodifier.String{requiresReplace(), useStateForUnknown()},
			},
			"agent_os_description": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "The description of the operating system of the machine.",
				PlanModifiers: []planmodifier.String{requiresReplace(), useStateForUnknown()},
			},
			"agent_id": schema.Int64Attribute{
				Computed:      true,
				Description:   "The ID of the agent registered on the machine.",
				PlanModifiers: []planmodifier.Int64{useStateForUnknownInt64Queue()},
			},
			"tags": schema.SetAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				Description: "Tags of the virtual machine resource. Empty when not set.",
				Default:     environmentVMEmptySetDefault{},
			},
			"pool_id": schema.Int64Attribute{
				Computed: true,
				Description: "The ID of the agent pool that backs the virtual machines of the environment. " +
					"Null while the environment has no pool, which the service creates with its first machine.",
			},
		},
	}
}

func (r *EnvironmentResourceVirtualMachineResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = environmentVMConfigure(req.ProviderData, &resp.Diagnostics)
}

func (r *EnvironmentResourceVirtualMachineResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan environmentResourceVirtualMachineModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tags, diags := environmentVMTagsFromSet(ctx, plan.Tags)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	machine := taskagent.VirtualMachineResource{Name: converter.String(plan.Name.ValueString()), Tags: &tags}
	machine.Agent = &taskagent.TaskAgent{Version: converter.String(plan.AgentVersion.ValueString())}
	if !plan.AgentName.IsNull() && !plan.AgentName.IsUnknown() {
		machine.Agent.Name = converter.String(plan.AgentName.ValueString())
	}
	if !plan.AgentOS.IsNull() && !plan.AgentOS.IsUnknown() {
		machine.Agent.OsDescription = converter.String(plan.AgentOS.ValueString())
	}
	project, environmentID := plan.ProjectID.ValueString(), int(plan.EnvironmentID.ValueInt64())
	created, err := r.client.EnvironmentVMClient.CreateVirtualMachineResource(r.client.Ctx, project, environmentID, machine)
	if err != nil {
		resp.Diagnostics.AddError("Error creating virtual machine resource",
			fmt.Sprintf("creating %q in environment %d: %+v", plan.Name.ValueString(), environmentID, err))
		return
	}
	if created.Id == nil {
		resp.Diagnostics.AddError("Error creating virtual machine resource", "the service returned a machine without an id")
		return
	}

	// The create response is the written object: state starts from it, so a
	// failure while the service catches up still leaves the machine tracked.
	state := plan
	state.ID = types.StringValue(strconv.Itoa(*created.Id))
	resp.Diagnostics.Append(environmentVMMachineFromAPI(ctx, &state, created)...)
	if state.PoolID.IsUnknown() {
		state.PoolID = types.Int64Null()
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(r.settle(ctx, &state, plan.Tags)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *EnvironmentResourceVirtualMachineResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state environmentResourceVirtualMachineModel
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

// Update changes the tags, the only argument the service can update.
func (r *EnvironmentResourceVirtualMachineResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, prior environmentResourceVirtualMachineModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resourceID, err := strconv.Atoi(prior.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid virtual machine resource id", fmt.Sprintf("parse id %q: %v", prior.ID.ValueString(), err))
		return
	}
	tags, diags := environmentVMTagsFromSet(ctx, plan.Tags)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	agent := taskagent.TaskAgent{
		Name:    converter.String(prior.AgentName.ValueString()),
		Version: converter.String(prior.AgentVersion.ValueString()),
	}
	if !prior.AgentID.IsNull() {
		agent.Id = converter.Int(int(prior.AgentID.ValueInt64()))
	}
	updated, err := r.client.EnvironmentVMClient.UpdateVirtualMachineResourceTags(r.client.Ctx,
		prior.ProjectID.ValueString(), int(prior.EnvironmentID.ValueInt64()), resourceID, prior.Name.ValueString(), tags, agent)
	if err != nil {
		resp.Diagnostics.AddError("Error updating virtual machine resource",
			fmt.Sprintf("updating the tags of machine %d: %+v", resourceID, err))
		return
	}

	state := plan
	state.ID = prior.ID
	if updated != nil && updated.Id != nil {
		resp.Diagnostics.Append(environmentVMMachineFromAPI(ctx, &state, updated)...)
	}
	// The write is reflected in state only once a read shows it.
	if state.PoolID.IsUnknown() {
		state.PoolID = prior.PoolID
	}
	resp.Diagnostics.Append(r.settle(ctx, &state, plan.Tags)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *EnvironmentResourceVirtualMachineResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state environmentResourceVirtualMachineModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resourceID, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid virtual machine resource id", fmt.Sprintf("parse id %q: %v", state.ID.ValueString(), err))
		return
	}
	project, environmentID := state.ProjectID.ValueString(), int(state.EnvironmentID.ValueInt64())

	if err := r.client.EnvironmentVMClient.DeleteVirtualMachineResource(r.client.Ctx, project, environmentID, resourceID); err != nil {
		if environmentVMIsNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Error deleting virtual machine resource", fmt.Sprintf("deleting machine %d: %+v", resourceID, err))
		return
	}
	err = environmentVMWaitUntil(ctx, r.settleInterval, r.settleTimeout,
		fmt.Sprintf("virtual machine resource %d to be gone", resourceID), func() (bool, error) {
			_, getErr := r.client.EnvironmentVMClient.GetVirtualMachineResource(r.client.Ctx, project, environmentID, resourceID)
			if getErr == nil {
				return false, nil
			}
			if environmentVMIsNotFound(getErr) {
				return true, nil
			}
			return false, getErr
		})
	if err != nil {
		resp.Diagnostics.AddError("Error confirming virtual machine resource deletion", err.Error())
	}
}

// ImportState accepts <project_id>/<environment_id>/<resource_id>.
func (r *EnvironmentResourceVirtualMachineResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parsed, err := environmentVMParseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), strconv.FormatInt(parsed.resourceID, 10))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), parsed.project)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("environment_id"), parsed.environmentID)...)
}

// readIntoModel refreshes model from the service. found is false when the
// machine, its environment or its project no longer exists.
func (r *EnvironmentResourceVirtualMachineResource) readIntoModel(ctx context.Context, model *environmentResourceVirtualMachineModel) (found bool, diags diag.Diagnostics) {
	resourceID, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		diags.AddError("Invalid virtual machine resource id", fmt.Sprintf("parse id %q: %v", model.ID.ValueString(), err))
		return false, diags
	}
	project, environmentID := model.ProjectID.ValueString(), int(model.EnvironmentID.ValueInt64())
	got, err := r.client.EnvironmentVMClient.GetVirtualMachineResource(r.client.Ctx, project, environmentID, resourceID)
	if err != nil {
		if environmentVMIsNotFound(err) {
			return false, diags
		}
		diags.AddError("Error reading virtual machine resource",
			fmt.Sprintf("looking up machine %d in environment %d: %+v", resourceID, environmentID, err))
		return false, diags
	}
	diags.Append(environmentVMMachineFromAPI(ctx, model, got)...)
	if diags.HasError() {
		return false, diags
	}

	pool, err := r.client.EnvironmentVMClient.GetVirtualMachinePool(r.client.Ctx, project, environmentID)
	switch {
	case err == nil && pool != nil && pool.Id != nil:
		model.PoolID = types.Int64Value(int64(*pool.Id))
	case err == nil || environmentvm.IsPoolNotConfigured(err):
		model.PoolID = types.Int64Null()
	default:
		diags.AddError("Error reading the virtual machine pool of the environment",
			fmt.Sprintf("looking up the pool of environment %d: %+v", environmentID, err))
		return false, diags
	}
	return true, diags
}

// settle reads the machine until the read shows the written tags, then stores
// that read in model. The wait is bounded, stops with ctx and ends in an error
// naming what never showed.
func (r *EnvironmentResourceVirtualMachineResource) settle(ctx context.Context, model *environmentResourceVirtualMachineModel, wantTags types.Set) diag.Diagnostics {
	var diags diag.Diagnostics
	err := environmentVMWaitUntil(ctx, r.settleInterval, r.settleTimeout,
		fmt.Sprintf("virtual machine resource %s to show its tags", model.ID.ValueString()), func() (bool, error) {
			observed := *model
			found, readDiags := r.readIntoModel(ctx, &observed)
			if readDiags.HasError() {
				return false, fmt.Errorf("%s", readDiags.Errors()[0].Detail())
			}
			if !found {
				return false, nil
			}
			if !wantTags.IsNull() && !wantTags.IsUnknown() && !wantTags.Equal(observed.Tags) {
				return false, nil
			}
			*model = observed
			return true, nil
		})
	if err != nil {
		diags.AddError("Error reading virtual machine resource after writing it", err.Error())
	}
	return diags
}

// environmentVMTagsFromSet expands a tag set; null or unknown is no tags.
func environmentVMTagsFromSet(ctx context.Context, set types.Set) ([]string, diag.Diagnostics) {
	tags := []string{}
	if set.IsNull() || set.IsUnknown() {
		return tags, nil
	}
	diags := set.ElementsAs(ctx, &tags, false)
	sort.Strings(tags)
	return tags, diags
}

// environmentVMMachineFromAPI copies what the service reports about a machine
// into model; an attribute the response omits is left as it was, except tags,
// which become the empty set rather than staying unknown.
func environmentVMMachineFromAPI(_ context.Context, model *environmentResourceVirtualMachineModel, machine *taskagent.VirtualMachineResource) diag.Diagnostics {
	var diags diag.Diagnostics
	if machine.Id != nil {
		model.ID = types.StringValue(strconv.Itoa(*machine.Id))
	}
	if machine.Name != nil {
		model.Name = types.StringValue(*machine.Name)
	}
	if machine.EnvironmentReference != nil && machine.EnvironmentReference.Id != nil {
		model.EnvironmentID = types.Int64Value(int64(*machine.EnvironmentReference.Id))
	}
	if agent := machine.Agent; agent != nil {
		if agent.Id != nil {
			model.AgentID = types.Int64Value(int64(*agent.Id))
		}
		if agent.Name != nil {
			model.AgentName = types.StringValue(*agent.Name)
		}
		if agent.Version != nil {
			model.AgentVersion = types.StringValue(*agent.Version)
		}
		if agent.OsDescription != nil {
			model.AgentOS = types.StringValue(*agent.OsDescription)
		}
	}
	// What the service did not report is not known: it must not stay unknown in state.
	if model.AgentID.IsUnknown() {
		model.AgentID = types.Int64Null()
	}
	if model.AgentName.IsUnknown() {
		model.AgentName = types.StringNull()
	}
	if model.AgentOS.IsUnknown() {
		model.AgentOS = types.StringNull()
	}
	tags, tagDiags := environmentVMTagSet(machine.Tags)
	diags.Append(tagDiags...)
	model.Tags = tags
	return diags
}

// environmentVMEmptySetDefault plans an empty string set when the argument is not configured.
type environmentVMEmptySetDefault struct{}

func (environmentVMEmptySetDefault) Description(_ context.Context) string {
	return "defaults to an empty set"
}

func (d environmentVMEmptySetDefault) MarkdownDescription(ctx context.Context) string {
	return d.Description(ctx)
}

func (environmentVMEmptySetDefault) DefaultSet(_ context.Context, _ defaults.SetRequest, resp *defaults.SetResponse) {
	resp.PlanValue = types.SetValueMust(types.StringType, []attr.Value{})
}
