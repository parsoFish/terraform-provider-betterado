//go:build all || work

package work

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func deliveryPlanViewTestClauseList(t *testing.T, clauses ...deliveryPlanClauseModel) types.List {
	t.Helper()
	// A nil slice would make a null list; an empty list is a value.
	list, diags := types.ListValueFrom(context.Background(), deliveryPlanClauseObjectType, append([]deliveryPlanClauseModel{}, clauses...))
	require.False(t, diags.HasError(), "%v", diags)
	return list
}

func deliveryPlanViewTestMarkerList(t *testing.T, markers ...deliveryPlanMarkerModel) types.List {
	t.Helper()
	list, diags := types.ListValueFrom(context.Background(), deliveryPlanMarkerObjectType, append([]deliveryPlanMarkerModel{}, markers...))
	require.False(t, diags.HasError(), "%v", diags)
	return list
}

func deliveryPlanViewTestRuleList(t *testing.T, rules ...deliveryPlanStyleRuleModel) types.List {
	t.Helper()
	list, diags := types.ListValueFrom(context.Background(), deliveryPlanStyleRuleObjectType, append([]deliveryPlanStyleRuleModel{}, rules...))
	require.False(t, diags.HasError(), "%v", diags)
	return list
}

func deliveryPlanViewTestClause(field, operator, value string) deliveryPlanClauseModel {
	return deliveryPlanClauseModel{
		FieldName: types.StringValue(field), Index: types.Int64Unknown(), LogicalOperator: types.StringUnknown(),
		Operator: types.StringValue(operator), Value: types.StringValue(value),
	}
}

// ── expand ────────────────────────────────────────────────────────────────────

func TestDeliveryPlanExpandClauses_IndexDefaultsToThePosition(t *testing.T) {
	explicit := deliveryPlanViewTestClause("System.State", "=", "Active")
	explicit.Index = types.Int64Value(7)
	explicit.LogicalOperator = types.StringValue("AND")
	list := deliveryPlanViewTestClauseList(t, deliveryPlanViewTestClause("System.Tags", "Contains", "x"), explicit)

	got, diags := deliveryPlanExpandClauses(context.Background(), list)
	require.False(t, diags.HasError(), "%v", diags)
	require.Len(t, *got, 2)
	assert.Equal(t, 0, *(*got)[0].Index)
	assert.Nil(t, (*got)[0].LogicalOperator, "an unknown logical operator is not sent")
	assert.Equal(t, 7, *(*got)[1].Index)
	assert.Equal(t, "AND", *(*got)[1].LogicalOperator)
	assert.Equal(t, "System.State", *(*got)[1].FieldName)
}

func TestDeliveryPlanExpandClauses_NullAndUnknownCarryNoValue(t *testing.T) {
	for _, list := range []types.List{types.ListNull(deliveryPlanClauseObjectType), types.ListUnknown(deliveryPlanClauseObjectType)} {
		got, diags := deliveryPlanExpandClauses(context.Background(), list)
		require.False(t, diags.HasError())
		assert.Nil(t, got)
	}
	empty, diags := deliveryPlanExpandClauses(context.Background(), deliveryPlanViewTestClauseList(t))
	require.False(t, diags.HasError())
	require.NotNil(t, empty, "an empty list is a value: it removes the clauses")
	assert.Empty(t, *empty)
}

func TestDeliveryPlanExpandMarkers(t *testing.T) {
	list := deliveryPlanViewTestMarkerList(t, deliveryPlanMarkerModel{
		Color: types.StringValue("#ff0000"), Date: types.StringValue("2031-01-31T02:00:00+02:00"), Label: types.StringValue("Launch"),
	})
	got, diags := deliveryPlanExpandMarkers(context.Background(), list)
	require.False(t, diags.HasError(), "%v", diags)
	require.Len(t, *got, 1)
	assert.Equal(t, "Launch", *(*got)[0].Label)
	assert.True(t, (*got)[0].Date.Time.Equal(time.Date(2031, 1, 31, 0, 0, 0, 0, time.UTC)), "the instant is kept")
}

func TestDeliveryPlanExpandMarkers_RejectsAnInvalidDate(t *testing.T) {
	list := deliveryPlanViewTestMarkerList(t, deliveryPlanMarkerModel{
		Color: types.StringValue("#ff0000"), Date: types.StringValue("next tuesday"), Label: types.StringValue("Launch"),
	})
	got, diags := deliveryPlanExpandMarkers(context.Background(), list)
	assert.True(t, diags.HasError())
	assert.Nil(t, got)
}

func TestDeliveryPlanExpandStyleRules_FillsWhatTheServiceRequires(t *testing.T) {
	list := deliveryPlanViewTestRuleList(t, deliveryPlanStyleRuleModel{
		Name: types.StringValue("Plain"), IsEnabled: types.BoolUnknown(), Filter: types.StringUnknown(),
		Clauses: types.ListUnknown(deliveryPlanClauseObjectType), Settings: types.MapNull(types.StringType),
	})
	got, diags := deliveryPlanExpandStyleRules(context.Background(), list)
	require.False(t, diags.HasError(), "%v", diags)
	require.Len(t, *got, 1)
	rule := (*got)[0]
	assert.Equal(t, "", *rule.Filter, "the service refuses a rule without a filter")
	assert.True(t, bool(*rule.IsEnabled), "a rule is on unless it says otherwise")
	assert.NotNil(t, rule.Clauses)
	assert.Empty(t, *rule.Clauses)
	require.NotNil(t, rule.Settings, "the service refuses a rule without a settings object")
	assert.Empty(t, *rule.Settings)
}

func TestDeliveryPlanExpandStyleRules_CarriesWhatIsSet(t *testing.T) {
	settings, diags := types.MapValueFrom(context.Background(), types.StringType, map[string]string{"title-color": "#112233"})
	require.False(t, diags.HasError())
	list := deliveryPlanViewTestRuleList(t, deliveryPlanStyleRuleModel{
		Name: types.StringValue("Full"), IsEnabled: types.BoolValue(false), Filter: types.StringValue("[System.Tags] Contains 'x'"),
		Clauses:  deliveryPlanViewTestClauseList(t, deliveryPlanViewTestClause("System.Tags", "Contains", "x")),
		Settings: settings,
	})
	got, diags := deliveryPlanExpandStyleRules(context.Background(), list)
	require.False(t, diags.HasError(), "%v", diags)
	rule := (*got)[0]
	assert.False(t, bool(*rule.IsEnabled))
	assert.Equal(t, "[System.Tags] Contains 'x'", *rule.Filter)
	assert.Equal(t, "#112233", (*rule.Settings)["title-color"])
	require.Len(t, *rule.Clauses, 1)
	assert.Equal(t, "System.Tags", *(*rule.Clauses)[0].FieldName)
}

// ── decode ────────────────────────────────────────────────────────────────────

// The service writes a rule's isEnabled as the text "True"; a boolean is read
// too, and both are written back as a boolean.
func TestDeliveryPlanFlexBool(t *testing.T) {
	for in, want := range map[string]bool{`true`: true, `false`: false, `"True"`: true, `"false"`: false} {
		var b deliveryPlanFlexBool
		require.NoError(t, json.Unmarshal([]byte(in), &b), in)
		assert.Equal(t, want, bool(b), in)
	}
	for _, bad := range []string{`"maybe"`, `3`, `{}`} {
		var b deliveryPlanFlexBool
		assert.Error(t, json.Unmarshal([]byte(bad), &b), bad)
	}
	out, err := json.Marshal(deliveryPlanStyleRule{IsEnabled: deliveryPlanViewTestFlexTrue()})
	require.NoError(t, err)
	assert.JSONEq(t, `{"isEnabled": true}`, string(out))
}

func deliveryPlanViewTestFlexTrue() *deliveryPlanFlexBool {
	b := deliveryPlanFlexBool(true)
	return &b
}

func TestDeliveryPlanDecodeProperties_ReadsViewSettings(t *testing.T) {
	var plan azwork.Plan
	require.NoError(t, json.Unmarshal([]byte(`{"properties": {
		"criteria": [{"fieldName": "System.Tags", "operator": "Contains", "value": "roadmap"}],
		"markers": [{"color": "#ff0000", "date": "2031-01-31T00:00:00Z", "label": "Launch"}],
		"styleSettings": [{"name": "r", "isEnabled": "True", "filter": "f", "clauses": [], "settings": {"background-color": "#fff"}}],
		"tagStyleSettings": [{"name": "tag", "isEnabled": false, "filter": "", "clauses": [], "settings": {"background-color": "#eee"}}],
		"unmanagedStyle": [{"name": "unmanaged", "isEnabled": 12}]
	}}`), &plan))

	managed, err := deliveryPlanDecodeProperties(plan.Properties)
	require.NoError(t, err)
	assert.Equal(t, "roadmap", *(*managed.Criteria)[0].Value)
	assert.Equal(t, "Launch", *(*managed.Markers)[0].Label)
	assert.True(t, bool(*(*managed.StyleSettings)[0].IsEnabled))
	assert.Equal(t, "#fff", (*(*managed.StyleSettings)[0].Settings)["background-color"])
	assert.False(t, bool(*(*managed.TagStyleSettings)[0].IsEnabled))
	assert.Equal(t, "#eee", (*(*managed.TagStyleSettings)[0].Settings)["background-color"])
}

func TestDeliveryPlanMergeProperties_OverlaysViewSettingsAndKeepsTheRest(t *testing.T) {
	current := map[string]interface{}{
		"criteria":         []interface{}{map[string]interface{}{"fieldName": "old"}},
		"markers":          []interface{}{map[string]interface{}{"label": "old"}},
		"styleSettings":    []interface{}{map[string]interface{}{"name": "old"}},
		"tagStyleSettings": []interface{}{map[string]interface{}{"name": "tags"}},
	}
	merged, err := deliveryPlanMergeProperties(current, deliveryPlanManaged{
		Criteria: &[]azwork.FilterClause{{FieldName: converter.String("System.Tags"), Index: converter.Int(0)}},
		Markers:  &[]azwork.Marker{},
	})
	require.NoError(t, err)

	criteria := merged["criteria"].([]interface{})
	require.Len(t, criteria, 1)
	assert.Equal(t, "System.Tags", criteria[0].(map[string]interface{})["fieldName"])
	assert.Equal(t, []interface{}{}, merged["markers"], "an empty list removes the markers")
	assert.Equal(t, current["styleSettings"], merged["styleSettings"], "a property the plan does not set is kept")
	assert.Equal(t, current["tagStyleSettings"], merged["tagStyleSettings"])
	assert.Equal(t, "old", current["criteria"].([]interface{})[0].(map[string]interface{})["fieldName"], "the input is not mutated")
}

func TestDeliveryPlanManaged_WritesViewSettings(t *testing.T) {
	assert.False(t, deliveryPlanManaged{TeamBacklogMappings: &[]azwork.TeamBacklogMapping{}}.writesViewSettings())
	assert.True(t, deliveryPlanManaged{CardFields: &azwork.CardFieldSettings{}}.writesViewSettings())
	assert.True(t, deliveryPlanManaged{Criteria: &[]azwork.FilterClause{}}.writesViewSettings())
	assert.True(t, deliveryPlanManaged{Markers: &[]azwork.Marker{}}.writesViewSettings())
	assert.True(t, deliveryPlanManaged{StyleSettings: &[]deliveryPlanStyleRule{}}.writesViewSettings())
}

// ── flatten ───────────────────────────────────────────────────────────────────

func TestDeliveryPlanFlattenClauses_FillsWhatTheServiceLeavesOut(t *testing.T) {
	list, diags := deliveryPlanFlattenClauses(context.Background(), &[]azwork.FilterClause{
		{FieldName: converter.String("System.Tags"), Operator: converter.String("Contains"), Value: converter.String("x")},
		{FieldName: converter.String("System.State"), Index: converter.Int(1), LogicalOperator: converter.String("AND"), Operator: converter.String("="), Value: converter.String("Active")},
	})
	require.False(t, diags.HasError(), "%v", diags)
	var got []deliveryPlanClauseModel
	require.False(t, list.ElementsAs(context.Background(), &got, false).HasError())
	require.Len(t, got, 2)
	assert.Equal(t, int64(0), got[0].Index.ValueInt64(), "the service leaves out an index of 0")
	assert.Equal(t, "", got[0].LogicalOperator.ValueString())
	assert.False(t, got[0].LogicalOperator.IsNull())
	assert.Equal(t, int64(1), got[1].Index.ValueInt64())
	assert.Equal(t, "AND", got[1].LogicalOperator.ValueString())
}

func TestDeliveryPlanFlattenClauses_NoneIsAnEmptyListNeverNull(t *testing.T) {
	for _, in := range []*[]azwork.FilterClause{nil, {}} {
		list, diags := deliveryPlanFlattenClauses(context.Background(), in)
		require.False(t, diags.HasError())
		assert.False(t, list.IsNull())
		assert.Empty(t, list.Elements())
	}
}

func TestDeliveryPlanFlattenMarkers_KeepsTheWrittenSpellingOfAnInstant(t *testing.T) {
	when := time.Date(2031, 1, 31, 0, 0, 0, 0, time.UTC)
	api := &[]azwork.Marker{{Color: converter.String("#f00"), Date: &azuredevops.Time{Time: when}, Label: converter.String("Launch")}}

	prior := deliveryPlanViewTestMarkerList(t, deliveryPlanMarkerModel{
		Color: types.StringValue("#f00"), Date: types.StringValue("2031-01-31T02:00:00+02:00"), Label: types.StringValue("Launch"),
	})
	list, diags := deliveryPlanFlattenMarkers(context.Background(), api, prior)
	require.False(t, diags.HasError())
	var got []deliveryPlanMarkerModel
	require.False(t, list.ElementsAs(context.Background(), &got, false).HasError())
	assert.Equal(t, "2031-01-31T02:00:00+02:00", got[0].Date.ValueString())

	// A different instant, or no prior, reads in UTC.
	other := deliveryPlanViewTestMarkerList(t, deliveryPlanMarkerModel{
		Color: types.StringValue("#f00"), Date: types.StringValue("2031-02-01T00:00:00Z"), Label: types.StringValue("Launch"),
	})
	for _, p := range []types.List{other, types.ListNull(deliveryPlanMarkerObjectType)} {
		list, diags = deliveryPlanFlattenMarkers(context.Background(), api, p)
		require.False(t, diags.HasError())
		require.False(t, list.ElementsAs(context.Background(), &got, false).HasError())
		assert.Equal(t, "2031-01-31T00:00:00Z", got[0].Date.ValueString())
	}
}

func TestDeliveryPlanFlattenMarkers_NoneIsAnEmptyListNeverNull(t *testing.T) {
	list, diags := deliveryPlanFlattenMarkers(context.Background(), nil, types.ListNull(deliveryPlanMarkerObjectType))
	require.False(t, diags.HasError())
	assert.False(t, list.IsNull())
	assert.Empty(t, list.Elements())
}

func TestDeliveryPlanFlattenStyleRules(t *testing.T) {
	var rules []deliveryPlanStyleRule
	require.NoError(t, json.Unmarshal([]byte(`[
		{"name": "On", "isEnabled": "True", "filter": "[System.Tags] Contains 'x'", "clauses": [{"fieldName": "System.Tags", "operator": "Contains", "value": "x"}], "settings": {"title-color": "#333"}},
		{"name": "Bare", "isEnabled": "False"}
	]`), &rules))

	list, diags := deliveryPlanFlattenStyleRules(context.Background(), &rules, types.ListNull(deliveryPlanStyleRuleObjectType))
	require.False(t, diags.HasError(), "%v", diags)
	var got []deliveryPlanStyleRuleModel
	require.False(t, list.ElementsAs(context.Background(), &got, false).HasError())
	require.Len(t, got, 2)
	assert.True(t, got[0].IsEnabled.ValueBool())
	assert.Equal(t, "[System.Tags] Contains 'x'", got[0].Filter.ValueString())
	assert.Len(t, got[0].Clauses.Elements(), 1)
	assert.Equal(t, "#333", got[0].Settings.Elements()["title-color"].(types.String).ValueString())
	assert.False(t, got[1].IsEnabled.ValueBool())
	assert.Equal(t, "", got[1].Filter.ValueString(), "no filter reads as the empty default, not null")
	assert.False(t, got[1].Filter.IsNull())
	assert.Empty(t, got[1].Clauses.Elements())
	assert.True(t, got[1].Settings.IsNull(), "settings the plan left out stay null")
}

func TestDeliveryPlanFlattenStyleRules_EmptySettingsKeepAnEmptyMapWhenTheplanWroteOne(t *testing.T) {
	emptyMap, diags := types.MapValueFrom(context.Background(), types.StringType, map[string]string{})
	require.False(t, diags.HasError())
	prior := deliveryPlanViewTestRuleList(t, deliveryPlanStyleRuleModel{
		Name: types.StringValue("r"), IsEnabled: types.BoolValue(true), Filter: types.StringValue(""),
		Clauses: deliveryPlanViewTestClauseList(t), Settings: emptyMap,
	})
	list, diags := deliveryPlanFlattenStyleRules(context.Background(), &[]deliveryPlanStyleRule{{Name: converter.String("r")}}, prior)
	require.False(t, diags.HasError())
	var got []deliveryPlanStyleRuleModel
	require.False(t, list.ElementsAs(context.Background(), &got, false).HasError())
	assert.False(t, got[0].Settings.IsNull())
	assert.Empty(t, got[0].Settings.Elements())
}

func TestDeliveryPlanFlatten_DescriptionDatesRevisionAndIdentities(t *testing.T) {
	created := time.Date(2026, 12, 7, 11, 28, 2, 990_000_000, time.UTC)
	plan := deliveryPlanTestAPIPlan(t, "plan", 4, nil, nil)
	plan.Description = converter.String("about")
	plan.CreatedDate = &azuredevops.Time{Time: created}
	plan.ModifiedDate = &azuredevops.Time{Time: created.Add(time.Minute)}
	plan.CreatedByIdentity = deliveryPlanTestIdentity("Fabrikam Admin", "id-1")
	plan.ModifiedByIdentity = deliveryPlanTestIdentity("Contoso Editor", "id-2")

	model := deliveryPlanTestNullModel()
	diags := deliveryPlanFlatten(context.Background(), plan, &model)
	require.False(t, diags.HasError(), "%v", diags)

	assert.Equal(t, "about", model.Description.ValueString())
	assert.Equal(t, "2026-12-07T11:28:02.99Z", model.CreatedDate.ValueString())
	assert.Equal(t, "2026-12-07T11:29:02.99Z", model.ModifiedDate.ValueString())
	assert.Equal(t, int64(4), model.Revision.ValueInt64())
	assert.Equal(t, "id-1", model.CreatedBy.Attributes()["id"].(types.String).ValueString())
	assert.Equal(t, "Contoso Editor", model.ModifiedBy.Attributes()["display_name"].(types.String).ValueString())
	assert.Equal(t, "id-2", model.ModifiedBy.Attributes()["id"].(types.String).ValueString())
	assert.False(t, model.Criteria.IsNull(), "no criteria is an empty list")
	assert.Empty(t, model.Criteria.Elements())
	assert.Empty(t, model.Markers.Elements())
	assert.Empty(t, model.StyleSettings.Elements())
}

func TestDeliveryPlanFlattenDescription(t *testing.T) {
	assert.True(t, deliveryPlanFlattenDescription(nil, types.StringNull()).IsNull())
	assert.True(t, deliveryPlanFlattenDescription(nil, types.StringUnknown()).IsNull())
	assert.Equal(t, "x", deliveryPlanFlattenDescription(converter.String("x"), types.StringValue("y")).ValueString())
	// An emptied description reads back as null; one the plan wrote as "" keeps it.
	assert.Equal(t, "", deliveryPlanFlattenDescription(nil, types.StringValue("")).ValueString())
	assert.False(t, deliveryPlanFlattenDescription(nil, types.StringValue("")).IsNull())
}

// ── satisfaction (eventual consistency) ──────────────────────────────────────

func TestDeliveryPlanSatisfied_ChecksTheViewSettings(t *testing.T) {
	ctx := context.Background()
	when := time.Date(2031, 1, 31, 0, 0, 0, 0, time.UTC)
	want := deliveryPlanTestNullModel()
	want.Name = types.StringValue("plan")
	want.Description = types.StringValue("about")
	want.Criteria = deliveryPlanViewTestClauseList(t, deliveryPlanViewTestClause("System.Tags", "Contains", "x"))
	want.Markers = deliveryPlanViewTestMarkerList(t, deliveryPlanMarkerModel{
		Color: types.StringValue("#f00"), Date: types.StringValue("2031-01-31T02:00:00+02:00"), Label: types.StringValue("Launch"),
	})

	fresh := deliveryPlanTestAPIPlan(t, "plan", 2, nil, map[string]interface{}{
		"criteria": []interface{}{map[string]interface{}{"fieldName": "System.Tags", "operator": "Contains", "value": "x"}},
		"markers":  []interface{}{map[string]interface{}{"color": "#f00", "date": when.Format(time.RFC3339), "label": "Launch"}},
	})
	fresh.Description = converter.String("about")
	assert.True(t, deliveryPlanSatisfied(ctx, &want, fresh), "an offset spelling of the same instant is satisfied")

	staleCriteria := deliveryPlanTestAPIPlan(t, "plan", 2, nil, map[string]interface{}{
		"markers": []interface{}{map[string]interface{}{"color": "#f00", "date": when.Format(time.RFC3339), "label": "Launch"}},
	})
	staleCriteria.Description = converter.String("about")
	assert.False(t, deliveryPlanSatisfied(ctx, &want, staleCriteria), "criteria not shown yet")

	staleDescription := deliveryPlanTestAPIPlan(t, "plan", 2, nil, map[string]interface{}{
		"criteria": []interface{}{map[string]interface{}{"fieldName": "System.Tags", "operator": "Contains", "value": "x"}},
		"markers":  []interface{}{map[string]interface{}{"color": "#f00", "date": when.Format(time.RFC3339), "label": "Launch"}},
	})
	staleDescription.Description = converter.String("older")
	assert.False(t, deliveryPlanSatisfied(ctx, &want, staleDescription), "description not shown yet")
}

func deliveryPlanTestIdentity(displayName, id string) *webapi.IdentityRef {
	return &webapi.IdentityRef{DisplayName: converter.String(displayName), Id: converter.String(id)}
}
