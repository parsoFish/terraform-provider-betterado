package work

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
)

// boardColumnsModel is the state model shared by the betterado_board_columns
// resource and data source.
type boardColumnsModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	TeamID    types.String `tfsdk:"team_id"`
	Board     types.String `tfsdk:"board"`
	Columns   types.List   `tfsdk:"columns"`
}

// boardColumnModel is one element of `columns`.
type boardColumnModel struct {
	ID            types.String `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	ColumnType    types.String `tfsdk:"column_type"`
	ItemLimit     types.Int64  `tfsdk:"item_limit"`
	IsSplit       types.Bool   `tfsdk:"is_split"`
	Description   types.String `tfsdk:"description"`
	StateMappings types.Map    `tfsdk:"state_mappings"`
}

var boardColumnAttrTypes = map[string]attr.Type{
	"id":             types.StringType,
	"name":           types.StringType,
	"column_type":    types.StringType,
	"item_limit":     types.Int64Type,
	"is_split":       types.BoolType,
	"description":    types.StringType,
	"state_mappings": types.MapType{ElemType: types.StringType},
}

// boardColumnsID is the resource id and the import id.
func boardColumnsID(projectID, teamID, board string) string {
	return projectID + "/" + teamID + "/" + board
}

// boardColumnsParseImportID splits "<project_id>/<team_id>/<board>" and
// validates the two UUIDs. The board is the name or the id of the board.
func boardColumnsParseImportID(id string) (projectID, teamID, board string, err error) {
	parts := strings.Split(strings.TrimSpace(id), "/")
	if len(parts) != 3 || parts[2] == "" {
		return "", "", "", fmt.Errorf("expected \"<project_id>/<team_id>/<board>\", got %q", id)
	}
	for i, name := range []string{"project_id", "team_id"} {
		if _, perr := uuid.Parse(parts[i]); perr != nil {
			return "", "", "", fmt.Errorf("%s %q is not a valid UUID: %w", name, parts[i], perr)
		}
	}
	return parts[0], parts[1], parts[2], nil
}

// boardColumnsElements reads a `columns` list into its element models.
func boardColumnsElements(ctx context.Context, columns types.List) ([]boardColumnModel, diag.Diagnostics) {
	if columns.IsNull() || columns.IsUnknown() {
		return nil, nil
	}
	var cols []boardColumnModel
	diags := columns.ElementsAs(ctx, &cols, false)
	return cols, diags
}

// boardColumnsExpand turns the planned `columns` into the PUT body. A column
// keeps the id of the prior column it continues, so renaming a column does not
// replace it: a planned column continues the prior column of the same name, or
// failing that the unclaimed prior column at the same position and of the same
// type. A column that continues none is sent without an id and created.
func boardColumnsExpand(ctx context.Context, planned, prior types.List) ([]azwork.BoardColumn, diag.Diagnostics) {
	out := []azwork.BoardColumn{}
	cols, diags := boardColumnsElements(ctx, planned)
	if diags.HasError() {
		return nil, diags
	}
	priorCols, d := boardColumnsElements(ctx, prior)
	diags.Append(d...)
	ids := boardColumnsContinuedIDs(cols, priorCols)
	for i, c := range cols {
		name := c.Name.ValueString()
		body := azwork.BoardColumn{Name: &name}
		if id, ok := ids[i]; ok {
			body.Id = &id
		}
		if boardColumnsKnown(c.ColumnType) {
			ct := azwork.BoardColumnType(c.ColumnType.ValueString())
			body.ColumnType = &ct
		}
		if !c.ItemLimit.IsNull() && !c.ItemLimit.IsUnknown() {
			limit := int(c.ItemLimit.ValueInt64())
			body.ItemLimit = &limit
		}
		if !c.IsSplit.IsNull() && !c.IsSplit.IsUnknown() {
			split := c.IsSplit.ValueBool()
			body.IsSplit = &split
		}
		if boardColumnsKnown(c.Description) {
			desc := c.Description.ValueString()
			body.Description = &desc
		}
		mappings := map[string]string{}
		if !c.StateMappings.IsNull() && !c.StateMappings.IsUnknown() {
			diags.Append(c.StateMappings.ElementsAs(ctx, &mappings, false)...)
		}
		body.StateMappings = &mappings
		out = append(out, body)
	}
	return out, diags
}

// boardColumnsKnown reports whether a string attribute carries a configured or planned value.
func boardColumnsKnown(s types.String) bool {
	return !s.IsNull() && !s.IsUnknown()
}

// boardColumnsContinuedIDs maps the index of each planned column that continues
// a prior column to that column's id.
func boardColumnsContinuedIDs(planned, prior []boardColumnModel) map[int]uuid.UUID {
	ids := map[int]uuid.UUID{}
	claimed := map[int]bool{}
	priorID := func(j int) (uuid.UUID, bool) {
		if !boardColumnsKnown(prior[j].ID) {
			return uuid.UUID{}, false
		}
		id, err := uuid.Parse(prior[j].ID.ValueString())
		return id, err == nil
	}
	for i, c := range planned {
		for j, p := range prior {
			if claimed[j] || !boardColumnsKnown(p.Name) || p.Name.ValueString() != c.Name.ValueString() {
				continue
			}
			if id, ok := priorID(j); ok {
				ids[i], claimed[j] = id, true
				break
			}
		}
	}
	for i, c := range planned {
		if _, done := ids[i]; done || i >= len(prior) || claimed[i] {
			continue
		}
		if !boardColumnsKnown(c.ColumnType) || !boardColumnsKnown(prior[i].ColumnType) || c.ColumnType.ValueString() != prior[i].ColumnType.ValueString() {
			continue
		}
		if id, ok := priorID(i); ok {
			ids[i], claimed[i] = id, true
		}
	}
	return ids
}

// boardColumnsFlatten writes an API answer into model. ref is the columns list
// the answer is reconciled with (the plan after a write, the state on a read):
// the service omits isSplit and description on some column types, and a value
// that reference holds at its zero value (false, "") stays as it is.
func boardColumnsFlatten(ctx context.Context, got []azwork.BoardColumn, ref types.List, model *boardColumnsModel) diag.Diagnostics {
	refCols, diags := boardColumnsElements(ctx, ref)
	elems := make([]attr.Value, 0, len(got))
	for i, c := range got {
		var r *boardColumnModel
		if i < len(refCols) {
			r = &refCols[i]
		}
		obj, d := types.ObjectValue(boardColumnAttrTypes, boardColumnValues(c, r))
		diags.Append(d...)
		elems = append(elems, obj)
	}
	list, d := types.ListValue(types.ObjectType{AttrTypes: boardColumnAttrTypes}, elems)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	model.Columns = list
	return diags
}

func boardColumnValues(c azwork.BoardColumn, ref *boardColumnModel) map[string]attr.Value {
	id := types.StringNull()
	if c.Id != nil {
		id = types.StringValue(c.Id.String())
	}
	columnType := types.StringNull()
	if c.ColumnType != nil {
		columnType = types.StringValue(string(*c.ColumnType))
	}
	limit := types.Int64Null()
	if c.ItemLimit != nil {
		limit = types.Int64Value(int64(*c.ItemLimit))
	}
	split := types.BoolPointerValue(c.IsSplit)
	desc := types.StringPointerValue(c.Description)
	if ref != nil {
		if c.IsSplit == nil && !ref.IsSplit.IsNull() && !ref.IsSplit.IsUnknown() && !ref.IsSplit.ValueBool() {
			split = types.BoolValue(false)
		}
		if c.Description == nil && boardColumnsKnown(ref.Description) && ref.Description.ValueString() == "" {
			desc = types.StringValue("")
		}
	}
	mappings := map[string]attr.Value{}
	if c.StateMappings != nil {
		for k, v := range *c.StateMappings {
			mappings[k] = types.StringValue(v)
		}
	}
	return map[string]attr.Value{
		"id":             id,
		"name":           types.StringPointerValue(c.Name),
		"column_type":    columnType,
		"item_limit":     limit,
		"is_split":       split,
		"description":    desc,
		"state_mappings": types.MapValueMust(types.StringType, mappings),
	}
}

// boardColumnsSatisfied reports whether got shows what a write asked for: the
// same column names and types in the same sequence, and for every column the
// item limit, split flag, description and state mappings the write set.
func boardColumnsSatisfied(want, got []azwork.BoardColumn) bool {
	if len(want) != len(got) {
		return false
	}
	for i, w := range want {
		g := got[i]
		if !boardColumnsSameString(w.Name, g.Name) {
			return false
		}
		if w.ColumnType != nil && (g.ColumnType == nil || *w.ColumnType != *g.ColumnType) {
			return false
		}
		if w.ItemLimit != nil && (g.ItemLimit == nil || *w.ItemLimit != *g.ItemLimit) {
			return false
		}
		if w.IsSplit != nil && *w.IsSplit != (g.IsSplit != nil && *g.IsSplit) {
			return false
		}
		if w.Description != nil && *w.Description != boardColumnsDerefString(g.Description) {
			return false
		}
		if !boardColumnsSameMappings(w.StateMappings, g.StateMappings) {
			return false
		}
	}
	return true
}

func boardColumnsSameString(a, b *string) bool {
	return a != nil && b != nil && *a == *b
}

func boardColumnsDerefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func boardColumnsSameMappings(want, got *map[string]string) bool {
	if want == nil {
		return true
	}
	w, g := *want, map[string]string{}
	if got != nil {
		g = *got
	}
	if len(w) != len(g) {
		return false
	}
	for k, v := range w {
		if gv, ok := g[k]; !ok || gv != v {
			return false
		}
	}
	return true
}
