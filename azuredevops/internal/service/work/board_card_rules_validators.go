package work

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// boardCardRulesKindsContiguousValidator rejects a rule list in which the rules
// of one kind are not listed together. The service files rules by kind, so a
// list that interleaves kinds could not be read back in the order it was
// written.
type boardCardRulesKindsContiguousValidator struct{}

var _ validator.List = boardCardRulesKindsContiguousValidator{}

func (boardCardRulesKindsContiguousValidator) Description(_ context.Context) string {
	return "rules of the same kind must be listed together"
}

func (v boardCardRulesKindsContiguousValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (boardCardRulesKindsContiguousValidator) ValidateList(ctx context.Context, req validator.ListRequest, resp *validator.ListResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	var models []boardCardRulesRuleModel
	if diags := req.ConfigValue.ElementsAs(ctx, &models, false); diags.HasError() {
		resp.Diagnostics.Append(diags...)
		return
	}
	finished := map[string]bool{}
	previous := ""
	for i, m := range models {
		if m.Kind.IsUnknown() || m.Kind.IsNull() {
			// An unknown kind cannot be placed; the check runs again once it is known.
			previous = ""
			continue
		}
		kind := m.Kind.ValueString()
		if kind != previous {
			if finished[kind] {
				resp.Diagnostics.AddAttributeError(
					req.Path.AtListIndex(i).AtName("kind"),
					"Rules of one kind must be listed together",
					fmt.Sprintf("Rule %d has kind %q, which is already used by an earlier group of rules separated from it by rules of another kind.", i, kind),
				)
				return
			}
			if previous != "" {
				finished[previous] = true
			}
			previous = kind
		}
	}
}

// boardCardRulesTagStyleNoFilterValidator rejects a filter on a tag colour
// rule: the service refuses it ("WIQL field must not be present for tag
// color"), because a tag colour rule is selected by the tag it is named after.
type boardCardRulesTagStyleNoFilterValidator struct{}

var _ validator.List = boardCardRulesTagStyleNoFilterValidator{}

func (boardCardRulesTagStyleNoFilterValidator) Description(_ context.Context) string {
	return "a tagStyle rule must not have a filter"
}

func (v boardCardRulesTagStyleNoFilterValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (boardCardRulesTagStyleNoFilterValidator) ValidateList(ctx context.Context, req validator.ListRequest, resp *validator.ListResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	var models []boardCardRulesRuleModel
	if diags := req.ConfigValue.ElementsAs(ctx, &models, false); diags.HasError() {
		resp.Diagnostics.Append(diags...)
		return
	}
	for i, m := range models {
		if m.Kind.ValueString() == boardCardRulesKindTagStyle && !m.Filter.IsNull() && !m.Filter.IsUnknown() {
			resp.Diagnostics.AddAttributeError(
				req.Path.AtListIndex(i).AtName("filter"),
				"A tag colour rule takes no filter",
				fmt.Sprintf("Rule %d has kind %q, which is selected by the tag its name gives. Remove the filter, or use kind %q.", i, boardCardRulesKindTagStyle, boardCardRulesKindFill),
			)
		}
	}
}
