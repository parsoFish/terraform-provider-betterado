//go:build all || resource_notification_subscription

package notification

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
)

func notifSubFilterTestClause(field, value string, extra map[string]attr.Value) types.Object {
	values := map[string]attr.Value{
		"field_name":       types.StringValue(field),
		"value":            types.StringValue(value),
		"operator":         types.StringNull(),
		"index":            types.Int64Null(),
		"logical_operator": types.StringNull(),
	}
	for k, v := range extra {
		values[k] = v
	}
	return types.ObjectValueMust(notifSubClauseAttrTypes(), values)
}

func notifSubFilterTestClauses(clauses ...types.Object) types.List {
	elements := make([]attr.Value, 0, len(clauses))
	for _, c := range clauses {
		elements = append(elements, c)
	}
	return types.ListValueMust(types.ObjectType{AttrTypes: notifSubClauseAttrTypes()}, elements)
}

func notifSubFilterTestGroups(groups ...[3]int64) types.List {
	elements := make([]attr.Value, 0, len(groups))
	for _, g := range groups {
		elements = append(elements, types.ObjectValueMust(notifSubGroupAttrTypes(), map[string]attr.Value{
			"start": types.Int64Value(g[0]), "end": types.Int64Value(g[1]), "level": types.Int64Value(g[2]),
		}))
	}
	return types.ListValueMust(types.ObjectType{AttrTypes: notifSubGroupAttrTypes()}, elements)
}

// notifSubFilterTestConfigGroups builds configured groups: start and end only, the level is the service's.
func notifSubFilterTestConfigGroups(ranges ...[2]int64) types.List {
	elements := make([]attr.Value, 0, len(ranges))
	for _, r := range ranges {
		elements = append(elements, types.ObjectValueMust(notifSubGroupAttrTypes(), map[string]attr.Value{
			"start": types.Int64Value(r[0]), "end": types.Int64Value(r[1]), "level": types.Int64Null(),
		}))
	}
	return types.ListValueMust(types.ObjectType{AttrTypes: notifSubGroupAttrTypes()}, elements)
}

func notifSubFilterTestStringSet(values ...string) types.Set {
	elements := make([]attr.Value, 0, len(values))
	for _, v := range values {
		elements = append(elements, types.StringValue(v))
	}
	return types.SetValueMust(types.StringType, elements)
}

// notifSubFilterTestConfig is a configuration that sets nothing but what the test adds.
func notifSubFilterTestConfig(mutate func(*notificationSubscriptionModel)) notificationSubscriptionModel {
	model := notifSubTestPlannedModel()
	notifSubTestNullFilterConfig(&model)
	if mutate != nil {
		mutate(&model)
	}
	return model
}

func notifSubFilterTestValidate(t *testing.T, config notificationSubscriptionModel) []string {
	t.Helper()
	resp := &resource.ValidateConfigResponse{}
	notifSubTestResource(t, nil).ValidateConfig(context.Background(), resource.ValidateConfigRequest{
		Config: tfsdk.Config{Schema: notifSubTestSchema(t), Raw: notifSubTestRaw(t, config)},
	}, resp)
	var summaries []string
	for _, d := range resp.Diagnostics.Errors() {
		summaries = append(summaries, d.Summary()+": "+d.Detail())
	}
	return summaries
}

// ── notification-007: subscriber_id is an identity GUID ───────────────────────

func TestNotifSubFilter_SubscriberIDValidator(t *testing.T) {
	assert.True(t, notifSubTestValidates(t, "subscriber_id", notifSubTestSubscriberID))
	assert.True(t, notifSubTestValidates(t, "subscriber_id", "0532AB9E-1C40-4EFD-9906-B50D10FE13C2"))
	for _, bad := range []string{"", "aad.OTU5ZTNkYzMtMDZkYi03YjRmLWI5NGUtNTJhZjdkMTVjMTQ0", "abby@kel.so", "0532ab9e1c404efd9906b50d10fe13c2"} {
		assert.False(t, notifSubTestValidates(t, "subscriber_id", bad), "subscriber_id %q must be rejected", bad)
	}
	description := notifSubTestSchema(t).Attributes["subscriber_id"].GetDescription()
	assert.Contains(t, description, "UUID")
	assert.NotContains(t, description, "descriptor of")
}

// ── notification-061 / 043: subscriber and user settings read-back ────────────

func TestNotifSubFilter_SubscriberAndUserSettingsReadBack(t *testing.T) {
	sub := notifSubTestAPISubscription("1")
	deleted, optedOut := true, true
	sub.Subscriber.IsDeletedInOrigin = &deleted
	sub.UserSettings = &notificationapi.SubscriptionUserSettings{OptedOut: &optedOut}
	model := notifSubTestPlannedModel()
	flattenNotificationSubscription(sub, &model)
	assert.Equal(t, types.BoolValue(true), model.SubscriberIsDeletedInOrigin)
	assert.Equal(t, types.BoolValue(true), model.UserSettings.Attributes()["opted_out"])

	plain := notifSubTestPlannedModel()
	flattenNotificationSubscription(notifSubTestAPISubscription("2"), &plain)
	assert.True(t, plain.SubscriberIsDeletedInOrigin.IsNull(), "an absent flag is null, not unknown")
	assert.True(t, plain.UserSettings.IsNull(), "a personal subscription has no user settings")
}

// ── notification-034 / 035: Actor roles ───────────────────────────────────────

func TestNotifSubFilter_ActorRolesAreSentAndReadBack(t *testing.T) {
	model := notifSubTestPlannedModel()
	model.FilterType = types.StringValue("Actor")
	model.FilterInclusions = notifSubFilterTestStringSet("Created By", "Assigned To")
	model.FilterExclusions = types.SetUnknown(types.StringType)

	create := expandNotificationSubscription(&model).Filter
	assert.Equal(t, "Actor", *create.Type)
	assert.Equal(t, []string{"Assigned To", "Created By"}, *create.Inclusions, "roles are sent sorted")
	assert.Nil(t, create.Exclusions, "an unknown set is not sent")
	assert.Equal(t, notifSubTestEventType, *create.EventType)
	assert.Equal(t, "Actor", *expandNotificationSubscriptionUpdate(&model).Filter.Type)

	sub := notifSubTestAPISubscription("3")
	actor := "Actor"
	sub.Filter.Type = &actor
	sub.Filter.Inclusions = &[]string{"Assigned To"}
	sub.Filter.Exclusions = &[]string{}
	flattenNotificationSubscription(sub, &model)
	assert.Equal(t, notifSubFilterTestStringSet("Assigned To"), model.FilterInclusions)
	assert.Equal(t, types.SetValueMust(types.StringType, []attr.Value{}), model.FilterExclusions, "the service reports no exclusions as an empty list")

	plain := notifSubTestPlannedModel()
	flattenNotificationSubscription(notifSubTestAPISubscription("4"), &plain)
	assert.True(t, plain.FilterInclusions.IsNull() && plain.FilterExclusions.IsNull(), "an Expression filter has no roles")
}

func TestNotifSubFilter_ExpressionFilterSendsNoRoles(t *testing.T) {
	model := notifSubTestPlannedModel()
	model.FilterType = types.StringValue("Expression")
	model.FilterInclusions = notifSubFilterTestStringSet("Assigned To")
	filter := expandNotificationSubscription(&model).Filter
	assert.Nil(t, filter.Inclusions, "the service ignores roles on an Expression filter, so none are sent")
}

func TestNotifSubFilter_ValidateConfigRoles(t *testing.T) {
	actor := func(m *notificationSubscriptionModel) { m.FilterType = types.StringValue("Actor") }
	assert.Empty(t, notifSubFilterTestValidate(t, notifSubFilterTestConfig(func(m *notificationSubscriptionModel) {
		actor(m)
		m.FilterInclusions = notifSubFilterTestStringSet("Assigned To")
		m.FilterExclusions = notifSubFilterTestStringSet("Created By")
	})))
	assert.NotEmpty(t, notifSubFilterTestValidate(t, notifSubFilterTestConfig(actor)), "Actor without inclusions is refused by the service")
	assert.NotEmpty(t, notifSubFilterTestValidate(t, notifSubFilterTestConfig(func(m *notificationSubscriptionModel) {
		m.FilterInclusions = notifSubFilterTestStringSet("Assigned To")
	})), "roles on the default Expression filter are ignored by the service")
	assert.NotEmpty(t, notifSubFilterTestValidate(t, notifSubFilterTestConfig(func(m *notificationSubscriptionModel) {
		m.FilterType = types.StringValue("Expression")
		m.FilterExclusions = notifSubFilterTestStringSet("Created By")
	})))
}

// ── notification-036 / 037 / 038: Artifact (follow) filter ────────────────────

func notifSubFilterTestArtifactModel() notificationSubscriptionModel {
	model := notifSubTestPlannedModel()
	model.SubscriptionType = types.StringValue("")
	model.ChannelType = types.StringValue("User")
	model.FilterType = types.StringValue("Artifact")
	model.FilterArtifactID = types.StringValue("452")
	model.FilterArtifactType = types.StringValue("WorkItem")
	return model
}

func TestNotifSubFilter_ArtifactIsSentWithoutAnEventType(t *testing.T) {
	model := notifSubFilterTestArtifactModel()
	filter := expandNotificationSubscription(&model).Filter
	assert.Equal(t, "Artifact", *filter.Type)
	assert.Nil(t, filter.EventType, "a follow subscription carries no event type")
	assert.Equal(t, "452", *filter.ArtifactId)
	assert.Equal(t, "WorkItem", *filter.ArtifactType)
	assert.Nil(t, filter.ArtifactUri, "the service refuses a URI together with an id and a type")

	// The service refuses the URI alone as well (live: "cannot follow artifact ... It either does not
	// exist or you do not have access to it"), so a URI in the model is never sent.
	withURI := notifSubFilterTestArtifactModel()
	withURI.FilterArtifactID, withURI.FilterArtifactType = types.StringNull(), types.StringNull()
	withURI.FilterArtifactURI = types.StringValue("vstfs:///WorkItemTracking/WorkItem/452")
	uriFilter := expandNotificationSubscription(&withURI).Filter
	assert.Nil(t, uriFilter.ArtifactUri)
	assert.Nil(t, uriFilter.ArtifactId)
}

func TestNotifSubFilter_UpdateOmitsTheFilterOfAFollowSubscription(t *testing.T) {
	model := notifSubFilterTestArtifactModel()
	assert.Nil(t, expandNotificationSubscriptionUpdate(&model).Filter,
		"the service answers an update that carries the filter of a follow subscription with 'cannot be updated'")
	model.FilterType = types.StringValue("Expression")
	assert.NotNil(t, expandNotificationSubscriptionUpdate(&model).Filter)
}

func TestNotifSubFilter_ArtifactReadBack(t *testing.T) {
	model := notifSubFilterTestArtifactModel()
	model.FilterArtifactURI = types.StringUnknown()
	sub := notifSubTestAPISubscription("5")
	artifact, empty := "Artifact", ""
	id, artifactType, uri := "452", "WorkItem", "vstfs:///WorkItemTracking/WorkItem/452"
	sub.Filter = &notificationapi.ISubscriptionFilter{
		Type: &artifact, EventType: &empty, ArtifactId: &id, ArtifactType: &artifactType, ArtifactUri: &uri,
	}
	flattenNotificationSubscription(sub, &model)
	assert.Equal(t, "", model.SubscriptionType.ValueString())
	assert.Equal(t, "452", model.FilterArtifactID.ValueString())
	assert.Equal(t, "WorkItem", model.FilterArtifactType.ValueString())
	assert.Equal(t, uri, model.FilterArtifactURI.ValueString(), "the service fills in the URI")
	assert.True(t, model.FilterCriteria.IsNull(), "a follow subscription has no criteria")
	assert.True(t, model.FilterClause.IsNull())
}

func TestNotifSubFilter_ValidateConfigArtifact(t *testing.T) {
	valid := func(m *notificationSubscriptionModel) {
		m.SubscriptionType = types.StringValue("")
		m.FilterType = types.StringValue("Artifact")
		m.FilterArtifactID, m.FilterArtifactType = types.StringValue("1"), types.StringValue("WorkItem")
	}
	assert.Empty(t, notifSubFilterTestValidate(t, notifSubFilterTestConfig(valid)))
	for name, mutate := range map[string]func(*notificationSubscriptionModel){
		"no artifact": func(m *notificationSubscriptionModel) {
			m.FilterArtifactID, m.FilterArtifactType = types.StringNull(), types.StringNull()
		},
		"id without type": func(m *notificationSubscriptionModel) { m.FilterArtifactType = types.StringNull() },
		"event type":      func(m *notificationSubscriptionModel) { m.SubscriptionType = types.StringValue(notifSubTestEventType) },
		"criteria":        func(m *notificationSubscriptionModel) { m.FilterCriteria = types.StringValue(`{}`) },
		"roles": func(m *notificationSubscriptionModel) {
			m.FilterInclusions = notifSubFilterTestStringSet("Assigned To")
		},
		"structured criteria": func(m *notificationSubscriptionModel) {
			m.FilterClause = notifSubFilterTestClauses(notifSubFilterTestClause("a", "b", nil))
		},
	} {
		assert.NotEmpty(t, notifSubFilterTestValidate(t, notifSubFilterTestConfig(func(m *notificationSubscriptionModel) {
			valid(m)
			mutate(m)
		})), "%s must be refused", name)
	}
	assert.NotEmpty(t, notifSubFilterTestValidate(t, notifSubFilterTestConfig(func(m *notificationSubscriptionModel) {
		m.FilterArtifactID = types.StringValue("1")
	})), "artifact attributes on an Expression filter are not stored by the service")
}

func TestNotifSubFilter_ArtifactChangesRequireReplace(t *testing.T) {
	for _, attrName := range []string{"filter_artifact_id", "filter_artifact_type"} {
		assert.True(t, notifSubTestRequiresReplace(t, attrName, "1", "2"), "%s change must force replacement", attrName)
		assert.False(t, notifSubTestRequiresReplace(t, attrName, "1", "1"))
	}
	assert.True(t, notifSubTestRequiresReplace(t, "filter_type", "Artifact", "Expression"))
	assert.True(t, notifSubTestRequiresReplace(t, "filter_type", "Expression", "Artifact"))
	assert.False(t, notifSubTestRequiresReplace(t, "filter_type", "Expression", "Actor"), "Expression and Actor update in place")
	assert.False(t, notifSubTestRequiresReplace(t, "filter_type", "Actor", "Expression"))
}

func TestNotifSubFilter_ArtifactURIIsComputedOnly(t *testing.T) {
	attribute, ok := notifSubTestSchema(t).Attributes["filter_artifact_uri"].(schema.StringAttribute)
	require.True(t, ok)
	assert.True(t, attribute.Computed)
	assert.False(t, attribute.Optional, "the service refuses every write that carries the URI")
	assert.False(t, attribute.Required)
}

func TestNotifSubFilter_ArtifactURIKeepsStateOnlyForTheSameArtifact(t *testing.T) {
	const uri = "vstfs:///WorkItemTracking/WorkItem/452"
	run := func(plannedID, plannedType types.String) types.String {
		prior := notifSubFilterTestArtifactModel()
		prior.FilterArtifactURI = types.StringValue(uri)
		planned := notifSubFilterTestArtifactModel()
		planned.FilterArtifactID, planned.FilterArtifactType = plannedID, plannedType
		planned.FilterArtifactURI = types.StringUnknown()
		resp := &planmodifier.StringResponse{PlanValue: types.StringUnknown()}
		notifSubArtifactURIPlanModifier{}.PlanModifyString(context.Background(), planmodifier.StringRequest{
			Path:       path.Root("filter_artifact_uri"),
			Plan:       tfsdk.Plan{Schema: notifSubTestSchema(t), Raw: notifSubTestRaw(t, planned)},
			State:      tfsdk.State{Schema: notifSubTestSchema(t), Raw: notifSubTestRaw(t, prior)},
			StateValue: prior.FilterArtifactURI, PlanValue: types.StringUnknown(),
		}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		return resp.PlanValue
	}
	assert.Equal(t, types.StringValue(uri), run(types.StringValue("452"), types.StringValue("WorkItem")), "same artifact keeps the URI")
	assert.True(t, run(types.StringValue("999"), types.StringValue("WorkItem")).IsUnknown(), "a different artifact replaces the subscription")
	assert.True(t, run(types.StringUnknown(), types.StringValue("WorkItem")).IsUnknown(), "an id known after apply leaves the URI unknown")
}

func TestNotifSubFilter_FilterTypeReplaceIgnoresUnknownPlan(t *testing.T) {
	resp := &planmodifier.StringResponse{}
	notifSubFilterTypeRequiresReplace().PlanModifyString(context.Background(), planmodifier.StringRequest{
		StateValue: types.StringValue("Artifact"), PlanValue: types.StringUnknown(),
	}, resp)
	assert.False(t, resp.RequiresReplace)
}

// ── notification-025..033: structured criteria ────────────────────────────────

func TestNotifSubFilter_CanonicalFromConfigFillsDefaults(t *testing.T) {
	config := notifSubFilterTestConfig(func(m *notificationSubscriptionModel) {
		m.FilterClause = notifSubFilterTestClauses(
			notifSubFilterTestClause("System.WorkItemType", "Bug", nil),
			notifSubFilterTestClause("System.State", "Active", map[string]attr.Value{
				"logical_operator": types.StringValue("And"), "operator": types.StringValue("<>"),
			}),
			notifSubFilterTestClause("System.Title", "x", map[string]attr.Value{
				"logical_operator": types.StringValue("Or"), "index": types.Int64Value(7),
			}),
		)
		m.FilterGroup = notifSubFilterTestConfigGroups([2]int64{2, 3}, [2]int64{1, 3})
	})
	canonical, known := notifSubCanonicalFromConfig(&config)
	require.True(t, known)
	require.Len(t, canonical.Clauses, 3)
	assert.Equal(t, notifSubCriteriaCanonicalClause{FieldName: "System.WorkItemType", Value: "Bug", Operator: "=", Index: 1}, canonical.Clauses[0])
	assert.Equal(t, notifSubCriteriaCanonicalClause{FieldName: "System.State", Value: "Active", Operator: "<>", LogicalOperator: "And", Index: 2}, canonical.Clauses[1])
	assert.Equal(t, 7, canonical.Clauses[2].Index, "a configured index wins over the position")
	assert.Equal(t, []notifSubCriteriaCanonicalGroup{{Start: 2, End: 3, Level: 0}, {Start: 1, End: 3, Level: 1}}, canonical.Groups,
		"the levels are the service's: derived from the nesting")
	assert.Equal(t, 1, canonical.MaxGroupLevel, "the maximum is the deepest level")
}

func TestNotifSubFilter_NormalizeGroupsMirrorsTheService(t *testing.T) {
	// Live: one group written with level 1 reads back level 0 and maximum 0; the nested pair
	// {1,3} level 0 / {2,3} level 1 reads back {2,3} level 0 then {1,3} level 1.
	groups, deepest := notifSubCriteriaNormalizeGroups([]notifSubCriteriaCanonicalGroup{{Start: 1, End: 2, Level: 1}})
	assert.Equal(t, []notifSubCriteriaCanonicalGroup{{Start: 1, End: 2, Level: 0}}, groups)
	assert.Equal(t, 0, deepest)

	groups, deepest = notifSubCriteriaNormalizeGroups([]notifSubCriteriaCanonicalGroup{{Start: 1, End: 3}, {Start: 2, End: 3, Level: 1}})
	assert.Equal(t, []notifSubCriteriaCanonicalGroup{{Start: 2, End: 3, Level: 0}, {Start: 1, End: 3, Level: 1}}, groups)
	assert.Equal(t, 1, deepest)

	groups, deepest = notifSubCriteriaNormalizeGroups([]notifSubCriteriaCanonicalGroup{{Start: 4, End: 5}, {Start: 1, End: 2}, {Start: 1, End: 5}})
	assert.Equal(t, []notifSubCriteriaCanonicalGroup{{Start: 1, End: 2, Level: 0}, {Start: 4, End: 5, Level: 0}, {Start: 1, End: 5, Level: 1}}, groups)
	assert.Equal(t, 1, deepest)

	groups, deepest = notifSubCriteriaNormalizeGroups(nil)
	assert.Empty(t, groups)
	assert.Equal(t, 0, deepest)
}

func TestNotifSubFilter_SemanticEqualityIgnoresWrittenLevels(t *testing.T) {
	configured := `{"clauses":[{"fieldName":"a","value":"1"},{"fieldName":"b","value":"2"}],"groups":[{"start":1,"end":2,"level":1}],"maxGroupLevel":4}`
	zero, one, two := 0, 1, 2
	field, value1, value2, op, logical := "a", "1", "2", "=", ""
	fieldB := "b"
	actual := &notificationapi.ExpressionFilterModel{
		Clauses: &[]notificationapi.ExpressionFilterClause{
			{FieldName: &field, Value: &value1, Operator: &op, LogicalOperator: &logical, Index: &one},
			{FieldName: &fieldB, Value: &value2, Operator: &op, LogicalOperator: &logical, Index: &two},
		},
		Groups:        &[]notificationapi.ExpressionFilterGroup{{Start: &one, End: &two, Level: &zero}},
		MaxGroupLevel: &zero,
	}
	assert.True(t, notifSubCriteriaSemanticallyEqual(configured, actual),
		"the service derives levels and the maximum, so the written ones must not read as a difference")
}

func TestNotifSubFilter_CanonicalFromConfigReportsUnknowns(t *testing.T) {
	config := notifSubFilterTestConfig(func(m *notificationSubscriptionModel) {
		m.FilterClause = notifSubFilterTestClauses(notifSubFilterTestClause("f", "v", map[string]attr.Value{"value": types.StringUnknown()}))
	})
	_, known := notifSubCanonicalFromConfig(&config)
	assert.False(t, known, "a clause value that is not known yet leaves the criteria undecided")
}

// notifSubFilterTestPlan runs ModifyPlan on a planned model and returns the resulting plan.
func notifSubFilterTestPlan(t *testing.T, config, plan notificationSubscriptionModel, state *notificationSubscriptionModel) notificationSubscriptionModel {
	t.Helper()
	ctx := context.Background()
	sch := notifSubTestSchema(t)
	req := resource.ModifyPlanRequest{
		Config: tfsdk.Config{Schema: sch, Raw: notifSubTestRaw(t, config)},
		Plan:   tfsdk.Plan{Schema: sch, Raw: notifSubTestRaw(t, plan)},
		State:  tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)},
	}
	if state != nil {
		req.State = tfsdk.State{Schema: sch, Raw: notifSubTestRaw(t, *state)}
	}
	resp := &resource.ModifyPlanResponse{Plan: req.Plan}
	notifSubTestResource(t, nil).ModifyPlan(ctx, req, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got notificationSubscriptionModel
	require.False(t, resp.Plan.Get(ctx, &got).HasError())
	return got
}

func TestNotifSubFilter_PlanDerivesCriteriaFromStructuredConfig(t *testing.T) {
	config := notifSubFilterTestConfig(func(m *notificationSubscriptionModel) {
		m.FilterClause = notifSubFilterTestClauses(notifSubFilterTestClause("System.WorkItemType", "Bug", nil))
	})
	plan := notifSubTestPlannedModel()
	plan.FilterClause = config.FilterClause
	plan.FilterGroup = config.FilterGroup // the structured lists are configuration only: never unknown
	plan.ChannelAddress, plan.ChannelUseCustomAddress = types.StringNull(), types.BoolValue(false)

	got := notifSubFilterTestPlan(t, config, plan, nil)
	assert.Equal(t,
		`{"clauses":[{"logicalOperator":"","fieldName":"System.WorkItemType","operator":"=","value":"Bug","index":1}],"groups":[],"maxGroupLevel":0}`,
		got.FilterCriteria.ValueString(), "filter_criteria is planned as the canonical form of the structured criteria")
	assert.Equal(t, types.Int64Value(0), got.FilterMaxGroupLevel)
	clause := got.FilterClause.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("="), clause["operator"])
	assert.Equal(t, types.Int64Value(1), clause["index"])
	assert.Equal(t, types.StringValue(""), clause["logical_operator"])

	assert.True(t, got.FilterGroup.IsNull(), "groups that are not configured stay null: they are configuration only")

	// The planned value is what a flatten of the same criteria reads back, so apply is consistent.
	sub := notifSubTestAPISubscription("6")
	sub.Filter.Criteria = mustNotifSubCriteriaParse(t, got.FilterCriteria.ValueString())
	flat := got
	flattenNotificationSubscription(sub, &flat)
	assert.Equal(t, got.FilterCriteria, flat.FilterCriteria)
	assert.Equal(t, got.FilterClause, flat.FilterClause)
	assert.Equal(t, got.FilterGroup, flat.FilterGroup)
	assert.Equal(t, got.FilterMaxGroupLevel, flat.FilterMaxGroupLevel)
}

func TestNotifSubFilter_PlanPlansTheGroupsWithTheLevelsTheServiceDerives(t *testing.T) {
	config := notifSubFilterTestConfig(func(m *notificationSubscriptionModel) {
		m.FilterClause = notifSubFilterTestClauses(
			notifSubFilterTestClause("a", "1", nil), notifSubFilterTestClause("b", "2", nil), notifSubFilterTestClause("c", "3", nil),
		)
		m.FilterGroup = notifSubFilterTestConfigGroups([2]int64{2, 3}, [2]int64{1, 3})
	})
	plan := notifSubTestPlannedModel()
	plan.FilterClause, plan.FilterGroup = config.FilterClause, config.FilterGroup
	plan.ChannelAddress, plan.ChannelUseCustomAddress = types.StringNull(), types.BoolValue(false)

	got := notifSubFilterTestPlan(t, config, plan, nil)
	assert.Equal(t, notifSubFilterTestGroups([3]int64{2, 3, 0}, [3]int64{1, 3, 1}), got.FilterGroup)
	assert.Equal(t, types.Int64Value(1), got.FilterMaxGroupLevel)
}

func TestNotifSubFilter_FlattenKeepsStructuredValuesNullUnlessConfigured(t *testing.T) {
	sub := notifSubTestAPISubscription("12")
	field, value, op, logical := "System.WorkItemType", "Bug", "=", ""
	index := 1
	sub.Filter.Criteria = &notificationapi.ExpressionFilterModel{
		Clauses: &[]notificationapi.ExpressionFilterClause{{FieldName: &field, Value: &value, Operator: &op, LogicalOperator: &logical, Index: &index}},
	}
	// Not configured (an import, or the JSON spelling): the criteria are in filter_criteria only.
	imported := notifSubTestPlannedModel()
	imported.FilterClause = types.ListNull(types.ObjectType{AttrTypes: notifSubClauseAttrTypes()})
	imported.FilterGroup = types.ListNull(types.ObjectType{AttrTypes: notifSubGroupAttrTypes()})
	flattenNotificationSubscription(sub, &imported)
	assert.True(t, imported.FilterClause.IsNull() && imported.FilterGroup.IsNull())
	assert.False(t, imported.FilterCriteria.IsNull(), "the criteria are still read into filter_criteria")
	assert.Equal(t, types.Int64Value(0), imported.FilterMaxGroupLevel)

	// Configured: they are read back from the service.
	configured := notifSubTestPlannedModel()
	configured.FilterClause = notifSubFilterTestClauses(notifSubFilterTestClause("old", "old", nil))
	configured.FilterGroup = types.ListNull(types.ObjectType{AttrTypes: notifSubGroupAttrTypes()})
	flattenNotificationSubscription(sub, &configured)
	require.Len(t, configured.FilterClause.Elements(), 1)
	assert.Equal(t, types.StringValue("Bug"), configured.FilterClause.Elements()[0].(types.Object).Attributes()["value"])

	// Configured, but the criteria were cleared out of band: the drift shows.
	drifted := notifSubTestPlannedModel()
	drifted.FilterClause = notifSubFilterTestClauses(notifSubFilterTestClause("a", "b", nil))
	flattenNotificationSubscription(notifSubTestAPISubscription("13"), &drifted)
	assert.True(t, drifted.FilterClause.IsNull())
}

func mustNotifSubCriteriaParse(t *testing.T, raw string) *notificationapi.ExpressionFilterModel {
	t.Helper()
	parsed, err := notifSubCriteriaParse(raw)
	require.NoError(t, err)
	return parsed
}

func TestNotifSubFilter_PlanLeavesCriteriaUnknownWhileClausesAreUnknown(t *testing.T) {
	config := notifSubFilterTestConfig(func(m *notificationSubscriptionModel) {
		m.FilterClause = notifSubFilterTestClauses(notifSubFilterTestClause("f", "v", map[string]attr.Value{"value": types.StringUnknown()}))
	})
	plan := notifSubTestPlannedModel()
	plan.FilterClause = config.FilterClause
	plan.ChannelAddress, plan.ChannelUseCustomAddress = types.StringNull(), types.BoolValue(false)
	got := notifSubFilterTestPlan(t, config, plan, nil)
	assert.True(t, got.FilterCriteria.IsUnknown())
}

func TestNotifSubFilter_PlanDerivesTheMaximumLevelFromJSONCriteria(t *testing.T) {
	criteria := `{"clauses":[{"fieldName":"System.WorkItemType","value":"Bug"},{"logicalOperator":"And","fieldName":"System.State","operator":"<>","value":"Closed"}],` +
		`"groups":[{"start":1,"end":2,"level":1}],"maxGroupLevel":1}`
	config := notifSubFilterTestConfig(func(m *notificationSubscriptionModel) { m.FilterCriteria = types.StringValue(criteria) })
	plan := notifSubTestPlannedModel()
	plan.FilterCriteria = config.FilterCriteria
	plan.FilterClause, plan.FilterGroup = config.FilterClause, config.FilterGroup
	plan.ChannelAddress, plan.ChannelUseCustomAddress = types.StringNull(), types.BoolValue(false)

	got := notifSubFilterTestPlan(t, config, plan, nil)
	assert.Equal(t, criteria, got.FilterCriteria.ValueString(), "the configured spelling stays")
	// The service ignores the written level and maximum and derives them: a single group is level 0.
	assert.Equal(t, types.Int64Value(0), got.FilterMaxGroupLevel)
	assert.True(t, got.FilterClause.IsNull(), "the structured clauses are not configured")
}

func TestNotifSubFilter_PlanTreatsPlaceholderCriteriaAsNoStructure(t *testing.T) {
	config := notifSubFilterTestConfig(func(m *notificationSubscriptionModel) { m.FilterCriteria = types.StringValue(`{}`) })
	plan := notifSubTestPlannedModel()
	plan.FilterCriteria = config.FilterCriteria
	plan.FilterClause, plan.FilterGroup = config.FilterClause, config.FilterGroup
	plan.ChannelAddress, plan.ChannelUseCustomAddress = types.StringNull(), types.BoolValue(false)
	got := notifSubFilterTestPlan(t, config, plan, nil)
	assert.True(t, got.FilterMaxGroupLevel.IsNull(), "criteria without a condition read back with no group level")
}

func TestNotifSubFilter_PlanClearsRolesWhenTheFilterIsNotActor(t *testing.T) {
	config := notifSubFilterTestConfig(func(m *notificationSubscriptionModel) { m.FilterType = types.StringValue("Expression") })
	state := notifSubTestPlannedModel()
	state.ID = types.StringValue("9")
	state.FilterType = types.StringValue("Actor")
	plan := state
	plan.FilterType = types.StringValue("Expression")
	plan.FilterInclusions = notifSubFilterTestStringSet("Assigned To") // carried over from state by UseStateForUnknown
	plan.FilterExclusions = notifSubFilterTestStringSet()
	plan.ChannelAddress, plan.ChannelUseCustomAddress = types.StringNull(), types.BoolValue(false)

	got := notifSubFilterTestPlan(t, config, plan, &state)
	assert.True(t, got.FilterInclusions.IsNull() && got.FilterExclusions.IsNull(),
		"the service drops roles from an Expression filter, so the plan must too")
}

func TestNotifSubFilter_ValidateConfigStructuredCriteria(t *testing.T) {
	clause := notifSubFilterTestClauses(notifSubFilterTestClause("System.WorkItemType", "Bug", nil))
	assert.Empty(t, notifSubFilterTestValidate(t, notifSubFilterTestConfig(func(m *notificationSubscriptionModel) {
		m.FilterClause = clause
		m.FilterGroup = notifSubFilterTestConfigGroups([2]int64{1, 1})
	})))
	assert.Empty(t, notifSubFilterTestValidate(t, notifSubFilterTestConfig(func(m *notificationSubscriptionModel) {
		m.FilterClause = notifSubFilterTestClauses(
			notifSubFilterTestClause("a", "1", nil), notifSubFilterTestClause("b", "2", nil), notifSubFilterTestClause("c", "3", nil),
		)
		m.FilterGroup = notifSubFilterTestConfigGroups([2]int64{2, 3}, [2]int64{1, 3})
	})), "nested groups, innermost first")
	assert.NotEmpty(t, notifSubFilterTestValidate(t, notifSubFilterTestConfig(func(m *notificationSubscriptionModel) {
		m.FilterClause = clause
		m.FilterCriteria = types.StringValue(`{}`)
	})), "filter_criteria and filter_clause describe the same value")
	assert.NotEmpty(t, notifSubFilterTestValidate(t, notifSubFilterTestConfig(func(m *notificationSubscriptionModel) {
		m.FilterGroup = notifSubFilterTestConfigGroups([2]int64{1, 1})
	})), "groups without clauses")

	three := notifSubFilterTestClauses(
		notifSubFilterTestClause("a", "1", nil), notifSubFilterTestClause("b", "2", nil), notifSubFilterTestClause("c", "3", nil),
	)
	for name, groups := range map[string]types.List{
		"past the last clause": notifSubFilterTestConfigGroups([2]int64{1, 4}),
		"end before start":     notifSubFilterTestConfigGroups([2]int64{3, 2}),
		"crossing groups":      notifSubFilterTestConfigGroups([2]int64{1, 2}, [2]int64{2, 3}),
		"outer group first":    notifSubFilterTestConfigGroups([2]int64{1, 3}, [2]int64{2, 3}),
	} {
		errs := notifSubFilterTestValidate(t, notifSubFilterTestConfig(func(m *notificationSubscriptionModel) {
			m.FilterClause, m.FilterGroup = three, groups
		}))
		assert.NotEmpty(t, errs, "%s must be refused", name)
	}
}

func TestNotifSubFilter_StructuredAttributeSchema(t *testing.T) {
	list, ok := notifSubTestSchema(t).Attributes["filter_clause"].(schema.ListNestedAttribute)
	require.True(t, ok)
	assert.True(t, list.Optional)
	nested := list.NestedObject.Attributes
	fieldName := nested["field_name"].(schema.StringAttribute)
	assert.True(t, fieldName.Required)
	for _, bad := range []string{""} {
		resp := &validator.StringResponse{}
		for _, v := range fieldName.Validators {
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(bad)}, resp)
		}
		assert.True(t, resp.Diagnostics.HasError(), "an empty field_name must be rejected")
	}
	operator := nested["operator"].(schema.StringAttribute)
	assert.True(t, operator.Optional && operator.Computed)
	assert.False(t, list.Computed, "an optional and computed list of objects would plan as a change whenever it is not configured")
	logical := nested["logical_operator"].(schema.StringAttribute)
	assert.True(t, logical.Optional && logical.Computed, "the plan fills in the defaults of an unset operator and logical operator")
	index := nested["index"].(schema.Int64Attribute)
	assert.True(t, index.Optional && index.Computed)

	groups, ok := notifSubTestSchema(t).Attributes["filter_group"].(schema.ListNestedAttribute)
	require.True(t, ok)
	for _, name := range []string{"start", "end"} {
		assert.True(t, groups.NestedObject.Attributes[name].(schema.Int64Attribute).Required, "%s is required", name)
	}
	level := groups.NestedObject.Attributes["level"].(schema.Int64Attribute)
	assert.True(t, level.Computed && !level.Optional && !level.Required, "the service derives the level")
	maxLevel := notifSubTestSchema(t).Attributes["filter_max_group_level"].(schema.Int64Attribute)
	assert.True(t, maxLevel.Computed && !maxLevel.Optional, "the service derives the maximum level")
}

// ── write paths: state comes from the write's response, not from a read ───────

func TestNotifSubFilter_CreateActorStateComesFromTheCreateResponse(t *testing.T) {
	ctx := context.Background()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockNotificationClient(ctrl)
	created := notifSubTestAPISubscription("400")
	actor := "Actor"
	created.Filter.Type = &actor
	created.Filter.Inclusions = &[]string{"Assigned To"}
	created.Filter.Exclusions = &[]string{}
	mock.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args notificationapi.CreateSubscriptionArgs) (*notificationapi.NotificationSubscription, error) {
			require.Equal(t, "Actor", *args.CreateParameters.Filter.Type)
			require.Equal(t, []string{"Assigned To"}, *args.CreateParameters.Filter.Inclusions)
			return created, nil
		},
	).Times(1)
	// GetSubscription is deliberately not expected: it could return the pre-write state.

	model := notifSubTestPlannedModel()
	model.FilterType = types.StringValue("Actor")
	model.FilterInclusions = notifSubFilterTestStringSet("Assigned To")
	sch := notifSubTestSchema(t)
	resp := resource.CreateResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}}
	notifSubTestResource(t, mock).Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Schema: sch, Raw: notifSubTestRaw(t, model)}}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got notificationSubscriptionModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	for name, v := range map[string]attr.Value{
		"filter_clause": got.FilterClause, "filter_group": got.FilterGroup, "filter_max_group_level": got.FilterMaxGroupLevel,
		"filter_inclusions": got.FilterInclusions, "filter_exclusions": got.FilterExclusions,
		"filter_artifact_id": got.FilterArtifactID, "filter_artifact_type": got.FilterArtifactType, "filter_artifact_uri": got.FilterArtifactURI,
		"subscriber_is_deleted_in_origin": got.SubscriberIsDeletedInOrigin, "user_settings": got.UserSettings,
	} {
		assert.False(t, v.IsUnknown(), "%s must be known after create", name)
	}
	assert.Equal(t, notifSubFilterTestStringSet("Assigned To"), got.FilterInclusions)
}

func TestNotifSubFilter_UpdateArtifactSendsNoFilterAndKeepsStateFromTheResponse(t *testing.T) {
	ctx := context.Background()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockNotificationClient(ctrl)
	updated := notifSubTestAPISubscription("500")
	artifact, empty := "Artifact", ""
	id, artifactType, uri := "452", "WorkItem", "vstfs:///WorkItemTracking/WorkItem/452"
	updated.Filter = &notificationapi.ISubscriptionFilter{Type: &artifact, EventType: &empty, ArtifactId: &id, ArtifactType: &artifactType, ArtifactUri: &uri}
	updated.Subscriber = &webapi.IdentityRef{Id: &[]string{notifSubTestSubscriberID}[0]}
	desc := "follow 452"
	updated.Description = &desc
	mock.EXPECT().UpdateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args notificationapi.UpdateSubscriptionArgs) (*notificationapi.NotificationSubscription, error) {
			require.Nil(t, args.UpdateParameters.Filter, "the filter of a follow subscription cannot be updated")
			return updated, nil
		},
	).Times(1)

	prior := notifSubFilterTestArtifactModel()
	prior.ID = types.StringValue("500")
	prior.FilterArtifactURI = types.StringValue(uri)
	prior.FilterCriteria, prior.Description = types.StringNull(), types.StringValue("old")
	prior.ChannelAddress, prior.ChannelUseCustomAddress = types.StringNull(), types.BoolValue(false)
	prior.AdminSettings = types.ObjectNull(notifSubAdminSettingsAttrTypes())
	plan := prior
	plan.Description = types.StringValue(desc)

	sch := notifSubTestSchema(t)
	resp := resource.UpdateResponse{State: tfsdk.State{Schema: sch, Raw: notifSubTestRaw(t, prior)}}
	notifSubTestResource(t, mock).Update(ctx, resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: sch, Raw: notifSubTestRaw(t, plan)},
		State: tfsdk.State{Schema: sch, Raw: notifSubTestRaw(t, prior)},
	}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got notificationSubscriptionModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, desc, got.Description.ValueString())
	assert.Equal(t, uri, got.FilterArtifactURI.ValueString())
}
