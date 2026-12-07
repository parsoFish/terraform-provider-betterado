package work

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// boardCardSettingsTitleField is the field every card must show.
const boardCardSettingsTitleField = "System.Title"

// boardCardSettingsContiguousValidator rejects a card field list in which the
// fields of one work item type are split by another type's: the service keys the
// fields by type, so a split list could not be read back in the order written.
// It also rejects the same field twice on one type.
type boardCardSettingsContiguousValidator struct{}

var _ validator.List = boardCardSettingsContiguousValidator{}

func (boardCardSettingsContiguousValidator) Description(_ context.Context) string {
	return "the fields of one work item type must be listed together, and a field appears once per type"
}

func (v boardCardSettingsContiguousValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (boardCardSettingsContiguousValidator) ValidateList(ctx context.Context, req validator.ListRequest, resp *validator.ListResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	models, diags := boardCardSettingsModels(ctx, req.ConfigValue)
	resp.Diagnostics.Append(diags...)
	if diags.HasError() {
		return
	}
	closed := map[string]bool{}
	seenField := map[string]bool{}
	current := ""
	for i, m := range models {
		if m.WorkItemType.IsUnknown() || m.FieldIdentifier.IsUnknown() {
			// Not known until apply: nothing to check against.
			current = ""
			continue
		}
		t := m.WorkItemType.ValueString()
		if t != current {
			if closed[t] {
				resp.Diagnostics.AddAttributeError(req.Path,
					"Card fields of one work item type must be listed together",
					fmt.Sprintf("cards[%d] is a field of %q, but fields of another work item type were listed after the first %q field.", i, t, t))
				return
			}
			if current != "" {
				closed[current] = true
			}
			current = t
		}
		key := t + "\x00" + m.FieldIdentifier.ValueString()
		if seenField[key] {
			resp.Diagnostics.AddAttributeError(req.Path,
				"Duplicate card field",
				fmt.Sprintf("cards[%d] lists field %q twice for work item type %q.", i, m.FieldIdentifier.ValueString(), t))
			return
		}
		seenField[key] = true
	}
}

// boardCardSettingsTitleRequiredValidator rejects a work item type whose fields
// leave out System.Title: the service refuses a card without a title.
type boardCardSettingsTitleRequiredValidator struct{}

var _ validator.List = boardCardSettingsTitleRequiredValidator{}

func (boardCardSettingsTitleRequiredValidator) Description(_ context.Context) string {
	return "the fields of every work item type must include System.Title"
}

func (v boardCardSettingsTitleRequiredValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (boardCardSettingsTitleRequiredValidator) ValidateList(ctx context.Context, req validator.ListRequest, resp *validator.ListResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	models, diags := boardCardSettingsModels(ctx, req.ConfigValue)
	resp.Diagnostics.Append(diags...)
	if diags.HasError() {
		return
	}
	hasTitle := map[string]bool{}
	var order []string
	for _, m := range models {
		if m.WorkItemType.IsUnknown() || m.FieldIdentifier.IsUnknown() {
			// A value not known until apply could be the title: leave it to the service.
			return
		}
		t := m.WorkItemType.ValueString()
		if _, seen := hasTitle[t]; !seen {
			hasTitle[t] = false
			order = append(order, t)
		}
		if m.FieldIdentifier.ValueString() == boardCardSettingsTitleField {
			hasTitle[t] = true
		}
	}
	for _, t := range order {
		if !hasTitle[t] {
			resp.Diagnostics.AddAttributeError(req.Path,
				"Card fields must include the title",
				fmt.Sprintf("The fields of work item type %q do not include %s, which the service requires on every card.", t, boardCardSettingsTitleField))
		}
	}
}
