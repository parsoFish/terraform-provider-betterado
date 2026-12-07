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

// taskboardColumnsModel is the state model shared by the
// betterado_taskboard_columns resource and data source.
type taskboardColumnsModel struct {
	ID                types.String `tfsdk:"id"`
	ProjectID         types.String `tfsdk:"project_id"`
	TeamID            types.String `tfsdk:"team_id"`
	Columns           types.List   `tfsdk:"columns"`
	IsCustomized      types.Bool   `tfsdk:"is_customized"`
	IsValid           types.Bool   `tfsdk:"is_valid"`
	ValidationMessage types.String `tfsdk:"validation_message"`
}

// taskboardColumnModel is one element of `columns`.
type taskboardColumnModel struct {
	ID       types.String `tfsdk:"id"`
	Name     types.String `tfsdk:"name"`
	Order    types.Int64  `tfsdk:"order"`
	Mappings types.Set    `tfsdk:"mappings"`
}

// taskboardColumnMappingModel is one element of `mappings`.
type taskboardColumnMappingModel struct {
	WorkItemType types.String `tfsdk:"work_item_type"`
	State        types.String `tfsdk:"state"`
}

var (
	taskboardColumnMappingAttrTypes = map[string]attr.Type{
		"work_item_type": types.StringType,
		"state":          types.StringType,
	}
	taskboardColumnAttrTypes = map[string]attr.Type{
		"id":    types.StringType,
		"name":  types.StringType,
		"order": types.Int64Type,
		"mappings": types.SetType{
			ElemType: types.ObjectType{AttrTypes: taskboardColumnMappingAttrTypes},
		},
	}
)

// taskboardColumnsID is the resource id and the import id.
func taskboardColumnsID(projectID, teamID string) string {
	return projectID + "/" + teamID
}

// taskboardColumnsParseImportID splits "<project_id>/<team_id>" and validates both UUIDs.
func taskboardColumnsParseImportID(id string) (projectID, teamID string, err error) {
	parts := strings.Split(strings.TrimSpace(id), "/")
	if len(parts) != 2 {
		return "", "", fmt.Errorf("expected \"<project_id>/<team_id>\", got %q", id)
	}
	for i, name := range []string{"project_id", "team_id"} {
		if _, perr := uuid.Parse(parts[i]); perr != nil {
			return "", "", fmt.Errorf("%s %q is not a valid UUID: %w", name, parts[i], perr)
		}
	}
	return parts[0], parts[1], nil
}

// taskboardColumnsExpand turns the planned `columns` into the PUT body. A column
// keeps the id it had in prior (matched by name) so an update does not replace
// it; a column with a new name is sent without an id and the service creates it.
func taskboardColumnsExpand(ctx context.Context, planned, prior types.List) ([]azwork.UpdateTaskboardColumn, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := []azwork.UpdateTaskboardColumn{}
	if planned.IsNull() || planned.IsUnknown() {
		return out, diags
	}
	var cols []taskboardColumnModel
	diags.Append(planned.ElementsAs(ctx, &cols, false)...)
	if diags.HasError() {
		return nil, diags
	}
	priorIDs, d := taskboardColumnsIDsByName(ctx, prior)
	diags.Append(d...)
	for _, c := range cols {
		name := c.Name.ValueString()
		body := azwork.UpdateTaskboardColumn{Name: &name}
		if id, ok := priorIDs[name]; ok {
			body.Id = &id
		}
		if !c.Order.IsNull() && !c.Order.IsUnknown() {
			order := int(c.Order.ValueInt64())
			body.Order = &order
		}
		mappings := []azwork.TaskboardColumnMapping{}
		if !c.Mappings.IsNull() && !c.Mappings.IsUnknown() {
			var ms []taskboardColumnMappingModel
			diags.Append(c.Mappings.ElementsAs(ctx, &ms, false)...)
			for _, m := range ms {
				wit, state := m.WorkItemType.ValueString(), m.State.ValueString()
				mappings = append(mappings, azwork.TaskboardColumnMapping{WorkItemType: &wit, State: &state})
			}
		}
		body.Mappings = &mappings
		out = append(out, body)
	}
	return out, diags
}

// taskboardColumnsIDsByName maps the column names of a `columns` list to their ids.
func taskboardColumnsIDsByName(ctx context.Context, columns types.List) (map[string]uuid.UUID, diag.Diagnostics) {
	var diags diag.Diagnostics
	ids := map[string]uuid.UUID{}
	if columns.IsNull() || columns.IsUnknown() {
		return ids, diags
	}
	var cols []taskboardColumnModel
	diags.Append(columns.ElementsAs(ctx, &cols, false)...)
	for _, c := range cols {
		if c.ID.IsNull() || c.ID.IsUnknown() || c.Name.IsNull() || c.Name.IsUnknown() {
			continue
		}
		id, err := uuid.Parse(c.ID.ValueString())
		if err != nil {
			continue
		}
		ids[c.Name.ValueString()] = id
	}
	return ids, diags
}

// taskboardColumnsFlatten writes an API answer into model.
func taskboardColumnsFlatten(got *azwork.TaskboardColumns, model *taskboardColumnsModel) diag.Diagnostics {
	var diags diag.Diagnostics

	elemType := types.ObjectType{AttrTypes: taskboardColumnAttrTypes}
	elems := []attr.Value{}
	if got.Columns != nil {
		for _, c := range *got.Columns {
			name := ""
			if c.Name != nil {
				name = *c.Name
			}
			mappings := []attr.Value{}
			if c.Mappings != nil {
				for _, m := range *c.Mappings {
					obj, d := types.ObjectValue(taskboardColumnMappingAttrTypes, map[string]attr.Value{
						"work_item_type": types.StringPointerValue(m.WorkItemType),
						"state":          types.StringPointerValue(m.State),
					})
					diags.Append(d...)
					mappings = append(mappings, obj)
				}
			}
			mappingType := types.ObjectType{AttrTypes: taskboardColumnMappingAttrTypes}
			mappingSet, d := types.SetValue(mappingType, mappings)
			diags.Append(d...)
			id := types.StringNull()
			if c.Id != nil {
				id = types.StringValue(c.Id.String())
			}
			order := types.Int64Null()
			if c.Order != nil {
				order = types.Int64Value(int64(*c.Order))
			}
			obj, d := types.ObjectValue(taskboardColumnAttrTypes, map[string]attr.Value{
				"id":       id,
				"name":     types.StringValue(name),
				"order":    order,
				"mappings": mappingSet,
			})
			diags.Append(d...)
			elems = append(elems, obj)
		}
	}
	list, d := types.ListValue(elemType, elems)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	model.Columns = list
	model.IsCustomized = types.BoolPointerValue(got.IsCustomized)
	model.IsValid = types.BoolPointerValue(got.IsValid)
	model.ValidationMessage = types.StringPointerValue(got.ValidationMesssage)
	return diags
}

// taskboardColumnsSatisfied reports whether got shows what a write asked for:
// the same column names in the same sequence, the same mapping sets, and the
// order of every column the write set explicitly.
func taskboardColumnsSatisfied(want []azwork.UpdateTaskboardColumn, got *azwork.TaskboardColumns) bool {
	if got == nil || got.Columns == nil {
		return len(want) == 0
	}
	cols := *got.Columns
	if len(cols) != len(want) {
		return false
	}
	for i, w := range want {
		g := cols[i]
		if g.Name == nil || w.Name == nil || *g.Name != *w.Name {
			return false
		}
		if w.Order != nil && (g.Order == nil || *g.Order != *w.Order) {
			return false
		}
		if !taskboardColumnsSameMappings(w.Mappings, g.Mappings) {
			return false
		}
	}
	return true
}

func taskboardColumnsSameMappings(want *[]azwork.TaskboardColumnMapping, got *[]azwork.ITaskboardColumnMapping) bool {
	seen := map[string]int{}
	if want != nil {
		for _, m := range *want {
			seen[taskboardColumnsMappingKey(m.WorkItemType, m.State)]++
		}
	}
	if got != nil {
		for _, m := range *got {
			seen[taskboardColumnsMappingKey(m.WorkItemType, m.State)]--
		}
	}
	for _, n := range seen {
		if n != 0 {
			return false
		}
	}
	return true
}

func taskboardColumnsMappingKey(workItemType, state *string) string {
	wit, st := "", ""
	if workItemType != nil {
		wit = *workItemType
	}
	if state != nil {
		st = *state
	}
	return wit + "\x00" + st
}
