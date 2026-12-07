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

// boardRowsModel is the state model shared by the betterado_board_rows
// resource and data source.
type boardRowsModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	TeamID    types.String `tfsdk:"team_id"`
	Board     types.String `tfsdk:"board"`
	Rows      types.List   `tfsdk:"rows"`
}

// boardRowModel is one element of `rows`: one swimlane. The default lane has
// the empty GUID for an id and no name.
type boardRowModel struct {
	ID    types.String `tfsdk:"id"`
	Name  types.String `tfsdk:"name"`
	Color types.String `tfsdk:"color"`
}

var boardRowAttrTypes = map[string]attr.Type{
	"id":    types.StringType,
	"name":  types.StringType,
	"color": types.StringType,
}

// boardRowsDefaultLaneID is the id the service gives the default swimlane.
var boardRowsDefaultLaneID = uuid.UUID{}

// boardRowsID is the resource id and the import id.
func boardRowsID(projectID, teamID, board string) string {
	return projectID + "/" + teamID + "/" + board
}

// boardRowsParseImportID splits "<project_id>/<team_id>/<board>" and validates
// the two UUIDs. The board is the name or the id of the board.
func boardRowsParseImportID(id string) (projectID, teamID, board string, err error) {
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

func boardRowsKnown(s types.String) bool {
	return !s.IsNull() && !s.IsUnknown()
}

// boardRowsElements reads a `rows` list into its element models.
func boardRowsElements(ctx context.Context, rows types.List) ([]boardRowModel, diag.Diagnostics) {
	if rows.IsNull() || rows.IsUnknown() {
		return nil, nil
	}
	var out []boardRowModel
	diags := rows.ElementsAs(ctx, &out, false)
	return out, diags
}

// boardRowsNullList is a `rows` list with no value.
func boardRowsNullList() types.List {
	return types.ListNull(types.ObjectType{AttrTypes: boardRowAttrTypes})
}

// boardRowsExpand turns the planned `rows` into the PUT body. The default lane
// (a row with no name) is sent with its fixed id. A named lane keeps the id of
// the prior lane it continues, so renaming a lane does not replace it and the
// cards in it stay: a planned lane continues the prior lane of the same name,
// or failing that the unclaimed named prior lane at the same position. A lane
// that continues none is sent without an id and created.
func boardRowsExpand(ctx context.Context, planned, prior types.List) ([]azwork.BoardRow, diag.Diagnostics) {
	out := []azwork.BoardRow{}
	rows, diags := boardRowsElements(ctx, planned)
	if diags.HasError() {
		return nil, diags
	}
	priorRows, d := boardRowsElements(ctx, prior)
	diags.Append(d...)
	ids := boardRowsContinuedIDs(rows, priorRows)
	for i, r := range rows {
		body := azwork.BoardRow{}
		if boardRowsKnown(r.Name) {
			name := r.Name.ValueString()
			body.Name = &name
		} else {
			id := boardRowsDefaultLaneID
			body.Id = &id
		}
		if id, ok := ids[i]; ok {
			body.Id = &id
		}
		if boardRowsKnown(r.Color) {
			color := r.Color.ValueString()
			body.Color = &color
		}
		out = append(out, body)
	}
	return out, diags
}

// boardRowsContinuedIDs maps the index of each planned named lane that
// continues a prior named lane to that lane's id.
func boardRowsContinuedIDs(planned, prior []boardRowModel) map[int]uuid.UUID {
	ids := map[int]uuid.UUID{}
	claimed := map[int]bool{}
	priorID := func(j int) (uuid.UUID, bool) {
		if !boardRowsKnown(prior[j].ID) || !boardRowsKnown(prior[j].Name) {
			return uuid.UUID{}, false
		}
		id, err := uuid.Parse(prior[j].ID.ValueString())
		return id, err == nil
	}
	for i, r := range planned {
		if !boardRowsKnown(r.Name) {
			continue
		}
		for j, p := range prior {
			if claimed[j] || !boardRowsKnown(p.Name) || p.Name.ValueString() != r.Name.ValueString() {
				continue
			}
			if id, ok := priorID(j); ok {
				ids[i], claimed[j] = id, true
				break
			}
		}
	}
	for i, r := range planned {
		if _, done := ids[i]; done || !boardRowsKnown(r.Name) || i >= len(prior) || claimed[i] {
			continue
		}
		if id, ok := priorID(i); ok {
			ids[i], claimed[i] = id, true
		}
	}
	return ids
}

// boardRowsFlatten writes an API answer into model. ref is the rows list the
// answer is reconciled with (the plan after a write, the state on a read): a
// colour that differs from the reference only in letter case stays as the
// reference has it.
func boardRowsFlatten(ctx context.Context, got []azwork.BoardRow, ref types.List, model *boardRowsModel) diag.Diagnostics {
	refRows, diags := boardRowsElements(ctx, ref)
	elems := make([]attr.Value, 0, len(got))
	for i, r := range got {
		var rr *boardRowModel
		if i < len(refRows) {
			rr = &refRows[i]
		}
		obj, d := types.ObjectValue(boardRowAttrTypes, boardRowValues(r, rr))
		diags.Append(d...)
		elems = append(elems, obj)
	}
	list, d := types.ListValue(types.ObjectType{AttrTypes: boardRowAttrTypes}, elems)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	model.Rows = list
	return diags
}

func boardRowValues(r azwork.BoardRow, ref *boardRowModel) map[string]attr.Value {
	id := types.StringNull()
	if r.Id != nil {
		id = types.StringValue(r.Id.String())
	}
	color := types.StringPointerValue(r.Color)
	if ref != nil && r.Color != nil && boardRowsKnown(ref.Color) && strings.EqualFold(ref.Color.ValueString(), *r.Color) {
		color = ref.Color
	}
	name := types.StringPointerValue(r.Name)
	if r.Name != nil && *r.Name == "" {
		name = types.StringNull()
	}
	return map[string]attr.Value{
		"id":    id,
		"name":  name,
		"color": color,
	}
}

// boardRowsSatisfied reports whether got shows what a write asked for: the same
// lanes in the same sequence (the default lane is the one with no name) and,
// for every lane the write gave a colour, that colour.
func boardRowsSatisfied(want, got []azwork.BoardRow) bool {
	if len(want) != len(got) {
		return false
	}
	for i, w := range want {
		g := got[i]
		if boardRowsDerefString(w.Name) != boardRowsDerefString(g.Name) {
			return false
		}
		if w.Color != nil && !strings.EqualFold(*w.Color, boardRowsDerefString(g.Color)) {
			return false
		}
	}
	return true
}

func boardRowsDerefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
