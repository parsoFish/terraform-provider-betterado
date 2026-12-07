package work

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// taskboardCardSettingsIDSeparator joins project and team in the resource id.
const taskboardCardSettingsIDSeparator = "/"

// taskboardCardSettingsTitleField is the field every card must show.
const taskboardCardSettingsTitleField = "System.Title"

var taskboardCardSettingsUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// taskboardCardSettingsFieldModel is one field shown on the taskboard cards of
// one work item type. The service keeps the fields in a map keyed by work item
// type; Terraform models them as one ordered list whose elements carry their type.
type taskboardCardSettingsFieldModel struct {
	WorkItemType    types.String `tfsdk:"work_item_type"`
	FieldIdentifier types.String `tfsdk:"field_identifier"`
	DisplayFormat   types.String `tfsdk:"display_format"`
}

var (
	taskboardCardSettingsFieldAttrTypes = map[string]attr.Type{
		"work_item_type":   types.StringType,
		"field_identifier": types.StringType,
		"display_format":   types.StringType,
	}
	taskboardCardSettingsFieldObjectType = types.ObjectType{AttrTypes: taskboardCardSettingsFieldAttrTypes}
)

// taskboardCardSettingsID builds the resource id from project and team.
func taskboardCardSettingsID(project, team string) string {
	return strings.Join([]string{project, team}, taskboardCardSettingsIDSeparator)
}

// taskboardCardSettingsModels reads the fields a plan, state or configuration holds.
func taskboardCardSettingsModels(ctx context.Context, cards types.List) ([]taskboardCardSettingsFieldModel, diag.Diagnostics) {
	if cards.IsNull() || cards.IsUnknown() {
		return nil, nil
	}
	var models []taskboardCardSettingsFieldModel
	diags := cards.ElementsAs(ctx, &models, false)
	return models, diags
}

// taskboardCardSettingsExpand turns the planned fields into the service's map of
// work item type to ordered fields. The order within a type is the order in the
// list.
func taskboardCardSettingsExpand(ctx context.Context, cards types.List) (map[string][]adowork.FieldSetting, diag.Diagnostics) {
	out := map[string][]adowork.FieldSetting{}
	models, diags := taskboardCardSettingsModels(ctx, cards)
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

// taskboardCardSettingsValidate checks what the service refuses: a work item
// type whose fields leave out System.Title, and the same field twice on one type.
// A value not known until apply is left to the service.
func taskboardCardSettingsValidate(models []taskboardCardSettingsFieldModel) error {
	hasTitle := map[string]bool{}
	seen := map[string]bool{}
	var order []string
	for i, m := range models {
		if m.WorkItemType.IsUnknown() || m.FieldIdentifier.IsUnknown() {
			return nil
		}
		t, f := m.WorkItemType.ValueString(), m.FieldIdentifier.ValueString()
		if _, ok := hasTitle[t]; !ok {
			hasTitle[t] = false
			order = append(order, t)
		}
		key := t + "\x00" + f
		if seen[key] {
			return fmt.Errorf("cards[%d] lists field %q twice for work item type %q", i, f, t)
		}
		seen[key] = true
		if f == taskboardCardSettingsTitleField {
			hasTitle[t] = true
		}
	}
	for _, t := range order {
		if !hasTitle[t] {
			return fmt.Errorf("the fields of work item type %q do not include %s, which the service requires on every card", t, taskboardCardSettingsTitleField)
		}
	}
	return nil
}
