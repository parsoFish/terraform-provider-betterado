package work

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"

	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
)

// boardColumnsPriorKey names the private state entry that records the columns a
// board had when the resource first managed them.
const boardColumnsPriorKey = "board_columns_prior"

// errBoardColumnsGone is what a read of a team that no longer exists answers in
// a live project: an empty body instead of an error.
var errBoardColumnsGone = errors.New("the board has no columns: its team is gone")

// boardColumnsRead reads the columns of the board as the service answers them.
func (r *BoardColumnsResource) readColumns(ctx context.Context, model *boardColumnsModel) ([]azwork.BoardColumn, error) {
	got, err := r.client.WorkClient.GetBoardColumns(ctx, azwork.GetBoardColumnsArgs{
		Project: model.ProjectID.ValueStringPointer(),
		Team:    model.TeamID.ValueStringPointer(),
		Board:   model.Board.ValueStringPointer(),
	})
	if err != nil {
		return nil, err
	}
	if got == nil {
		return nil, nil
	}
	return *got, nil
}

// boardColumnsRestorePlan says how to put the recorded columns of one board back.
func (r *BoardColumnsResource) restorePlan(model *boardColumnsModel) adoption.Plan[[]azwork.BoardColumn] {
	return adoption.Plan[[]azwork.BoardColumn]{
		What: fmt.Sprintf("columns of board %q of team %q", model.Board.ValueString(), model.TeamID.ValueString()),
		Key:  boardColumnsPriorKey,
		Put: func(ctx context.Context, recorded []azwork.BoardColumn) error {
			_, err := r.client.WorkClient.UpdateBoardColumns(ctx, azwork.UpdateBoardColumnsArgs{
				Project:      model.ProjectID.ValueStringPointer(),
				Team:         model.TeamID.ValueStringPointer(),
				Board:        model.Board.ValueStringPointer(),
				BoardColumns: &recorded,
			})
			return err
		},
		Get: func(ctx context.Context) ([]azwork.BoardColumn, error) {
			got, err := r.readColumns(ctx, model)
			if err != nil {
				return nil, err
			}
			if len(got) == 0 {
				return nil, errBoardColumnsGone
			}
			return got, nil
		},
		Matches:  boardColumnsSatisfied,
		Gone:     func(err error) bool { return utils.ResponseWasNotFound(err) || errors.Is(err, errBoardColumnsGone) },
		Timeout:  boardColumnsPollTimeout,
		Interval: boardColumnsPollInterval,
	}
}

// restore puts the recorded columns back (see adoption.Restore).
func (r *BoardColumnsResource) restore(ctx context.Context, private adoption.Store, model *boardColumnsModel) diag.Diagnostics {
	return adoption.Restore(ctx, private, r.restorePlan(model))
}
