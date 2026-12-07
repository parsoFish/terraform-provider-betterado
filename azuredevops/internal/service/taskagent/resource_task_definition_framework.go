package taskagent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/taskagentorgextras"
)

var (
	_ resource.Resource                = (*taskDefinitionResource)(nil)
	_ resource.ResourceWithConfigure   = (*taskDefinitionResource)(nil)
	_ resource.ResourceWithImportState = (*taskDefinitionResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*taskDefinitionResource)(nil)
)

// taskDefinitionResource is the resource for betterado_task_definition: a task
// package uploaded to the organisation.
type taskDefinitionResource struct {
	client         *client.AggregatedClient
	settleInterval time.Duration
	settleTimeout  time.Duration
}

// NewTaskDefinitionResource returns the resource for betterado_task_definition.
func NewTaskDefinitionResource() resource.Resource {
	return &taskDefinitionResource{}
}

type taskDefinitionResourceModel struct {
	taskDefinitionCoreModel
	PackagePath   types.String `tfsdk:"package_path"`
	PackageSHA256 types.String `tfsdk:"package_sha256"`
}

func (r *taskDefinitionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_task_definition"
}

func (r *taskDefinitionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	attrs := map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed:      true,
			Description:   "The id of the resource: `<task id>/<version>`.",
			PlanModifiers: keep,
		},
		"package_path": schema.StringAttribute{
			Required: true,
			Description: "The path of the task package: a zip file with the `task.json` manifest at its root. " +
				"The id, name and version of the task are those the manifest declares. " +
				"A change to the content of the file replaces the task definition.",
			Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
		},
		"package_sha256": schema.StringAttribute{
			Computed:      true,
			Description:   "The SHA-256 of the task package, hex encoded. It changes when the content of the file at `package_path` changes.",
			PlanModifiers: keep,
		},
		"task_id": schema.StringAttribute{
			Computed:      true,
			Description:   "The id (UUID) of the task, from the `id` of the manifest.",
			PlanModifiers: keep,
		},
		"version": schema.StringAttribute{
			Computed:      true,
			Description:   "The version of the task as `major.minor.patch`, from the `version` of the manifest.",
			PlanModifiers: keep,
		},
	}
	for name, description := range taskDefinitionCoreStrings {
		attrs[name] = schema.StringAttribute{Computed: true, Description: description, PlanModifiers: keep}
	}
	for name, description := range taskDefinitionCoreBools {
		attrs[name] = schema.BoolAttribute{Computed: true, Description: description, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}}
	}
	for name, description := range taskDefinitionCoreLists {
		attrs[name] = schema.ListAttribute{
			ElementType: types.StringType, Computed: true, Description: description,
			PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
		}
	}
	resp.Schema = schema.Schema{
		Description: "Uploads a task package (a custom pipeline task) to the organisation and deletes that version of the task on destroy. " +
			"The identity running Terraform needs the permission to manage task definitions of the organisation.",
		Attributes: attrs,
	}
}

func (r *taskDefinitionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	agg, diags := orgExtrasClientFrom(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = agg
}

// ModifyPlan plans the hash of the package so a change to its content shows in
// the plan, and replaces the task definition when it changes.
func (r *taskDefinitionResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var plan taskDefinitionResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || plan.PackagePath.IsNull() {
		return
	}

	planned := types.StringUnknown()
	if !plan.PackagePath.IsUnknown() {
		sum, err := taskDefinitionPackageHash(plan.PackagePath.ValueString())
		switch {
		case err == nil:
			planned = types.StringValue(sum)
		case errors.Is(err, os.ErrNotExist):
			// The package may be produced by another resource; Create fails with
			// a clear error if it is still missing at apply time.
		default:
			resp.Diagnostics.AddAttributeError(path.Root("package_path"), "Cannot read the task package", err.Error())
			return
		}
	}
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("package_sha256"), planned)...)

	if req.State.Raw.IsNull() {
		return
	}
	var prior taskDefinitionResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// An imported definition has no hash yet: it is adopted, not replaced.
	if prior.PackageSHA256.IsNull() {
		return
	}
	if planned.IsUnknown() || !planned.Equal(prior.PackageSHA256) {
		resp.RequiresReplace = append(resp.RequiresReplace, path.Root("package_sha256"))
	}
}

func (r *taskDefinitionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan taskDefinitionResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	pkg, err := readTaskDefinitionPackage(plan.PackagePath.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("package_path"), "Invalid task package", err.Error())
		return
	}

	api := r.client.TaskAgentOrgExtrasClient
	// An upload with overwrite would replace a task that is already there,
	// whoever owns it: refuse and point at import instead.
	if _, err := api.GetTaskDefinition(ctx, pkg.TaskID, pkg.Version); err == nil {
		resp.Diagnostics.AddError("The task definition already exists",
			fmt.Sprintf("version %s of task %s (%s) already exists in the organisation; import it with `%s/%s` instead of creating it",
				pkg.Version, pkg.TaskID, pkg.Name, pkg.TaskID, pkg.Version))
		return
	} else if !taskagentorgextras.IsNotFound(err) {
		resp.Diagnostics.AddError("Error checking for an existing task definition",
			fmt.Sprintf("reading version %s of task %s: %v", pkg.Version, pkg.TaskID, err))
		return
	}

	if _, err := api.UploadTaskDefinition(ctx, pkg.TaskID, pkg.Content, false); err != nil {
		resp.Diagnostics.AddError("Error uploading the task definition",
			fmt.Sprintf("uploading %s (task %s, version %s): %v", pkg.Name, pkg.TaskID, pkg.Version, err))
		return
	}

	def, err := r.waitForDefinition(ctx, pkg.TaskID, pkg.Version)
	if err != nil {
		resp.Diagnostics.AddError("Error reading the uploaded task definition", err.Error())
		return
	}
	state, diags := taskDefinitionResourceFromAPI(ctx, pkg.TaskID, def, types.StringValue(plan.PackagePath.ValueString()), types.StringValue(pkg.SHA256))
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// waitForDefinition reads the version until the service serves it: it can
// answer 404 for a few seconds after the upload.
func (r *taskDefinitionResource) waitForDefinition(ctx context.Context, taskID uuid.UUID, version string) (*taskagent.TaskDefinition, error) {
	var found *taskagent.TaskDefinition
	err := orgExtrasSettle(ctx, r.settleInterval, r.settleTimeout, func() (bool, string, error) {
		def, err := r.client.TaskAgentOrgExtrasClient.GetTaskDefinition(ctx, taskID, version)
		if err != nil {
			if taskagentorgextras.IsNotFound(err) {
				return false, fmt.Sprintf("version %s of task %s is not served yet", version, taskID), nil
			}
			return false, "", fmt.Errorf("reading version %s of task %s: %w", version, taskID, err)
		}
		found = def
		return true, "", nil
	})
	return found, err
}

func (r *taskDefinitionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state taskDefinitionResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	taskID, err := uuid.Parse(state.TaskID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid state", fmt.Sprintf("task_id %q is not a UUID: %v", state.TaskID.ValueString(), err))
		return
	}
	def, err := r.client.TaskAgentOrgExtrasClient.GetTaskDefinition(ctx, taskID, state.Version.ValueString())
	if err != nil {
		if taskagentorgextras.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading the task definition",
			fmt.Sprintf("reading version %s of task %s: %v", state.Version.ValueString(), taskID, err))
		return
	}
	next, diags := taskDefinitionResourceFromAPI(ctx, taskID, def, state.PackagePath, state.PackageSHA256)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &next)...)
}

// Update runs when only the path of the package changed, or when an imported
// definition is first bound to a package: nothing is uploaded.
func (r *taskDefinitionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, prior taskDefinitionResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}

	taskID, err := uuid.Parse(prior.TaskID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid state", fmt.Sprintf("task_id %q is not a UUID: %v", prior.TaskID.ValueString(), err))
		return
	}
	pkg, err := readTaskDefinitionPackage(plan.PackagePath.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("package_path"), "Invalid task package", err.Error())
		return
	}
	if pkg.TaskID != taskID || pkg.Version != prior.Version.ValueString() {
		resp.Diagnostics.AddAttributeError(path.Root("package_path"), "The package is another task definition",
			fmt.Sprintf("the package declares %s %s but this resource is %s %s", pkg.TaskID, pkg.Version, taskID, prior.Version.ValueString()))
		return
	}

	def, err := r.client.TaskAgentOrgExtrasClient.GetTaskDefinition(ctx, taskID, prior.Version.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error reading the task definition",
			fmt.Sprintf("reading version %s of task %s: %v", prior.Version.ValueString(), taskID, err))
		return
	}
	next, diags := taskDefinitionResourceFromAPI(ctx, taskID, def, plan.PackagePath, types.StringValue(pkg.SHA256))
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &next)...)
}

func (r *taskDefinitionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state taskDefinitionResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	taskID, err := uuid.Parse(state.TaskID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid state", fmt.Sprintf("task_id %q is not a UUID: %v", state.TaskID.ValueString(), err))
		return
	}
	if err := r.client.TaskAgentOrgExtrasClient.DeleteTaskDefinition(ctx, taskID, state.Version.ValueString()); err != nil {
		if taskagentorgextras.IsNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Error deleting the task definition",
			fmt.Sprintf("deleting version %s of task %s: %v", state.Version.ValueString(), taskID, err))
	}
}

func (r *taskDefinitionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	taskID, version, err := taskDefinitionSplitID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), taskID.String()+"/"+version)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("task_id"), taskID.String())...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("version"), version)...)
}

func taskDefinitionResourceFromAPI(ctx context.Context, taskID uuid.UUID, def *taskagent.TaskDefinition, pkgPath, pkgSHA types.String) (taskDefinitionResourceModel, diag.Diagnostics) {
	core, diags := taskDefinitionCoreFromAPI(ctx, taskID, def)
	return taskDefinitionResourceModel{taskDefinitionCoreModel: core, PackagePath: pkgPath, PackageSHA256: pkgSHA}, diags
}
