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
	_ resource.Resource                = (*BoardColumnsResource)(nil)
	_ resource.ResourceWithConfigure   = (*BoardColumnsResource)(nil)
	_ resource.ResourceWithImportState = (*BoardColumnsResource)(nil)
)

// The columns API acknowledges a write before every replica serves it: a read
// straight after can still show the previous columns. Create and Update build
// state from the write's own response and poll the read only when that
// response does not yet show what was asked for.
var (
	boardColumnsPollInterval time.Duration
	boardColumnsPollTimeout  = 90 * time.Second
)

// BoardColumnsResource is the terraform-plugin-framework implementation of
// betterado_board_columns.
type BoardColumnsResource struct {
	client *client.AggregatedClient
}

// NewBoardColumnsResource returns a new resource.Resource for betterado_board_columns.
func NewBoardColumnsResource() resource.Resource {
	return &BoardColumnsResource{}
}

func (r *BoardColumnsResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_board_columns"
}

func (r *BoardColumnsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = boardColumnsResourceSchema()
}

func (r *BoardColumnsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *BoardColumnsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan boardColumnsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// A board's columns exist before Terraform manages them: record them, so that
	// destroying the resource puts them back, and continue the live columns so a
	// column that is renamed keeps its identity.
	live, err := r.readColumns(ctx, &plan)
	if err != nil {
		resp.Diagnostics.AddError("Error reading board columns before creating", err.Error())
		return
	}
	prior, err := boardColumnsList(ctx, live)
	if err != nil {
		resp.Diagnostics.AddError("Error reading board columns before creating", err.Error())
		return
	}
	resp.Diagnostics.Append(adoption.Record(ctx, resp.Private, boardColumnsPriorKey, live)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.write(ctx, &plan, prior, &resp.State, &resp.Diagnostics, "creating", true)
}

func (r *BoardColumnsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state boardColumnsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.write(ctx, &plan, state.Columns, &resp.State, &resp.Diagnostics, "updating", false)
}

// boardColumnsList turns the live columns into a `columns` list, the prior set
// the first write continues from.
func boardColumnsList(ctx context.Context, live []azwork.BoardColumn) (types.List, error) {
	var current boardColumnsModel
	if d := boardColumnsFlatten(ctx, live, types.ListNull(types.ObjectType{AttrTypes: boardColumnAttrTypes}), &current); d.HasError() {
		return types.ListNull(types.ObjectType{AttrTypes: boardColumnAttrTypes}), fmt.Errorf("%s", d.Errors()[0].Detail())
	}
	return current.Columns, nil
}

// write PUTs the planned columns and records the settled result as state. prior
// is the columns list the ids of continuing columns are taken from. When keep is
// set, the plan is saved as state as soon as the service has accepted the write,
// before the wait, so that a failed wait still leaves the resource tracked with
// its record of the prior columns.
func (r *BoardColumnsResource) write(ctx context.Context, model *boardColumnsModel, prior types.List, state *tfsdk.State, diags *diag.Diagnostics, verb string, keep bool) {
	body, d := boardColumnsExpand(ctx, model.Columns, prior)
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	written, err := r.client.WorkClient.UpdateBoardColumns(ctx, azwork.UpdateBoardColumnsArgs{
		Project:      model.ProjectID.ValueStringPointer(),
		Team:         model.TeamID.ValueStringPointer(),
		Board:        model.Board.ValueStringPointer(),
		BoardColumns: &body,
	})
	if err != nil {
		diags.AddError("Error "+verb+" board columns", err.Error())
		return
	}
	if keep {
		provisional := *model
		provisional.ID = types.StringValue(boardColumnsID(model.ProjectID.ValueString(), model.TeamID.ValueString(), model.Board.ValueString()))
		diags.Append(adoption.Keep(ctx, state, &provisional)...)
		if diags.HasError() {
			return
		}
	}
	settled, settleErr := r.settle(ctx, model, body, written)
	if settled == nil {
		diags.AddError("Error "+verb+" board columns", settleErr.Error())
		return
	}
	diags.Append(boardColumnsFlatten(ctx, *settled, model.Columns, model)...)
	if diags.HasError() {
		return
	}
	model.ID = types.StringValue(boardColumnsID(model.ProjectID.ValueString(), model.TeamID.ValueString(), model.Board.ValueString()))
	// The write happened: record the state before reporting a failure to settle,
	// so the resource is tainted by the error and not leaked.
	diags.Append(state.Set(ctx, model)...)
	if settleErr != nil {
		diags.AddError("Error reading board columns after "+verb, settleErr.Error())
	}
}

func (r *BoardColumnsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model boardColumnsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := r.client.WorkClient.GetBoardColumns(ctx, azwork.GetBoardColumnsArgs{
		Project: model.ProjectID.ValueStringPointer(),
		Team:    model.TeamID.ValueStringPointer(),
		Board:   model.Board.ValueStringPointer(),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading board columns", err.Error())
		return
	}
	// A team deleted in a live project can be answered with an empty body
	// instead of an error: the columns of a team that is gone are gone.
	if got == nil || len(*got) == 0 {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(boardColumnsFlatten(ctx, *got, model.Columns, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// Delete puts the columns the board had back, as recorded when the resource first
// managed them, and reads them back: a board always has columns, so there is no
// empty state. A resource that was imported has no record and leaves the columns as
// they are. A recorded column cannot be restored when the service refuses the set
// (for example a column that now holds work items): the error says so.
func (r *BoardColumnsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model boardColumnsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.restore(ctx, req.Private, &model)...)
}

// ImportState accepts "<project_id>/<team_id>/<board>". Read fills in every other attribute.
func (r *BoardColumnsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, teamID, board, err := boardColumnsParseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("team_id"), teamID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("board"), board)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), boardColumnsID(projectID, teamID, board))...)
}

// settle returns the columns a write produced, ready to become state. The
// write's own response is used when it shows what was asked for; otherwise the
// columns are read until they do. On timeout it returns the last answer seen
// (nil when none was) with an error.
func (r *BoardColumnsResource) settle(ctx context.Context, model *boardColumnsModel, want []azwork.BoardColumn, written *[]azwork.BoardColumn) (*[]azwork.BoardColumn, error) {
	if written != nil && boardColumnsSatisfied(want, *written) {
		return written, nil
	}
	last := written
	got, err := retry.UntilValue(ctx, retry.Options{
		What:     "the columns to show the written values",
		Timeout:  boardColumnsPollTimeout,
		Interval: boardColumnsPollInterval,
	}, func(ctx context.Context) (*[]azwork.BoardColumn, bool, error) {
		got, err := r.client.WorkClient.GetBoardColumns(ctx, azwork.GetBoardColumnsArgs{
			Project: model.ProjectID.ValueStringPointer(),
			Team:    model.TeamID.ValueStringPointer(),
			Board:   model.Board.ValueStringPointer(),
		})
		if err != nil {
			return last, false, err
		}
		if got != nil {
			last = got
		}
		return got, got != nil && boardColumnsSatisfied(want, *got), nil
	})
	if err != nil {
		return last, retry.Describe(err, func(timeout *retry.TimeoutError) string {
			return fmt.Sprintf("the columns did not show the written values within %s", timeout.Timeout)
		})
	}
	return got, nil
}
