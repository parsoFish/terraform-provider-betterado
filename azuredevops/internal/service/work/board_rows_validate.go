package work

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// boardRowsLayoutValidator rejects a swimlane set the service cannot hold: a
// board has exactly one default lane (the row with no name) and every other
// lane has its own name.
type boardRowsLayoutValidator struct{}

var _ validator.List = boardRowsLayoutValidator{}

func (boardRowsLayoutValidator) Description(_ context.Context) string {
	return "exactly one row (the default lane) has no name, and the named rows have distinct names"
}

func (v boardRowsLayoutValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (boardRowsLayoutValidator) ValidateList(ctx context.Context, req validator.ListRequest, resp *validator.ListResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	rows, diags := boardRowsElements(ctx, req.ConfigValue)
	resp.Diagnostics.Append(diags...)
	if diags.HasError() {
		return
	}
	for _, msg := range boardRowsLayoutProblems(rows) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid board rows", msg)
	}
}

// boardRowsLayoutProblems lists what is wrong with a planned row set; an
// unknown name is not judged (it is only known at apply time).
func boardRowsLayoutProblems(rows []boardRowModel) []string {
	var problems []string
	defaults, unknown := 0, 0
	seen := map[string]bool{}
	for i, r := range rows {
		if r.Name.IsUnknown() {
			unknown++
			continue
		}
		if r.Name.IsNull() {
			defaults++
			continue
		}
		name := r.Name.ValueString()
		if seen[name] {
			problems = append(problems, fmt.Sprintf("rows[%d] repeats the name %q; swimlane names must be distinct", i, name))
		}
		seen[name] = true
	}
	if defaults > 1 {
		problems = append(problems, fmt.Sprintf("only the default lane has no name, but %d rows have none", defaults))
	}
	if defaults == 0 && unknown == 0 && len(rows) > 0 {
		problems = append(problems, "the default lane is missing: include one row with no name")
	}
	return problems
}
