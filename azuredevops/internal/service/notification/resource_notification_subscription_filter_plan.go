package notification

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// ── validation ────────────────────────────────────────────────────────────────

// notifSubValidateFilterConfig rejects filter settings the service would refuse or silently
// discard, so the mismatch shows at plan time instead of as an inconsistent result after apply.
func notifSubValidateFilterConfig(config *notificationSubscriptionModel) diag.Diagnostics {
	var diags diag.Diagnostics

	structured := !config.FilterClause.IsNull() || !config.FilterGroup.IsNull()
	if structured && !config.FilterCriteria.IsNull() {
		diags.AddAttributeError(path.Root("filter_criteria"), "Conflicting filter settings",
			"filter_criteria cannot be combined with filter_clause or filter_group: they describe the same criteria.")
	}
	if config.FilterClause.IsNull() && !config.FilterGroup.IsNull() {
		diags.AddAttributeError(path.Root("filter_clause"), "Missing filter_clause",
			"filter_group groups the clauses of filter_clause; set filter_clause too.")
	}
	diags.Append(notifSubValidateGroups(config)...)

	filterType, typeKnown := notifSubConfiguredFilterType(config)
	if !typeKnown {
		return diags
	}
	rolesSet := !config.FilterInclusions.IsNull() || !config.FilterExclusions.IsNull()
	artifactSet := !config.FilterArtifactID.IsNull() || !config.FilterArtifactType.IsNull() || !config.FilterArtifactURI.IsNull()
	switch filterType {
	case notifSubFilterTypeActor:
		if config.FilterInclusions.IsNull() {
			diags.AddAttributeError(path.Root("filter_inclusions"), "Missing filter_inclusions",
				"filter_type Actor needs at least one included role: the service answers a subscription without one with "+
					"\"Subscriptions with a default filter must have at least one inclusion role\".")
		}
		if artifactSet {
			diags.AddAttributeError(path.Root("filter_type"), "Conflicting filter settings",
				"filter_artifact_id, filter_artifact_type and filter_artifact_uri apply to filter_type Artifact only.")
		}
	case notifSubFilterTypeArtifact:
		diags.Append(notifSubValidateArtifactConfig(config, structured)...)
		if rolesSet {
			diags.AddAttributeError(path.Root("filter_type"), "Conflicting filter settings",
				"filter_inclusions and filter_exclusions apply to filter_type Actor only.")
		}
	default:
		if rolesSet {
			diags.AddAttributeError(path.Root("filter_type"), "Conflicting filter settings",
				"filter_inclusions and filter_exclusions apply to filter_type Actor only; the service ignores them "+
					"on every other filter type.")
		}
		if artifactSet {
			diags.AddAttributeError(path.Root("filter_type"), "Conflicting filter settings",
				"filter_artifact_id, filter_artifact_type and filter_artifact_uri apply to filter_type Artifact only.")
		}
	}
	return diags
}

// notifSubValidateGroups checks the configured groups: each must span existing clauses, groups must
// nest or stand apart rather than cross, and they must be listed in the order the service reports
// them, because the service reorders them and a different order would read back as a change.
func notifSubValidateGroups(config *notificationSubscriptionModel) diag.Diagnostics {
	var diags diag.Diagnostics
	if config.FilterGroup.IsNull() || config.FilterGroup.IsUnknown() {
		return diags
	}
	clauses := -1
	if !config.FilterClause.IsNull() && !config.FilterClause.IsUnknown() {
		clauses = len(config.FilterClause.Elements())
	}
	var groups []notifSubCriteriaCanonicalGroup
	for _, e := range config.FilterGroup.Elements() {
		obj, ok := e.(types.Object)
		if !ok || obj.IsNull() || obj.IsUnknown() {
			return diags
		}
		start, startOK := obj.Attributes()["start"].(types.Int64)
		end, endOK := obj.Attributes()["end"].(types.Int64)
		if !startOK || !endOK || start.IsUnknown() || end.IsUnknown() {
			return diags
		}
		groups = append(groups, notifSubCriteriaCanonicalGroup{Start: int(start.ValueInt64()), End: int(end.ValueInt64())})
	}
	for i, g := range groups {
		if g.Start > g.End || (clauses >= 0 && g.End > clauses) {
			diags.AddAttributeError(path.Root("filter_group").AtListIndex(i), "Invalid filter_group",
				fmt.Sprintf("group %d spans clauses %d to %d, which is not a range of the %d clauses of filter_clause.", i, g.Start, g.End, clauses))
			return diags
		}
		for j := i + 1; j < len(groups); j++ {
			o := groups[j]
			disjoint := g.End < o.Start || o.End < g.Start
			nested := (g.Start <= o.Start && o.End <= g.End) || (o.Start <= g.Start && g.End <= o.End)
			if !disjoint && !nested {
				diags.AddAttributeError(path.Root("filter_group"), "Invalid filter_group",
					fmt.Sprintf("groups %d and %d cross: groups must nest or stand apart.", i, j))
				return diags
			}
		}
	}
	ordered, _ := notifSubCriteriaNormalizeGroups(groups)
	for i := range groups {
		if groups[i].Start != ordered[i].Start || groups[i].End != ordered[i].End {
			diags.AddAttributeError(path.Root("filter_group"), "filter_group out of order",
				"List the groups the way the service reports them: innermost groups first, then by start. Expected order: "+
					notifSubDescribeGroups(ordered)+".")
			return diags
		}
	}
	return diags
}

func notifSubDescribeGroups(groups []notifSubCriteriaCanonicalGroup) string {
	parts := make([]string, 0, len(groups))
	for _, g := range groups {
		parts = append(parts, fmt.Sprintf("{start = %d, end = %d}", g.Start, g.End))
	}
	return strings.Join(parts, ", ")
}

// notifSubValidateArtifactConfig checks the settings of an Artifact (follow) filter.
func notifSubValidateArtifactConfig(config *notificationSubscriptionModel, structured bool) diag.Diagnostics {
	var diags diag.Diagnostics
	byURI := !config.FilterArtifactURI.IsNull()
	byIDAndType := !config.FilterArtifactID.IsNull() || !config.FilterArtifactType.IsNull()
	switch {
	case byURI && byIDAndType:
		diags.AddAttributeError(path.Root("filter_artifact_uri"), "Conflicting filter settings",
			"filter_artifact_uri cannot be combined with filter_artifact_id or filter_artifact_type: the service "+
				"refuses a request that carries both (\"Artifact Uri specified, artifact type and name will be ignored\").")
	case !byURI && (config.FilterArtifactID.IsNull() || config.FilterArtifactType.IsNull()):
		diags.AddAttributeError(path.Root("filter_artifact_id"), "Missing artifact",
			"filter_type Artifact needs filter_artifact_id together with filter_artifact_type, or filter_artifact_uri.")
	}
	if !config.SubscriptionType.IsNull() && !config.SubscriptionType.IsUnknown() && config.SubscriptionType.ValueString() != "" {
		diags.AddAttributeError(path.Root("subscription_type"), "Invalid subscription_type",
			"A subscription of filter_type Artifact follows an artifact and has no event type: set subscription_type to "+
				"an empty string (the service refuses an event type with \"Matcher 'FollowsMatcher' is not compatible "+
				"with EventType\").")
	}
	if structured || !config.FilterCriteria.IsNull() {
		diags.AddAttributeError(path.Root("filter_type"), "Conflicting filter settings",
			"filter_type Artifact carries no criteria; remove filter_criteria, filter_clause and filter_group.")
	}
	return diags
}

// notifSubConfiguredFilterType returns the filter type the configuration selects (Expression when
// filter_type is not set) and whether it is known.
func notifSubConfiguredFilterType(config *notificationSubscriptionModel) (string, bool) {
	if config.FilterType.IsUnknown() {
		return "", false
	}
	if config.FilterType.IsNull() {
		return notifSubFilterTypeExpression, true
	}
	return config.FilterType.ValueString(), true
}

// ── plan ──────────────────────────────────────────────────────────────────────

// notifSubModifyFilterPlan resolves the plan of the filter attributes that depend on one another:
// the roles exist only on an Actor filter, and the structured criteria and the JSON criteria are two
// spellings of the same value, so whichever is configured decides the criteria and the derived
// maximum group level.
func notifSubModifyFilterPlan(ctx context.Context, config, plan *notificationSubscriptionModel, resp *resource.ModifyPlanResponse) {
	if !plan.FilterType.IsUnknown() && !plan.FilterType.IsNull() && plan.FilterType.ValueString() != notifSubFilterTypeActor {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("filter_inclusions"), types.SetNull(types.StringType))...)
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("filter_exclusions"), types.SetNull(types.StringType))...)
	}

	structured := !config.FilterClause.IsNull() || !config.FilterGroup.IsNull()
	switch {
	case structured:
		notifSubPlanFromStructured(ctx, config, resp)
	case !config.FilterCriteria.IsNull():
		notifSubPlanFromCriteria(ctx, config, resp)
	}
}

// notifSubPlanFromStructured derives the planned filter_criteria and the defaulted structured
// values from the configured clauses and groups.
func notifSubPlanFromStructured(ctx context.Context, config *notificationSubscriptionModel, resp *resource.ModifyPlanResponse) {
	canonical, known := notifSubCanonicalFromConfig(config)
	if !known {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("filter_criteria"), types.StringUnknown())...)
		return
	}
	encoded, err := json.Marshal(canonical)
	if err != nil {
		resp.Diagnostics.AddError("Error encoding filter criteria", err.Error())
		return
	}
	clause, group, maxLevel := notifSubStructuredOf(canonical)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("filter_criteria"), types.StringValue(string(encoded)))...)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("filter_clause"), clause)...)
	if !config.FilterGroup.IsNull() {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("filter_group"), group)...)
	}
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("filter_max_group_level"), maxLevel)...)
}

// notifSubPlanFromCriteria derives the planned maximum group level from the configured JSON
// criteria: the service derives it from the groups, whatever the JSON says.
func notifSubPlanFromCriteria(ctx context.Context, config *notificationSubscriptionModel, resp *resource.ModifyPlanResponse) {
	if config.FilterCriteria.IsUnknown() {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("filter_max_group_level"), types.Int64Unknown())...)
		return
	}
	parsed, err := notifSubCriteriaParse(config.FilterCriteria.ValueString())
	if err != nil {
		return // the attribute validator reports it
	}
	maxLevel := types.Int64Null()
	if !notifSubCriteriaIsPlaceholder(parsed) {
		_, _, maxLevel = notifSubStructuredOf(notifSubCriteriaToCanonical(parsed))
	}
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("filter_max_group_level"), maxLevel)...)
}

// notifSubCanonicalFromConfig builds the canonical criteria out of the configured clauses and
// groups, filling the defaults the service would: operator "=", an empty logical operator, the
// position as the clause index, and the levels and maximum level the service derives from the nesting. It reports false while
// any value is still unknown.
func notifSubCanonicalFromConfig(config *notificationSubscriptionModel) (notifSubCriteriaCanonical, bool) {
	out := notifSubCriteriaCanonical{Clauses: []notifSubCriteriaCanonicalClause{}, Groups: []notifSubCriteriaCanonicalGroup{}}
	if config.FilterClause.IsUnknown() || config.FilterGroup.IsUnknown() {
		return out, false
	}
	for i, e := range config.FilterClause.Elements() {
		obj, ok := e.(types.Object)
		if !ok || obj.IsUnknown() || obj.IsNull() {
			return out, false
		}
		attrs := obj.Attributes()
		clause := notifSubCriteriaCanonicalClause{Operator: notifSubCriteriaDefaultOperator, Index: i + 1}
		for name, target := range map[string]*string{
			"field_name": &clause.FieldName, "value": &clause.Value, "operator": &clause.Operator, "logical_operator": &clause.LogicalOperator,
		} {
			v, known := notifSubStringAttr(attrs, name)
			if !known {
				return out, false
			}
			if v != nil {
				*target = *v
			}
		}
		if idx, ok := attrs["index"].(types.Int64); ok {
			if idx.IsUnknown() {
				return out, false
			}
			if !idx.IsNull() {
				clause.Index = int(idx.ValueInt64())
			}
		}
		out.Clauses = append(out.Clauses, clause)
	}
	var groups []notifSubCriteriaCanonicalGroup
	for _, e := range config.FilterGroup.Elements() {
		obj, ok := e.(types.Object)
		if !ok || obj.IsUnknown() || obj.IsNull() {
			return out, false
		}
		var group notifSubCriteriaCanonicalGroup
		for name, target := range map[string]*int{"start": &group.Start, "end": &group.End} {
			v, ok := obj.Attributes()[name].(types.Int64)
			if !ok || v.IsUnknown() {
				return out, false
			}
			*target = int(v.ValueInt64())
		}
		groups = append(groups, group)
	}
	out.Groups, out.MaxGroupLevel = notifSubCriteriaNormalizeGroups(groups)
	return out, true
}

// notifSubStringAttr reads a string attribute of a nested object: nil when null, and false when unknown.
func notifSubStringAttr(attrs map[string]attr.Value, name string) (*string, bool) {
	v, ok := attrs[name].(types.String)
	if !ok || v.IsUnknown() {
		return nil, false
	}
	if v.IsNull() {
		return nil, true
	}
	s := v.ValueString()
	return &s, true
}

// ── filter type replacement ───────────────────────────────────────────────────

// notifSubFilterTypeRequiresReplaceModifier forces a new subscription when filter_type changes to or
// from Artifact: the service cannot update the filter of a follow subscription.
type notifSubFilterTypeRequiresReplaceModifier struct{}

func notifSubFilterTypeRequiresReplace() planmodifier.String {
	return notifSubFilterTypeRequiresReplaceModifier{}
}

func (notifSubFilterTypeRequiresReplaceModifier) Description(_ context.Context) string {
	return "forces replacement when the filter type changes to or from Artifact"
}

func (m notifSubFilterTypeRequiresReplaceModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (notifSubFilterTypeRequiresReplaceModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() || req.PlanValue.IsUnknown() || req.PlanValue.Equal(req.StateValue) {
		return
	}
	if req.StateValue.ValueString() == notifSubFilterTypeArtifact || req.PlanValue.ValueString() == notifSubFilterTypeArtifact {
		resp.RequiresReplace = true
	}
}
