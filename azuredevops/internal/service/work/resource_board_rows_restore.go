package work

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
)

// boardRowsPriorKey names the private state entry that records the swimlanes a
// board had when the resource first managed them.
const boardRowsPriorKey = "board_rows_prior"

// errBoardRowsGone is what a read of a team that no longer exists answers in a
// live project: an empty body instead of an error. A board that exists always
// has its default lane.
var errBoardRowsGone = errors.New("the board has no rows: its team is gone")

// boardRowsRestorePlan says how to put the recorded swimlanes of one board back.
func (r *BoardRowsResource) restorePlan(model *boardRowsModel) adoption.Plan[[]azwork.BoardRow] {
	return adoption.Plan[[]azwork.BoardRow]{
		What: fmt.Sprintf("swimlanes of board %q of team %q", model.Board.ValueString(), model.TeamID.ValueString()),
		Key:  boardRowsPriorKey,
		Put: func(ctx context.Context, recorded []azwork.BoardRow) error {
			// The service refuses the id of a lane the board no longer holds (a lane
			// the configuration removed): a recorded lane keeps its id only while the
			// board still has it, and is re-created otherwise.
			current, err := r.getRows(ctx, model)
			if err != nil {
				return err
			}
			body := boardRowsKnownIDs(recorded, current)
			_, err = r.client.WorkClient.UpdateBoardRows(ctx, azwork.UpdateBoardRowsArgs{
				Project:   model.ProjectID.ValueStringPointer(),
				Team:      model.TeamID.ValueStringPointer(),
				Board:     model.Board.ValueStringPointer(),
				BoardRows: &body,
			})
			return err
		},
		Get: func(ctx context.Context) ([]azwork.BoardRow, error) {
			got, err := r.getRows(ctx, model)
			if err != nil {
				return nil, err
			}
			if got == nil || len(*got) == 0 {
				return nil, errBoardRowsGone
			}
			return *got, nil
		},
		Matches:  boardRowsSatisfied,
		Gone:     func(err error) bool { return utils.ResponseWasNotFound(err) || errors.Is(err, errBoardRowsGone) },
		Timeout:  boardRowsPollTimeout,
		Interval: boardRowsPollInterval,
	}
}

// restore puts the recorded swimlanes back (see adoption.Restore).
func (r *BoardRowsResource) restore(ctx context.Context, private adoption.Store, model *boardRowsModel) diag.Diagnostics {
	return adoption.Restore(ctx, private, r.restorePlan(model))
}

// boardRowsKnownIDs returns a copy of the recorded lanes that carries the id of a
// lane only when the board still holds a lane with that id.
func boardRowsKnownIDs(recorded []azwork.BoardRow, current *[]azwork.BoardRow) []azwork.BoardRow {
	held := map[string]bool{}
	if current != nil {
		for _, r := range *current {
			if r.Id != nil {
				held[r.Id.String()] = true
			}
		}
	}
	out := make([]azwork.BoardRow, len(recorded))
	for i, r := range recorded {
		if r.Id != nil && !held[r.Id.String()] {
			r.Id = nil
		}
		out[i] = r
	}
	return out
}
