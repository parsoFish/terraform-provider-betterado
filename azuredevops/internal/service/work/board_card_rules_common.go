package work

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// boardCardRulesIDSeparator joins project, team and board in the resource id.
const boardCardRulesIDSeparator = "/"

// boardCardRulesRuleModel is one card styling rule. The service keeps the rules
// in a map keyed by the kind of rule (`fill`, `tagStyle`); Terraform models
// them as one ordered list whose elements carry their kind.
type boardCardRulesRuleModel struct {
	Kind      types.String `tfsdk:"kind"`
	Name      types.String `tfsdk:"name"`
	IsEnabled types.Bool   `tfsdk:"is_enabled"`
	Filter    types.String `tfsdk:"filter"`
	Clauses   types.List   `tfsdk:"clauses"`
	Settings  types.Map    `tfsdk:"settings"`
}

// boardCardRulesClauseModel is one clause of a rule's filter.
type boardCardRulesClauseModel struct {
	FieldName       types.String `tfsdk:"field_name"`
	Index           types.Int64  `tfsdk:"index"`
	LogicalOperator types.String `tfsdk:"logical_operator"`
	Operator        types.String `tfsdk:"operator"`
	Value           types.String `tfsdk:"value"`
}

var (
	boardCardRulesClauseAttrTypes = map[string]attr.Type{
		"field_name":       types.StringType,
		"index":            types.Int64Type,
		"logical_operator": types.StringType,
		"operator":         types.StringType,
		"value":            types.StringType,
	}
	boardCardRulesRuleAttrTypes = map[string]attr.Type{
		"kind":       types.StringType,
		"name":       types.StringType,
		"is_enabled": types.BoolType,
		"filter":     types.StringType,
		"clauses":    types.ListType{ElemType: types.ObjectType{AttrTypes: boardCardRulesClauseAttrTypes}},
		"settings":   types.MapType{ElemType: types.StringType},
	}
	boardCardRulesRuleObjectType = types.ObjectType{AttrTypes: boardCardRulesRuleAttrTypes}
)

// boardCardRulesParseID splits "project_id/team_id/board".
func boardCardRulesParseID(id string) (project, team, board string, err error) {
	parts := strings.Split(id, boardCardRulesIDSeparator)
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return "", "", "", fmt.Errorf("expected an id of the form project_id/team_id/board, got %q", id)
	}
	return parts[0], parts[1], parts[2], nil
}

// boardCardRulesID builds the resource id.
func boardCardRulesID(project, team, board string) string {
	return strings.Join([]string{project, team, board}, boardCardRulesIDSeparator)
}

// boardCardRulesExpand turns the planned rules into the service's map of kind
// to ordered rules. The order within a kind is the order in the list.
func boardCardRulesExpand(ctx context.Context, rules types.List) (map[string][]adowork.Rule, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := map[string][]adowork.Rule{}
	if rules.IsNull() || rules.IsUnknown() {
		return out, diags
	}
	var models []boardCardRulesRuleModel
	diags.Append(rules.ElementsAs(ctx, &models, false)...)
	if diags.HasError() {
		return out, diags
	}
	for _, m := range models {
		rule := adowork.Rule{
			Name:      converter.String(m.Name.ValueString()),
			IsEnabled: converter.String(strconv.FormatBool(m.IsEnabled.ValueBool())),
		}
		if !m.Filter.IsNull() && !m.Filter.IsUnknown() {
			rule.Filter = converter.String(m.Filter.ValueString())
		}
		// Clauses are not sent: the service derives them from the filter and drops
		// any it is given.
		// The service refuses a rule that has no settings object at all.
		settings := map[string]string{}
		if !m.Settings.IsNull() && !m.Settings.IsUnknown() {
			diags.Append(m.Settings.ElementsAs(ctx, &settings, false)...)
		}
		rule.Settings = &settings
		kind := m.Kind.ValueString()
		out[kind] = append(out[kind], rule)
	}
	return out, diags
}

// boardCardRulesPriorRules reads the rules a plan or state holds, grouped by
// kind in list order, and the kinds in order of first appearance.
func boardCardRulesPriorRules(ctx context.Context, rules types.List) (map[string][]boardCardRulesRuleModel, []string) {
	byKind := map[string][]boardCardRulesRuleModel{}
	if rules.IsNull() || rules.IsUnknown() {
		return byKind, nil
	}
	var models []boardCardRulesRuleModel
	if diags := rules.ElementsAs(ctx, &models, false); diags.HasError() {
		return byKind, nil
	}
	order := make([]string, 0, len(models))
	for _, m := range models {
		k := m.Kind.ValueString()
		if _, seen := byKind[k]; !seen {
			order = append(order, k)
		}
		byKind[k] = append(byKind[k], m)
	}
	return byKind, order
}

// boardCardRulesKindOrder returns the kinds of a rule list in order of first
// appearance.
func boardCardRulesKindOrder(ctx context.Context, rules types.List) []string {
	_, order := boardCardRulesPriorRules(ctx, rules)
	return order
}

// boardCardRulesFlatten turns the service's answer into the Terraform list.
// prior is the plan or state the answer is for: its kinds come first, in its
// order, any other kind follows alphabetically, and a value the service only
// respelled keeps the prior spelling. A kind with no rules contributes nothing.
func boardCardRulesFlatten(ctx context.Context, settings *adowork.BoardCardRuleSettings, prior types.List) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	priorByKind, kindOrder := boardCardRulesPriorRules(ctx, prior)
	byKind := map[string][]adowork.Rule{}
	if settings != nil && settings.Rules != nil {
		byKind = *settings.Rules
	}
	kinds := make([]string, 0, len(byKind))
	done := map[string]bool{}
	for _, k := range kindOrder {
		if len(byKind[k]) > 0 && !done[k] {
			kinds = append(kinds, k)
			done[k] = true
		}
	}
	rest := make([]string, 0, len(byKind))
	for k, rules := range byKind {
		if len(rules) > 0 && !done[k] {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	kinds = append(kinds, rest...)

	models := make([]boardCardRulesRuleModel, 0)
	for _, kind := range kinds {
		for i, rule := range byKind[kind] {
			var before *boardCardRulesRuleModel
			if i < len(priorByKind[kind]) {
				before = &priorByKind[kind][i]
			}
			m, d := boardCardRulesFlattenRule(ctx, kind, rule, before)
			diags.Append(d...)
			models = append(models, m)
		}
	}
	list, d := types.ListValueFrom(ctx, boardCardRulesRuleObjectType, models)
	diags.Append(d...)
	return list, diags
}

func boardCardRulesFlattenRule(ctx context.Context, kind string, rule adowork.Rule, before *boardCardRulesRuleModel) (boardCardRulesRuleModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	m := boardCardRulesRuleModel{
		Kind:      types.StringValue(kind),
		Name:      types.StringPointerValue(rule.Name),
		IsEnabled: types.BoolNull(),
		Filter:    types.StringNull(),
	}
	if rule.IsEnabled != nil {
		enabled, err := strconv.ParseBool(*rule.IsEnabled)
		if err != nil {
			diags.AddError("reading board card rules", fmt.Sprintf("rule %q of kind %q has isEnabled %q, which is not true or false", converter.ToString(rule.Name, ""), kind, *rule.IsEnabled))
		} else {
			m.IsEnabled = types.BoolValue(enabled)
		}
	}

	// The service rewrites a filter into its own spelling; a filter that means the
	// same as the one written keeps the spelling it was written in.
	if filter := converter.ToString(rule.Filter, ""); filter != "" {
		m.Filter = types.StringValue(filter)
		if before != nil && !before.Filter.IsNull() && !before.Filter.IsUnknown() &&
			boardCardRulesSameFilter(before.Filter.ValueString(), filter) {
			m.Filter = before.Filter
		}
	}

	clauses := make([]boardCardRulesClauseModel, 0)
	if rule.Clauses != nil {
		for _, c := range *rule.Clauses {
			cm := boardCardRulesClauseModel{
				FieldName:       types.StringPointerValue(c.FieldName),
				Index:           types.Int64Null(),
				LogicalOperator: types.StringPointerValue(c.LogicalOperator),
				Operator:        types.StringPointerValue(c.Operator),
				Value:           types.StringPointerValue(c.Value),
			}
			if c.Index != nil {
				cm.Index = types.Int64Value(int64(*c.Index))
			}
			clauses = append(clauses, cm)
		}
	}
	var d diag.Diagnostics
	m.Clauses, d = types.ListValueFrom(ctx, types.ObjectType{AttrTypes: boardCardRulesClauseAttrTypes}, clauses)
	diags.Append(d...)

	// Settings the practitioner left out stay null while the service holds none.
	if rule.Settings == nil || len(*rule.Settings) == 0 {
		if before != nil && !before.Settings.IsNull() && !before.Settings.IsUnknown() {
			m.Settings, d = types.MapValueFrom(ctx, types.StringType, map[string]string{})
		} else {
			m.Settings = types.MapNull(types.StringType)
		}
	} else {
		m.Settings, d = types.MapValueFrom(ctx, types.StringType, *rule.Settings)
	}
	diags.Append(d...)
	return m, diags
}

// boardCardRulesSameFilter reports whether two filters differ only in the
// spelling the service normalises: letter case outside quoted values, and
// white space outside quoted values.
func boardCardRulesSameFilter(a, b string) bool {
	return boardCardRulesNormaliseFilter(a) == boardCardRulesNormaliseFilter(b)
}

func boardCardRulesNormaliseFilter(filter string) string {
	var out strings.Builder
	inQuote := false
	pendingSpace := false
	for _, r := range filter {
		switch {
		case r == '\'':
			inQuote = !inQuote
			if pendingSpace && out.Len() > 0 {
				out.WriteRune(' ')
			}
			pendingSpace = false
			out.WriteRune(r)
		case inQuote:
			out.WriteRune(r)
		case unicode.IsSpace(r):
			pendingSpace = true
		default:
			if pendingSpace && out.Len() > 0 {
				out.WriteRune(' ')
			}
			pendingSpace = false
			out.WriteRune(unicode.ToLower(r))
		}
	}
	return out.String()
}

// boardCardRulesSettled reports whether the service's answer shows the rules
// that were just written: the same kinds, the same number of rules per kind, and
// in each position the same name and enabled flag. The service is eventually
// consistent after a write, so an answer that does not settle is read again.
func boardCardRulesSettled(want map[string][]adowork.Rule, got *adowork.BoardCardRuleSettings) bool {
	gotRules := map[string][]adowork.Rule{}
	if got != nil && got.Rules != nil {
		gotRules = *got.Rules
	}
	for kind, rules := range want {
		if len(gotRules[kind]) != len(rules) {
			return false
		}
		for i, w := range rules {
			g := gotRules[kind][i]
			if converter.ToString(w.Name, "") != converter.ToString(g.Name, "") ||
				!strings.EqualFold(converter.ToString(w.IsEnabled, ""), converter.ToString(g.IsEnabled, "")) {
				return false
			}
		}
	}
	for kind, rules := range gotRules {
		if _, ok := want[kind]; !ok && len(rules) > 0 {
			return false
		}
	}
	return true
}

// boardCardRulesSummary names the rules of an answer by kind, for an error.
func boardCardRulesSummary(got *adowork.BoardCardRuleSettings) string {
	if got == nil || got.Rules == nil {
		return "no rules"
	}
	kinds := make([]string, 0, len(*got.Rules))
	for k := range *got.Rules {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	parts := make([]string, 0, len(kinds))
	for _, k := range kinds {
		names := make([]string, 0, len((*got.Rules)[k]))
		for _, r := range (*got.Rules)[k] {
			names = append(names, fmt.Sprintf("%q enabled=%s", converter.ToString(r.Name, ""), converter.ToString(r.IsEnabled, "")))
		}
		parts = append(parts, fmt.Sprintf("%s=[%s]", k, strings.Join(names, ", ")))
	}
	if len(parts) == 0 {
		return "no rules"
	}
	return strings.Join(parts, "; ")
}
