package work

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// boardCardSettingsIDSeparator joins project, team and board in the resource id.
const boardCardSettingsIDSeparator = "/"

var boardCardSettingsUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// boardCardSettingsFieldModel is one field shown on the cards of one work item
// type. The service keeps the fields in a map keyed by work item type;
// Terraform models them as one ordered list whose elements carry their type.
type boardCardSettingsFieldModel struct {
	WorkItemType    types.String `tfsdk:"work_item_type"`
	FieldIdentifier types.String `tfsdk:"field_identifier"`
	DisplayFormat   types.String `tfsdk:"display_format"`
}

var (
	boardCardSettingsFieldAttrTypes = map[string]attr.Type{
		"work_item_type":   types.StringType,
		"field_identifier": types.StringType,
		"display_format":   types.StringType,
	}
	boardCardSettingsFieldObjectType = types.ObjectType{AttrTypes: boardCardSettingsFieldAttrTypes}
)

// boardCardSettingsParseID splits "project_id/team_id/board".
func boardCardSettingsParseID(id string) (project, team, board string, err error) {
	parts := strings.Split(id, boardCardSettingsIDSeparator)
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return "", "", "", fmt.Errorf("expected an id of the form project_id/team_id/board, got %q", id)
	}
	return parts[0], parts[1], parts[2], nil
}

// boardCardSettingsID builds the resource id.
func boardCardSettingsID(project, team, board string) string {
	return strings.Join([]string{project, team, board}, boardCardSettingsIDSeparator)
}

// boardCardSettingsModels reads the fields a plan, state or configuration holds.
func boardCardSettingsModels(ctx context.Context, cards types.List) ([]boardCardSettingsFieldModel, diag.Diagnostics) {
	if cards.IsNull() || cards.IsUnknown() {
		return nil, nil
	}
	var models []boardCardSettingsFieldModel
	diags := cards.ElementsAs(ctx, &models, false)
	return models, diags
}

// boardCardSettingsExpand turns the planned fields into the service's map of
// work item type to ordered fields. The order within a type is the order in the
// list.
func boardCardSettingsExpand(ctx context.Context, cards types.List) (map[string][]adowork.FieldSetting, diag.Diagnostics) {
	out := map[string][]adowork.FieldSetting{}
	models, diags := boardCardSettingsModels(ctx, cards)
	if diags.HasError() {
		return out, diags
	}
	for _, m := range models {
		field := adowork.FieldSetting{FieldIdentifier: converter.String(m.FieldIdentifier.ValueString())}
		if !m.DisplayFormat.IsNull() && !m.DisplayFormat.IsUnknown() && m.DisplayFormat.ValueString() != "" {
			field.DisplayFormat = converter.String(m.DisplayFormat.ValueString())
		}
		t := m.WorkItemType.ValueString()
		out[t] = append(out[t], field)
	}
	return out, diags
}

// boardCardSettingsTypeOrder returns the work item types of a field list in
// order of first appearance.
func boardCardSettingsTypeOrder(models []boardCardSettingsFieldModel) []string {
	seen := map[string]bool{}
	order := make([]string, 0, len(models))
	for _, m := range models {
		t := m.WorkItemType.ValueString()
		if !seen[t] {
			seen[t] = true
			order = append(order, t)
		}
	}
	return order
}

// boardCardSettingsFlatten turns the service's answer into the Terraform list.
// prior is the plan or state the answer is for: its work item types come first,
// in its order, then any further type in alphabetical order. Fields keep the
// service's order within a type. A display format the service did not send is
// null.
func boardCardSettingsFlatten(ctx context.Context, got *adowork.BoardCardSettings, prior types.List) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	byType := map[string][]adowork.FieldSetting{}
	if got != nil && got.Cards != nil {
		byType = *got.Cards
	}
	priorModels, priorDiags := boardCardSettingsModels(ctx, prior)
	diags.Append(priorDiags...)
	order := boardCardSettingsTypeOrder(priorModels)
	known := map[string]bool{}
	for _, t := range order {
		known[t] = true
	}
	var rest []string
	for t := range byType {
		if !known[t] {
			rest = append(rest, t)
		}
	}
	sort.Strings(rest)
	order = append(order, rest...)

	models := make([]boardCardSettingsFieldModel, 0)
	for _, t := range order {
		for _, f := range byType[t] {
			m := boardCardSettingsFieldModel{
				WorkItemType:    types.StringValue(t),
				FieldIdentifier: types.StringValue(converter.ToString(f.FieldIdentifier, "")),
				DisplayFormat:   types.StringNull(),
			}
			if f.DisplayFormat != nil && *f.DisplayFormat != "" {
				m.DisplayFormat = types.StringValue(*f.DisplayFormat)
			}
			models = append(models, m)
		}
	}
	list, listDiags := types.ListValueFrom(ctx, boardCardSettingsFieldObjectType, models)
	diags.Append(listDiags...)
	return list, diags
}

// boardCardSettingsSettled reports whether the service's answer shows what was
// written: every work item type that was written holds the same fields in the
// same order. A display format that was not written is not compared.
func boardCardSettingsSettled(want map[string][]adowork.FieldSetting, got *adowork.BoardCardSettings) bool {
	if got == nil || got.Cards == nil {
		return len(want) == 0
	}
	for t, wantFields := range want {
		gotFields, ok := (*got.Cards)[t]
		if !ok || len(gotFields) != len(wantFields) {
			return false
		}
		for i, w := range wantFields {
			g := gotFields[i]
			if converter.ToString(g.FieldIdentifier, "") != converter.ToString(w.FieldIdentifier, "") {
				return false
			}
			if w.DisplayFormat != nil && converter.ToString(g.DisplayFormat, "") != *w.DisplayFormat {
				return false
			}
		}
	}
	return true
}

// boardCardSettingsSummary describes an answer for a timeout message.
func boardCardSettingsSummary(got *adowork.BoardCardSettings) string {
	if got == nil || got.Cards == nil {
		return "no cards"
	}
	parts := make([]string, 0, len(*got.Cards))
	for t, fields := range *got.Cards {
		ids := make([]string, 0, len(fields))
		for _, f := range fields {
			ids = append(ids, converter.ToString(f.FieldIdentifier, ""))
		}
		parts = append(parts, fmt.Sprintf("%s: [%s]", t, strings.Join(ids, ", ")))
	}
	sort.Strings(parts)
	return strings.Join(parts, "; ")
}
