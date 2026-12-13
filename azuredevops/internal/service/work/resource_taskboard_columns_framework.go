package work

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*TaskboardColumnsResource)(nil)
	_ resource.ResourceWithConfigure   = (*TaskboardColumnsResource)(nil)
	_ resource.ResourceWithImportState = (*TaskboardColumnsResource)(nil)
)

// The columns API acknowledges a write before every replica serves it: a read
// straight after can still show the previous columns. Create and Update build
// state from the write's own response and poll the read only when that
// response does not yet show what was asked for.
var (
	taskboardColumnsPollInterval time.Duration
	taskboardColumnsPollTimeout  = 90 * time.Second
)

// TaskboardColumnsResource is the terraform-plugin-framework implementation of
// betterado_taskboard_columns.
type TaskboardColumnsResource struct {
	client *client.AggregatedClient
}

// NewTaskboardColumnsResource returns a new resource.Resource for betterado_taskboard_columns.
func NewTaskboardColumnsResource() resource.Resource {
	return &TaskboardColumnsResource{}
}

func (r *TaskboardColumnsResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_taskboard_columns"
}

func (r *TaskboardColumnsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = taskboardColumnsResourceSchema()
}

func (r *TaskboardColumnsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *TaskboardColumnsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan taskboardColumnsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// A team's taskboard columns exist before Terraform manages them: record them,
	// so that destroying the resource puts them back.
	project, team := plan.ProjectID.ValueString(), plan.TeamID.ValueString()
	live, err := r.client.WorkClient.GetColumns(ctx, azwork.GetColumnsArgs{Project: &project, Team: &team})
	if err != nil {
		resp.Diagnostics.AddError("Error reading taskboard columns before creating", err.Error())
		return
	}
	recorded, err := taskboardColumnsRecordable(live)
	if err != nil {
		resp.Diagnostics.AddError("Error reading taskboard columns before creating", fmt.Sprintf("team %s: %s", team, err))
		return
	}
	resp.Diagnostics.Append(adoption.Record(ctx, resp.Private, taskboardColumnsPriorKey, recorded)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.write(ctx, &plan, types.ListNull(types.ObjectType{AttrTypes: taskboardColumnAttrTypes}), &resp.State, &resp.Diagnostics, "creating", true)
}

func (r *TaskboardColumnsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state taskboardColumnsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.write(ctx, &plan, state.Columns, &resp.State, &resp.Diagnostics, "updating", false)
}

// write PUTs the planned columns and records the settled result as state. prior
// is the columns list the ids of unchanged columns are taken from. When keep is
// set, the plan is saved as state as soon as the service has accepted the write,
// before the wait, so that a failed wait still leaves the resource tracked with
// its record of the prior columns.
func (r *TaskboardColumnsResource) write(ctx context.Context, model *taskboardColumnsModel, prior types.List, state *tfsdk.State, diags *diag.Diagnostics, verb string, keep bool) {
	body, d := taskboardColumnsExpand(ctx, model.Columns, prior)
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	project, team := model.ProjectID.ValueString(), model.TeamID.ValueString()
	written, err := r.client.WorkClient.UpdateColumns(ctx, azwork.UpdateColumnsArgs{
		Project:       &project,
		Team:          &team,
		UpdateColumns: &body,
	})
	if err != nil {
		diags.AddError("Error "+verb+" taskboard columns", err.Error())
		return
	}
	if keep {
		provisional := *model
		provisional.ID = types.StringValue(taskboardColumnsID(project, team))
		diags.Append(adoption.Keep(ctx, state, &provisional)...)
		if diags.HasError() {
			return
		}
	}
	settled, settleErr := r.settle(ctx, project, team, body, written)
	if settled == nil {
		diags.AddError("Error "+verb+" taskboard columns", settleErr.Error())
		return
	}
	diags.Append(taskboardColumnsFlatten(settled, model)...)
	if diags.HasError() {
		return
	}
	model.ID = types.StringValue(taskboardColumnsID(project, team))
	// The write happened: record the state before reporting a failure to settle,
	// so the resource is tainted by the error and not leaked.
	diags.Append(state.Set(ctx, model)...)
	if settleErr != nil {
		diags.AddError("Error reading taskboard columns after "+verb, settleErr.Error())
	}
}

func (r *TaskboardColumnsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model taskboardColumnsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := r.client.WorkClient.GetColumns(ctx, azwork.GetColumnsArgs{
		Project: model.ProjectID.ValueStringPointer(),
		Team:    model.TeamID.ValueStringPointer(),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading taskboard columns", err.Error())
		return
	}
	// A team deleted in a live project can be answered with an empty body
	// instead of an error: the columns of a team that is gone are gone.
	if got == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(taskboardColumnsFlatten(got, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// Delete puts the columns the team's taskboard had back, as recorded when the
// resource first managed them, and reads them back: the columns API has no delete
// route. A resource that was imported has no record and leaves the columns as they
// are. The service keeps reporting the columns as customized once they have been
// written; that flag cannot be put back.
func (r *TaskboardColumnsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model taskboardColumnsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.restore(ctx, req.Private, model.ProjectID.ValueString(), model.TeamID.ValueString())...)
}

// ImportState accepts "<project_id>/<team_id>". Read fills in every other attribute.
func (r *TaskboardColumnsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, teamID, err := taskboardColumnsParseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("team_id"), teamID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), taskboardColumnsID(projectID, teamID))...)
}

// settle returns the columns a write produced, ready to become state. The
// write's own response is used when it shows what was asked for; otherwise the
// columns are read until they do. On timeout it returns the last answer seen
// (nil when none was) with an error.
func (r *TaskboardColumnsResource) settle(ctx context.Context, project, team string, want []azwork.UpdateTaskboardColumn, written *azwork.TaskboardColumns) (*azwork.TaskboardColumns, error) {
	if taskboardColumnsSatisfied(want, written) {
		return written, nil
	}
	last := written
	got, err := retry.UntilValue(ctx, retry.Options{
		What:     "the columns to show the written values",
		Timeout:  taskboardColumnsPollTimeout,
		Interval: taskboardColumnsPollInterval,
	}, func(ctx context.Context) (*azwork.TaskboardColumns, bool, error) {
		got, err := r.client.WorkClient.GetColumns(ctx, azwork.GetColumnsArgs{Project: &project, Team: &team})
		if err != nil {
			return last, false, err
		}
		if got != nil {
			last = got
		}
		return got, taskboardColumnsSatisfied(want, got), nil
	})
	if err != nil {
		return last, retry.Describe(err, func(timeout *retry.TimeoutError) string {
			return fmt.Sprintf("the columns did not show the written values within %s", timeout.Timeout)
		})
	}
	return got, nil
}
