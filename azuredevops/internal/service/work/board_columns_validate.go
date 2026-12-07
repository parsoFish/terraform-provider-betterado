package work

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
)

// boardColumnsLayoutValidator rejects a column set the service cannot hold: a
// board has exactly one incoming column, which comes first, and exactly one
// outgoing column, which comes last, with in-progress columns between them; only
// an in-progress column can be split into doing and done.
type boardColumnsLayoutValidator struct{}

var _ validator.List = boardColumnsLayoutValidator{}

func (boardColumnsLayoutValidator) Description(_ context.Context) string {
	return "the first column must be of type incoming, the last of type outgoing, every other of type inProgress; only an inProgress column can be split"
}

func (v boardColumnsLayoutValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (boardColumnsLayoutValidator) ValidateList(ctx context.Context, req validator.ListRequest, resp *validator.ListResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	cols, diags := boardColumnsElements(ctx, req.ConfigValue)
	resp.Diagnostics.Append(diags...)
	if diags.HasError() {
		return
	}
	for _, msg := range boardColumnsLayoutProblems(cols) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid board columns", msg)
	}
}

// boardColumnsLayoutProblems lists what is wrong with a set of columns. A column
// whose type is not yet known (an expression resolved at apply) is not judged.
func boardColumnsLayoutProblems(cols []boardColumnModel) []string {
	var problems []string
	if len(cols) < 2 {
		return []string{fmt.Sprintf("a board needs at least an incoming and an outgoing column, got %d column(s)", len(cols))}
	}
	last := len(cols) - 1
	for i, c := range cols {
		if !boardColumnsKnown(c.ColumnType) {
			continue
		}
		got := azwork.BoardColumnType(c.ColumnType.ValueString())
		want := azwork.BoardColumnTypeValues.InProgress
		switch i {
		case 0:
			want = azwork.BoardColumnTypeValues.Incoming
		case last:
			want = azwork.BoardColumnTypeValues.Outgoing
		}
		if got != want {
			problems = append(problems, fmt.Sprintf("column %d (%q) is of type %q, want %q: the first column is incoming, the last outgoing, the rest inProgress",
				i, c.Name.ValueString(), got, want))
		}
		if got != azwork.BoardColumnTypeValues.InProgress && boardColumnsSplitSet(c.IsSplit) {
			problems = append(problems, fmt.Sprintf("column %d (%q) of type %q cannot be split: only inProgress columns can", i, c.Name.ValueString(), got))
		}
	}
	return problems
}

func boardColumnsSplitSet(b types.Bool) bool {
	return !b.IsNull() && !b.IsUnknown() && b.ValueBool()
}
