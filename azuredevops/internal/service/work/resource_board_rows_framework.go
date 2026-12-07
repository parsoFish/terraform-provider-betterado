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
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*BoardRowsResource)(nil)
	_ resource.ResourceWithConfigure   = (*BoardRowsResource)(nil)
	_ resource.ResourceWithImportState = (*BoardRowsResource)(nil)
)

// The rows API acknowledges a write before every replica serves it: a read
// straight after can still show the previous swimlanes. Create and Update build
// state from the write's own response and poll the read only when that
// response does not yet show what was asked for.
var (
	boardRowsPollInterval = 2 * time.Second
	boardRowsPollTimeout  = 90 * time.Second
)

// BoardRowsResource is the terraform-plugin-framework implementation of
// betterado_board_rows.
type BoardRowsResource struct {
	client *client.AggregatedClient
}

// NewBoardRowsResource returns a new resource.Resource for betterado_board_rows.
func NewBoardRowsResource() resource.Resource {
	return &BoardRowsResource{}
}

func (r *BoardRowsResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_board_rows"
}

func (r *BoardRowsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = boardRowsResourceSchema()
}

func (r *BoardRowsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *BoardRowsResource) getRows(ctx context.Context, model *boardRowsModel) (*[]azwork.BoardRow, error) {
	return r.client.WorkClient.GetBoardRows(ctx, azwork.GetBoardRowsArgs{
		Project: model.ProjectID.ValueStringPointer(),
		Team:    model.TeamID.ValueStringPointer(),
		Board:   model.Board.ValueStringPointer(),
	})
}

func (r *BoardRowsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan boardRowsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// A board's swimlanes exist before Terraform manages them: continue the
	// live lanes so a lane that is kept keeps its identity (and its cards).
	prior, err := r.currentRows(ctx, &plan)
	if err != nil {
		resp.Diagnostics.AddError("Error reading board rows before creating", err.Error())
		return
	}
	r.write(ctx, &plan, prior, &resp.State, &resp.Diagnostics, "creating")
}

func (r *BoardRowsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state boardRowsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.write(ctx, &plan, state.Rows, &resp.State, &resp.Diagnostics, "updating")
}

// currentRows reads the live rows of the board as a `rows` list, the prior set
// the first write continues from.
func (r *BoardRowsResource) currentRows(ctx context.Context, model *boardRowsModel) (types.List, error) {
	got, err := r.getRows(ctx, model)
	if err != nil {
		return boardRowsNullList(), err
	}
	var current boardRowsModel
	if got != nil {
		if d := boardRowsFlatten(ctx, *got, boardRowsNullList(), &current); d.HasError() {
			return boardRowsNullList(), fmt.Errorf("%s", d.Errors()[0].Detail())
		}
	}
	return current.Rows, nil
}

// write PUTs the planned rows and records the settled result as state. prior is
// the rows list the ids of continuing lanes are taken from.
func (r *BoardRowsResource) write(ctx context.Context, model *boardRowsModel, prior types.List, state *tfsdk.State, diags *diag.Diagnostics, verb string) {
	body, d := boardRowsExpand(ctx, model.Rows, prior)
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	written, err := r.client.WorkClient.UpdateBoardRows(ctx, azwork.UpdateBoardRowsArgs{
		Project:   model.ProjectID.ValueStringPointer(),
		Team:      model.TeamID.ValueStringPointer(),
		Board:     model.Board.ValueStringPointer(),
		BoardRows: &body,
	})
	if err != nil {
		diags.AddError("Error "+verb+" board rows", err.Error())
		return
	}
	settled, settleErr := r.settle(ctx, model, body, written)
	if settled == nil {
		diags.AddError("Error "+verb+" board rows", settleErr.Error())
		return
	}
	diags.Append(boardRowsFlatten(ctx, *settled, model.Rows, model)...)
	if diags.HasError() {
		return
	}
	model.ID = types.StringValue(boardRowsID(model.ProjectID.ValueString(), model.TeamID.ValueString(), model.Board.ValueString()))
	// The write happened: record the state before reporting a failure to settle,
	// so the resource is tainted by the error and not leaked.
	diags.Append(state.Set(ctx, model)...)
	if settleErr != nil {
		diags.AddError("Error reading board rows after "+verb, settleErr.Error())
	}
}

func (r *BoardRowsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model boardRowsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := r.getRows(ctx, &model)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading board rows", err.Error())
		return
	}
	// A team deleted in a live project can be answered with an empty body
	// instead of an error: the rows of a team that is gone are gone. A board
	// that exists always has its default lane.
	if got == nil || len(*got) == 0 {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(boardRowsFlatten(ctx, *got, model.Rows, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// Delete removes every named swimlane by writing the default lane alone: the
// API has no delete route. A board or team that is already gone is not an
// error.
func (r *BoardRowsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model boardRowsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	defaultLane := boardRowsDefaultLaneID
	_, err := r.client.WorkClient.UpdateBoardRows(ctx, azwork.UpdateBoardRowsArgs{
		Project:   model.ProjectID.ValueStringPointer(),
		Team:      model.TeamID.ValueStringPointer(),
		Board:     model.Board.ValueStringPointer(),
		BoardRows: &[]azwork.BoardRow{{Id: &defaultLane}},
	})
	if err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Error removing board rows", err.Error())
	}
}

// ImportState accepts "<project_id>/<team_id>/<board>". Read fills in every other attribute.
func (r *BoardRowsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, teamID, board, err := boardRowsParseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("team_id"), teamID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("board"), board)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), boardRowsID(projectID, teamID, board))...)
}

// settle returns the rows a write produced, ready to become state. The write's
// own response is used when it shows what was asked for; otherwise the rows are
// read until they do. On timeout it returns the last answer seen (nil when none
// was) with an error.
func (r *BoardRowsResource) settle(ctx context.Context, model *boardRowsModel, want []azwork.BoardRow, written *[]azwork.BoardRow) (*[]azwork.BoardRow, error) {
	if written != nil && boardRowsSatisfied(want, *written) {
		return written, nil
	}
	last := written
	deadline := time.Now().Add(boardRowsPollTimeout)
	for {
		got, err := r.getRows(ctx, model)
		if err != nil {
			return last, err
		}
		if got != nil && boardRowsSatisfied(want, *got) {
			return got, nil
		}
		if got != nil {
			last = got
		}
		if time.Now().After(deadline) {
			return last, fmt.Errorf("the rows did not show the written values within %s", boardRowsPollTimeout)
		}
		select {
		case <-ctx.Done():
			return last, ctx.Err()
		case <-time.After(boardRowsPollInterval):
		}
	}
}
