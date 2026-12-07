package work

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	// taskboardCardRulesIDSeparator joins project and team in the resource id.
	taskboardCardRulesIDSeparator = "/"
	// taskboardCardRulesKindFill is a card styling rule, selected by a filter.
	taskboardCardRulesKindFill = "fill"
	// taskboardCardRulesKindTagStyle is a tag colour rule, selected by the tag its name gives.
	taskboardCardRulesKindTagStyle = "tagStyle"
)

var taskboardCardRulesUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// taskboardCardRulesRuleModel is one taskboard card styling rule. The service
// keeps the rules in a map keyed by the kind of rule (`fill`, `tagStyle`);
// Terraform models them as one ordered list whose elements carry their kind.
type taskboardCardRulesRuleModel struct {
	Kind      types.String `tfsdk:"kind"`
	Name      types.String `tfsdk:"name"`
	IsEnabled types.Bool   `tfsdk:"is_enabled"`
	Filter    types.String `tfsdk:"filter"`
	Settings  types.Map    `tfsdk:"settings"`
}

// taskboardCardRulesID builds the resource id from project and team.
func taskboardCardRulesID(project, team string) string {
	return strings.Join([]string{project, team}, taskboardCardRulesIDSeparator)
}

// taskboardCardRulesModels reads the rules a plan, state or configuration holds.
func taskboardCardRulesModels(ctx context.Context, rules types.List) ([]taskboardCardRulesRuleModel, diag.Diagnostics) {
	if rules.IsNull() || rules.IsUnknown() {
		return nil, nil
	}
	var models []taskboardCardRulesRuleModel
	diags := rules.ElementsAs(ctx, &models, false)
	return models, diags
}

// taskboardCardRulesExpand turns the planned rules into the service's map of kind
// to ordered rules. The order within a kind is the order in the list.
func taskboardCardRulesExpand(ctx context.Context, rules types.List) (map[string][]adowork.Rule, diag.Diagnostics) {
	out := map[string][]adowork.Rule{}
	models, diags := taskboardCardRulesModels(ctx, rules)
	if diags.HasError() {
		return out, diags
	}
	for _, m := range models {
		enabled := true
		if !m.IsEnabled.IsNull() && !m.IsEnabled.IsUnknown() {
			enabled = m.IsEnabled.ValueBool()
		}
		rule := adowork.Rule{
			Name:      converter.String(m.Name.ValueString()),
			IsEnabled: converter.String(strconv.FormatBool(enabled)),
		}
		if !m.Filter.IsNull() && !m.Filter.IsUnknown() {
			rule.Filter = converter.String(m.Filter.ValueString())
		}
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

// taskboardCardRulesValidate checks what the service refuses: a tag colour rule
// that carries a filter ("WIQL field must not be present for tag color").
// A value not known until apply is left to the service.
func taskboardCardRulesValidate(models []taskboardCardRulesRuleModel) error {
	for i, m := range models {
		if m.Kind.IsUnknown() || m.Filter.IsUnknown() {
			continue
		}
		if m.Kind.ValueString() == taskboardCardRulesKindTagStyle && !m.Filter.IsNull() {
			return fmt.Errorf("rules[%d] has kind %q, which is selected by the tag its name gives and takes no filter; remove the filter or use kind %q",
				i, taskboardCardRulesKindTagStyle, taskboardCardRulesKindFill)
		}
	}
	return nil
}
