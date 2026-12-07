package work

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// The timeline view properties of a plan beyond the card settings and the
// teams: criteria (the field filter), markers and the card style rules.

// deliveryPlanClauseModel is one filter clause: an entry of criteria, or a
// clause of a style rule's filter (FilterClause).
type deliveryPlanClauseModel struct {
	FieldName       types.String `tfsdk:"field_name"`
	Index           types.Int64  `tfsdk:"index"`
	LogicalOperator types.String `tfsdk:"logical_operator"`
	Operator        types.String `tfsdk:"operator"`
	Value           types.String `tfsdk:"value"`
}

// deliveryPlanMarkerModel is one entry of markers (Marker).
type deliveryPlanMarkerModel struct {
	Color types.String `tfsdk:"color"`
	Date  types.String `tfsdk:"date"`
	Label types.String `tfsdk:"label"`
}

// deliveryPlanStyleRuleModel is one entry of style_settings (Rule).
type deliveryPlanStyleRuleModel struct {
	Name      types.String `tfsdk:"name"`
	IsEnabled types.Bool   `tfsdk:"is_enabled"`
	Filter    types.String `tfsdk:"filter"`
	Clauses   types.List   `tfsdk:"clauses"`
	Settings  types.Map    `tfsdk:"settings"`
}

// deliveryPlanStyleRule is one card style rule of a plan, as the plan API
// carries it. The SDK's Rule declares settings as an empty struct and isEnabled
// as a string, so it can neither send nor read a rule; this keeps the shape the
// service uses.
type deliveryPlanStyleRule struct {
	Clauses   *[]azwork.FilterClause `json:"clauses,omitempty"`
	Filter    *string                `json:"filter,omitempty"`
	IsEnabled *deliveryPlanFlexBool  `json:"isEnabled,omitempty"`
	Name      *string                `json:"name,omitempty"`
	Settings  *map[string]string     `json:"settings,omitempty"`
}

// deliveryPlanFlexBool is a boolean the service may spell as a JSON boolean or
// as the string "true"/"false". It is written as a JSON boolean.
type deliveryPlanFlexBool bool

func (b *deliveryPlanFlexBool) UnmarshalJSON(data []byte) error {
	var asBool bool
	if err := json.Unmarshal(data, &asBool); err == nil {
		*b = deliveryPlanFlexBool(asBool)
		return nil
	}
	var asString string
	if err := json.Unmarshal(data, &asString); err != nil {
		return fmt.Errorf("a boolean or the text true/false is expected, got %s", data)
	}
	parsed, err := strconv.ParseBool(asString)
	if err != nil {
		return fmt.Errorf("a boolean or the text true/false is expected, got %s", data)
	}
	*b = deliveryPlanFlexBool(parsed)
	return nil
}

var (
	deliveryPlanClauseAttrTypes = map[string]attr.Type{
		"field_name":       types.StringType,
		"index":            types.Int64Type,
		"logical_operator": types.StringType,
		"operator":         types.StringType,
		"value":            types.StringType,
	}
	deliveryPlanClauseObjectType = types.ObjectType{AttrTypes: deliveryPlanClauseAttrTypes}

	deliveryPlanMarkerAttrTypes = map[string]attr.Type{
		"color": types.StringType,
		"date":  types.StringType,
		"label": types.StringType,
	}
	deliveryPlanMarkerObjectType = types.ObjectType{AttrTypes: deliveryPlanMarkerAttrTypes}

	deliveryPlanStyleRuleAttrTypes = map[string]attr.Type{
		"name":       types.StringType,
		"is_enabled": types.BoolType,
		"filter":     types.StringType,
		"clauses":    types.ListType{ElemType: deliveryPlanClauseObjectType},
		"settings":   types.MapType{ElemType: types.StringType},
	}
	deliveryPlanStyleRuleObjectType = types.ObjectType{AttrTypes: deliveryPlanStyleRuleAttrTypes}
)

// ── expand ────────────────────────────────────────────────────────────────────

// deliveryPlanExpandClauses turns a planned clause list into the API list. It
// returns nil when the list carries no value. An index the plan leaves unknown
// is the position of the clause.
func deliveryPlanExpandClauses(ctx context.Context, list types.List) (*[]azwork.FilterClause, diag.Diagnostics) {
	var diags diag.Diagnostics
	if list.IsNull() || list.IsUnknown() {
		return nil, diags
	}
	var elems []deliveryPlanClauseModel
	diags.Append(list.ElementsAs(ctx, &elems, false)...)
	if diags.HasError() {
		return nil, diags
	}
	out := make([]azwork.FilterClause, 0, len(elems))
	for i, e := range elems {
		clause := azwork.FilterClause{
			FieldName: deliveryPlanStringPtr(e.FieldName),
			Operator:  deliveryPlanStringPtr(e.Operator),
			Value:     deliveryPlanStringPtr(e.Value),
		}
		clause.LogicalOperator = deliveryPlanStringPtr(e.LogicalOperator)
		if e.Index.IsNull() || e.Index.IsUnknown() {
			clause.Index = converter.Int(i)
		} else {
			clause.Index = converter.Int(int(e.Index.ValueInt64()))
		}
		out = append(out, clause)
	}
	return &out, diags
}

// deliveryPlanExpandMarkers turns the planned markers into the API list. It
// returns nil when the list carries no value.
func deliveryPlanExpandMarkers(ctx context.Context, list types.List) (*[]azwork.Marker, diag.Diagnostics) {
	var diags diag.Diagnostics
	if list.IsNull() || list.IsUnknown() {
		return nil, diags
	}
	var elems []deliveryPlanMarkerModel
	diags.Append(list.ElementsAs(ctx, &elems, false)...)
	if diags.HasError() {
		return nil, diags
	}
	out := make([]azwork.Marker, 0, len(elems))
	for _, e := range elems {
		marker := azwork.Marker{
			Color: deliveryPlanStringPtr(e.Color),
			Label: deliveryPlanStringPtr(e.Label),
		}
		if !e.Date.IsNull() && !e.Date.IsUnknown() {
			when, err := time.Parse(time.RFC3339, e.Date.ValueString())
			if err != nil {
				diags.AddError("Invalid marker date", fmt.Sprintf("date %q is not an RFC 3339 timestamp: %s", e.Date.ValueString(), err))
				return nil, diags
			}
			marker.Date = &azuredevops.Time{Time: when}
		}
		out = append(out, marker)
	}
	return &out, diags
}

// deliveryPlanExpandStyleRules turns the planned style_settings into the API
// list. It returns nil when the list carries no value.
func deliveryPlanExpandStyleRules(ctx context.Context, list types.List) (*[]deliveryPlanStyleRule, diag.Diagnostics) {
	var diags diag.Diagnostics
	if list.IsNull() || list.IsUnknown() {
		return nil, diags
	}
	var elems []deliveryPlanStyleRuleModel
	diags.Append(list.ElementsAs(ctx, &elems, false)...)
	if diags.HasError() {
		return nil, diags
	}
	out := make([]deliveryPlanStyleRule, 0, len(elems))
	for _, e := range elems {
		// The service refuses a rule without a filter or without isEnabled: a
		// rule the plan does not say more about matches every card and is on.
		rule := deliveryPlanStyleRule{
			Name:   deliveryPlanStringPtr(e.Name),
			Filter: converter.String(""),
		}
		if filter := deliveryPlanStringPtr(e.Filter); filter != nil {
			rule.Filter = filter
		}
		enabled := deliveryPlanFlexBool(true)
		if !e.IsEnabled.IsNull() && !e.IsEnabled.IsUnknown() {
			enabled = deliveryPlanFlexBool(e.IsEnabled.ValueBool())
		}
		rule.IsEnabled = &enabled
		clauses, d := deliveryPlanExpandClauses(ctx, e.Clauses)
		diags.Append(d...)
		if clauses == nil {
			clauses = &[]azwork.FilterClause{}
		}
		rule.Clauses = clauses
		// The service refuses a rule without a settings object.
		settings := map[string]string{}
		if !e.Settings.IsNull() && !e.Settings.IsUnknown() {
			diags.Append(e.Settings.ElementsAs(ctx, &settings, false)...)
		}
		rule.Settings = &settings
		out = append(out, rule)
	}
	return &out, diags
}

func deliveryPlanStringPtr(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	return converter.String(v.ValueString())
}

// ── flatten ───────────────────────────────────────────────────────────────────

// deliveryPlanFlattenClauses turns API clauses into a list; no clauses is an
// empty list, never null, so a configured empty list reads back unchanged.
func deliveryPlanFlattenClauses(ctx context.Context, clauses *[]azwork.FilterClause) (types.List, diag.Diagnostics) {
	elems := make([]deliveryPlanClauseModel, 0)
	if clauses != nil {
		for _, c := range *clauses {
			// The service leaves out an index of 0 and the logical operator of the
			// first clause.
			e := deliveryPlanClauseModel{
				FieldName:       deliveryPlanString(c.FieldName),
				Index:           types.Int64Value(0),
				LogicalOperator: types.StringValue(deliveryPlanDeref(c.LogicalOperator)),
				Operator:        deliveryPlanString(c.Operator),
				Value:           deliveryPlanString(c.Value),
			}
			if c.Index != nil {
				e.Index = types.Int64Value(int64(*c.Index))
			}
			elems = append(elems, e)
		}
	}
	return types.ListValueFrom(ctx, deliveryPlanClauseObjectType, elems)
}

// deliveryPlanFlattenMarkers turns API markers into a list. prior is the plan
// or state the answer is for: a date the service only respelled (the same
// instant) keeps the spelling it was written in.
func deliveryPlanFlattenMarkers(ctx context.Context, markers *[]azwork.Marker, prior types.List) (types.List, diag.Diagnostics) {
	var priorElems []deliveryPlanMarkerModel
	if !prior.IsNull() && !prior.IsUnknown() {
		// A prior that does not decode is ignored: it only decides spelling.
		_ = prior.ElementsAs(ctx, &priorElems, false)
	}
	elems := make([]deliveryPlanMarkerModel, 0)
	if markers != nil {
		for i, m := range *markers {
			e := deliveryPlanMarkerModel{
				Color: deliveryPlanString(m.Color),
				Date:  types.StringNull(),
				Label: deliveryPlanString(m.Label),
			}
			if m.Date != nil {
				e.Date = types.StringValue(m.Date.Time.UTC().Format(time.RFC3339Nano))
				if i < len(priorElems) && deliveryPlanSameInstant(priorElems[i].Date, m.Date.Time) {
					e.Date = priorElems[i].Date
				}
			}
			elems = append(elems, e)
		}
	}
	return types.ListValueFrom(ctx, deliveryPlanMarkerObjectType, elems)
}

// deliveryPlanSameInstant reports whether a prior RFC 3339 value names the
// instant t.
func deliveryPlanSameInstant(prior types.String, t time.Time) bool {
	if prior.IsNull() || prior.IsUnknown() {
		return false
	}
	parsed, err := time.Parse(time.RFC3339, prior.ValueString())
	return err == nil && parsed.Equal(t)
}

// deliveryPlanFlattenStyleRules turns API style rules into a list. prior is the
// plan or state the answer is for: it keeps the spelling of a filter the
// service only respelled.
func deliveryPlanFlattenStyleRules(ctx context.Context, rules *[]deliveryPlanStyleRule, prior types.List) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	var priorElems []deliveryPlanStyleRuleModel
	if !prior.IsNull() && !prior.IsUnknown() {
		_ = prior.ElementsAs(ctx, &priorElems, false)
	}
	elems := make([]deliveryPlanStyleRuleModel, 0)
	if rules != nil {
		for i, r := range *rules {
			e := deliveryPlanStyleRuleModel{
				Name:      deliveryPlanString(r.Name),
				IsEnabled: types.BoolNull(),
				Filter:    types.StringValue(deliveryPlanDeref(r.Filter)),
			}
			if r.IsEnabled != nil {
				e.IsEnabled = types.BoolValue(bool(*r.IsEnabled))
			}
			if i < len(priorElems) && !priorElems[i].Filter.IsNull() && !priorElems[i].Filter.IsUnknown() &&
				deliveryPlanSameFilter(priorElems[i].Filter.ValueString(), deliveryPlanDeref(r.Filter)) {
				e.Filter = priorElems[i].Filter
			}
			var d diag.Diagnostics
			e.Clauses, d = deliveryPlanFlattenClauses(ctx, r.Clauses)
			diags.Append(d...)
			if r.Settings == nil || len(*r.Settings) == 0 {
				e.Settings = types.MapNull(types.StringType)
				if i < len(priorElems) && !priorElems[i].Settings.IsNull() && !priorElems[i].Settings.IsUnknown() {
					e.Settings, d = types.MapValueFrom(ctx, types.StringType, map[string]string{})
					diags.Append(d...)
				}
			} else {
				e.Settings, d = types.MapValueFrom(ctx, types.StringType, *r.Settings)
				diags.Append(d...)
			}
			elems = append(elems, e)
		}
	}
	if diags.HasError() {
		return types.ListNull(deliveryPlanStyleRuleObjectType), diags
	}
	list, d := types.ListValueFrom(ctx, deliveryPlanStyleRuleObjectType, elems)
	diags.Append(d...)
	return list, diags
}

// deliveryPlanSameFilter is a placeholder until the service's filter
// spelling is known: filters are equal only when identical.
func deliveryPlanSameFilter(a, b string) bool { return a == b }
