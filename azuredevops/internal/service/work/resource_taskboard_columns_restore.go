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

// taskboardColumnsPriorKey names the private state entry that records the
// columns a team's taskboard had when the resource first managed them.
const taskboardColumnsPriorKey = "taskboard_columns_prior"

// errTaskboardColumnsGone is what a read of a team that no longer exists
// answers in a live project: an empty body instead of an error.
var errTaskboardColumnsGone = errors.New("the taskboard has no columns: its team is gone")

// taskboardColumnsRecordable turns the columns the service answers into the
// body that writes them back: id, name, order and mappings of each column.
func taskboardColumnsRecordable(got *azwork.TaskboardColumns) ([]azwork.UpdateTaskboardColumn, error) {
	if got == nil || got.Columns == nil {
		return nil, errTaskboardColumnsGone
	}
	out := make([]azwork.UpdateTaskboardColumn, 0, len(*got.Columns))
	for _, c := range *got.Columns {
		col := azwork.UpdateTaskboardColumn{Id: c.Id, Name: c.Name, Order: c.Order}
		mappings := []azwork.TaskboardColumnMapping{}
		if c.Mappings != nil {
			for _, m := range *c.Mappings {
				mappings = append(mappings, azwork.TaskboardColumnMapping(m))
			}
		}
		col.Mappings = &mappings
		out = append(out, col)
	}
	return out, nil
}

// taskboardColumnsRestorePlan says how to put the recorded columns of one team back.
func (r *TaskboardColumnsResource) restorePlan(project, team string) adoption.Plan[[]azwork.UpdateTaskboardColumn] {
	return adoption.Plan[[]azwork.UpdateTaskboardColumn]{
		What: fmt.Sprintf("taskboard columns of team %q", team),
		Key:  taskboardColumnsPriorKey,
		Put: func(ctx context.Context, recorded []azwork.UpdateTaskboardColumn) error {
			// The write that adopted the columns gave them new identities, and the
			// service refuses the id of a column it no longer has: a recorded
			// column keeps its id only while the team still holds it.
			current, err := r.client.WorkClient.GetColumns(ctx, azwork.GetColumnsArgs{Project: &project, Team: &team})
			if err != nil {
				return err
			}
			body := taskboardColumnsKnownIDs(recorded, current)
			_, err = r.client.WorkClient.UpdateColumns(ctx, azwork.UpdateColumnsArgs{
				Project:       &project,
				Team:          &team,
				UpdateColumns: &body,
			})
			return err
		},
		Get: func(ctx context.Context) ([]azwork.UpdateTaskboardColumn, error) {
			got, err := r.client.WorkClient.GetColumns(ctx, azwork.GetColumnsArgs{Project: &project, Team: &team})
			if err != nil {
				return nil, err
			}
			return taskboardColumnsRecordable(got)
		},
		Matches: func(want, got []azwork.UpdateTaskboardColumn) bool {
			return taskboardColumnsSatisfied(want, &azwork.TaskboardColumns{Columns: taskboardColumnsShown(got)})
		},
		Gone:     func(err error) bool { return utils.ResponseWasNotFound(err) || errors.Is(err, errTaskboardColumnsGone) },
		Timeout:  taskboardColumnsPollTimeout,
		Interval: taskboardColumnsPollInterval,
	}
}

// taskboardColumnsKnownIDs returns a copy of the recorded columns that carries
// the id of a column only when the team still holds a column with that id.
func taskboardColumnsKnownIDs(recorded []azwork.UpdateTaskboardColumn, current *azwork.TaskboardColumns) []azwork.UpdateTaskboardColumn {
	held := map[string]bool{}
	if current != nil && current.Columns != nil {
		for _, c := range *current.Columns {
			if c.Id != nil {
				held[c.Id.String()] = true
			}
		}
	}
	out := make([]azwork.UpdateTaskboardColumn, len(recorded))
	for i, c := range recorded {
		if c.Id != nil && !held[c.Id.String()] {
			c.Id = nil
		}
		out[i] = c
	}
	return out
}

// taskboardColumnsShown is the inverse of taskboardColumnsRecordable, so a read
// can be compared with the recorded columns by taskboardColumnsSatisfied.
func taskboardColumnsShown(cols []azwork.UpdateTaskboardColumn) *[]azwork.TaskboardColumn {
	out := make([]azwork.TaskboardColumn, 0, len(cols))
	for _, c := range cols {
		col := azwork.TaskboardColumn{Id: c.Id, Name: c.Name, Order: c.Order}
		mappings := []azwork.ITaskboardColumnMapping{}
		if c.Mappings != nil {
			for _, m := range *c.Mappings {
				mappings = append(mappings, azwork.ITaskboardColumnMapping(m))
			}
		}
		col.Mappings = &mappings
		out = append(out, col)
	}
	return &out
}

// restore puts the recorded columns back (see adoption.Restore).
func (r *TaskboardColumnsResource) restore(ctx context.Context, private adoption.Store, project, team string) diag.Diagnostics {
	return adoption.Restore(ctx, private, r.restorePlan(project, team))
}
