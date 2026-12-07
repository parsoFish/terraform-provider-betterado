//go:build all || work

package work

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func deliveryPlanTagTestRule(t *testing.T, name string, enabled bool, color string) deliveryPlanTagRuleModel {
	t.Helper()
	settings, diags := types.MapValueFrom(context.Background(), types.StringType, map[string]string{"background-color": color})
	require.False(t, diags.HasError())
	return deliveryPlanTagRuleModel{Name: types.StringValue(name), IsEnabled: types.BoolValue(enabled), Settings: settings}
}

func deliveryPlanTagTestList(t *testing.T, rules ...deliveryPlanTagRuleModel) types.List {
	t.Helper()
	list, diags := types.ListValueFrom(context.Background(), deliveryPlanTagRuleObjectType, rules)
	require.False(t, diags.HasError(), "%v", diags)
	return list
}

func deliveryPlanTagTestProperties(color string) map[string]interface{} {
	return map[string]interface{}{
		"tagStyleSettings": []interface{}{map[string]interface{}{
			"name": "urgent", "isEnabled": "True", "settings": map[string]interface{}{"background-color": color},
		}},
	}
}

func TestDeliveryPlanResource_Schema_TagStyleSettings(t *testing.T) {
	s := deliveryPlanViewTestSchema(t)
	tags, ok := s.Attributes["tag_style_settings"].(schema.ListNestedAttribute)
	require.True(t, ok)
	assert.True(t, tags.IsOptional() && tags.IsComputed())
	rule := tags.NestedObject.Attributes
	assert.True(t, rule["name"].IsRequired())
	assert.True(t, rule["is_enabled"].IsOptional() && rule["is_enabled"].IsComputed())
	assert.NotNil(t, rule["is_enabled"].(schema.BoolAttribute).Default)
	assert.True(t, rule["settings"].IsRequired(), "the service refuses a tag rule without a style")
	// The service keeps neither a filter nor clauses of a tag rule.
	assert.NotContains(t, rule, "filter")
	assert.NotContains(t, rule, "clauses")

	name := rule["name"].(schema.StringAttribute).Validators
	assert.True(t, deliveryPlanTestValidate(t, name, "urgent"))
	assert.False(t, deliveryPlanTestValidate(t, name, " "))
}

func TestDeliveryPlanResource_Schema_TagStyleSettingsOnlyTakeTheKeyTheServiceKeeps(t *testing.T) {
	s := deliveryPlanViewTestSchema(t)
	settings := s.Attributes["tag_style_settings"].(schema.ListNestedAttribute).NestedObject.Attributes["settings"].(schema.MapAttribute)

	validate := func(values map[string]string) bool {
		value, diags := types.MapValueFrom(context.Background(), types.StringType, values)
		require.False(t, diags.HasError())
		resp := &validator.MapResponse{}
		for _, v := range settings.Validators {
			v.ValidateMap(context.Background(), validator.MapRequest{Path: path.Root("settings"), ConfigValue: value}, resp)
		}
		return !resp.Diagnostics.HasError()
	}
	assert.True(t, validate(map[string]string{"background-color": "#ff0000"}))
	assert.False(t, validate(map[string]string{}), "an empty style is refused by the service")
	assert.False(t, validate(map[string]string{"title-color": "#ff0000"}), "the service drops every other key")
	assert.False(t, validate(map[string]string{"background-color": " "}))
}

func TestDeliveryPlanResource_Schema_TypeAndUserPermissions(t *testing.T) {
	s := deliveryPlanViewTestSchema(t)

	planType := s.Attributes["type"].(schema.StringAttribute)
	assert.True(t, planType.IsOptional() && planType.IsComputed())
	assert.True(t, deliveryPlanTestValidate(t, planType.Validators, "deliveryTimelineView"))
	assert.False(t, deliveryPlanTestValidate(t, planType.Validators, "boardView"))
	assert.False(t, deliveryPlanTestValidate(t, planType.Validators, ""))
	assert.Len(t, planType.PlanModifiers, 2, "the type is kept in state and cannot change in place")

	permissions := s.Attributes["user_permissions"]
	assert.True(t, permissions.IsComputed() && !permissions.IsOptional())
}

func TestDeliveryPlanDataSource_Schema_TagStyleTypeAndUserPermissionsAreComputed(t *testing.T) {
	var resp datasource.SchemaResponse
	(&DeliveryPlanDataSource{}).Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	for _, name := range []string{"tag_style_settings", "type", "user_permissions"} {
		assert.True(t, resp.Schema.Attributes[name].IsComputed(), name)
	}
}

func TestDeliveryPlanExpandManaged_CarriesTagStyleRules(t *testing.T) {
	model := deliveryPlanTestNullModel()
	model.TagStyleSettings = deliveryPlanTagTestList(t, deliveryPlanTagTestRule(t, "urgent", false, "#ff0000"))

	managed, diags := deliveryPlanExpandManaged(context.Background(), &model)
	require.False(t, diags.HasError(), "%v", diags)
	require.NotNil(t, managed.TagStyleSettings)
	rule := (*managed.TagStyleSettings)[0]
	assert.Equal(t, "urgent", *rule.Name)
	assert.False(t, bool(*rule.IsEnabled))
	assert.Nil(t, rule.Filter, "the service keeps no filter of a tag rule")
	assert.Nil(t, rule.Clauses, "the service keeps no clauses of a tag rule")
	assert.Equal(t, "#ff0000", (*rule.Settings)["background-color"])
	assert.Nil(t, managed.StyleSettings, "the card style rules were not planned")
	assert.True(t, managed.writesViewSettings(), "the service ignores tag styles on create")
}

func TestDeliveryPlanMergeProperties_OverlaysTagStylesAndKeepsStyleSettings(t *testing.T) {
	current := map[string]interface{}{
		"styleSettings":    []interface{}{map[string]interface{}{"name": "card"}},
		"tagStyleSettings": []interface{}{map[string]interface{}{"name": "old"}},
	}
	rule := deliveryPlanStyleRule{Name: converter.String("new"), IsEnabled: deliveryPlanFlexBoolPtr(true)}
	merged, err := deliveryPlanMergeProperties(current, deliveryPlanManaged{TagStyleSettings: &[]deliveryPlanStyleRule{rule}})
	require.NoError(t, err)

	tags := merged["tagStyleSettings"].([]interface{})
	require.Len(t, tags, 1)
	assert.Equal(t, "new", tags[0].(map[string]interface{})["name"])
	assert.Equal(t, current["styleSettings"], merged["styleSettings"])
	assert.Equal(t, "old", current["tagStyleSettings"].([]interface{})[0].(map[string]interface{})["name"], "the input is not mutated")

	emptied, err := deliveryPlanMergeProperties(current, deliveryPlanManaged{TagStyleSettings: &[]deliveryPlanStyleRule{}})
	require.NoError(t, err)
	assert.Equal(t, []interface{}{}, emptied["tagStyleSettings"], "an empty list removes the tag styles")
}

func deliveryPlanFlexBoolPtr(v bool) *deliveryPlanFlexBool {
	b := deliveryPlanFlexBool(v)
	return &b
}

func TestDeliveryPlanFlatten_TypeUserPermissionsAndTagStyles(t *testing.T) {
	plan := deliveryPlanTestAPIPlan(t, "plan", 3, nil, deliveryPlanTagTestProperties("#ff0000"))
	planType := azwork.PlanTypeValues.DeliveryTimelineView
	permissions := azwork.PlanUserPermissions("view, edit")
	plan.Type = &planType
	plan.UserPermissions = &permissions

	model := deliveryPlanTestNullModel()
	diags := deliveryPlanFlatten(context.Background(), plan, &model)
	require.False(t, diags.HasError(), "%v", diags)

	assert.Equal(t, "deliveryTimelineView", model.Type.ValueString())
	assert.Equal(t, "view, edit", model.UserPermissions.ValueString())
	var rules []deliveryPlanTagRuleModel
	require.False(t, model.TagStyleSettings.ElementsAs(context.Background(), &rules, false).HasError())
	require.Len(t, rules, 1)
	assert.Equal(t, "urgent", rules[0].Name.ValueString())
	assert.True(t, rules[0].IsEnabled.ValueBool())
	assert.Equal(t, "#ff0000", rules[0].Settings.Elements()["background-color"].(types.String).ValueString())
	assert.Empty(t, model.StyleSettings.Elements())
}

func TestDeliveryPlanFlatten_NoTypeNoPermissionsNoTagStyles(t *testing.T) {
	plan := deliveryPlanTestAPIPlan(t, "plan", 1, nil, nil)
	model := deliveryPlanTestNullModel()
	require.False(t, deliveryPlanFlatten(context.Background(), plan, &model).HasError())
	assert.True(t, model.Type.IsNull())
	assert.True(t, model.UserPermissions.IsNull())
	assert.False(t, model.TagStyleSettings.IsNull(), "no tag styles is an empty list")
	assert.Empty(t, model.TagStyleSettings.Elements())
}

func TestDeliveryPlanTypeOf(t *testing.T) {
	model := deliveryPlanTestNullModel()
	assert.Equal(t, azwork.PlanTypeValues.DeliveryTimelineView, *deliveryPlanTypeOf(&model))
	model.Type = types.StringUnknown()
	assert.Equal(t, azwork.PlanTypeValues.DeliveryTimelineView, *deliveryPlanTypeOf(&model))
	model.Type = types.StringValue("deliveryTimelineView")
	assert.Equal(t, azwork.PlanTypeValues.DeliveryTimelineView, *deliveryPlanTypeOf(&model))
}

func TestDeliveryPlanSatisfied_ChecksTagStyles(t *testing.T) {
	ctx := context.Background()
	want := deliveryPlanTestNullModel()
	want.Name = types.StringValue("plan")
	want.TagStyleSettings = deliveryPlanTagTestList(t, deliveryPlanTagTestRule(t, "urgent", true, "#ff0000"))

	fresh := deliveryPlanTestAPIPlan(t, "plan", 2, nil, deliveryPlanTagTestProperties("#ff0000"))
	assert.True(t, deliveryPlanSatisfied(ctx, &want, fresh))
	stale := deliveryPlanTestAPIPlan(t, "plan", 2, nil, deliveryPlanTagTestProperties("#00ff00"))
	assert.False(t, deliveryPlanSatisfied(ctx, &want, stale), "an older colour is not the written one")
	none := deliveryPlanTestAPIPlan(t, "plan", 2, nil, nil)
	assert.False(t, deliveryPlanSatisfied(ctx, &want, none), "no tag styles yet")
}

// A write response that does not yet show the written tag styles must not
// become state: the read is polled until it does.
func TestDeliveryPlanResource_Create_StaleTagStylesArePolledUntilTheyShow(t *testing.T) {
	r, work, _ := deliveryPlanTestNewResource(t)

	created := deliveryPlanTestAPIPlan(t, "plan-a", 1, deliveryPlanTestAPIFields(false, azwork.IdentityDisplayFormatValues.AvatarAndFullName), nil)
	stale := deliveryPlanTestAPIPlan(t, "plan-a", 2, deliveryPlanTestAPIFields(false, azwork.IdentityDisplayFormatValues.AvatarAndFullName), deliveryPlanTagTestProperties("#00ff00"))
	fresh := deliveryPlanTestAPIPlan(t, "plan-a", 2, deliveryPlanTestAPIFields(false, azwork.IdentityDisplayFormatValues.AvatarAndFullName), deliveryPlanTagTestProperties("#ff0000"))
	work.EXPECT().CreatePlan(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azwork.CreatePlanArgs) (*azwork.Plan, error) {
			assert.Equal(t, azwork.PlanTypeValues.DeliveryTimelineView, *args.PostedPlan.Type)
			return created, nil
		},
	)
	work.EXPECT().UpdatePlan(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azwork.UpdatePlanArgs) (*azwork.Plan, error) {
			props := args.UpdatedPlan.Properties.(map[string]interface{})
			tags := props["tagStyleSettings"].([]interface{})
			require.Len(t, tags, 1)
			assert.Equal(t, "urgent", tags[0].(map[string]interface{})["name"])
			return stale, nil
		},
	)
	gomock.InOrder(
		work.EXPECT().GetPlan(gomock.Any(), gomock.Any()).Return(stale, nil),
		work.EXPECT().GetPlan(gomock.Any(), gomock.Any()).Return(fresh, nil),
	)

	plan := deliveryPlanViewTestPlanWithViewSettings(t, "roadmap")
	plan.Criteria = deliveryPlanViewTestClauseList(t)
	plan.Markers = deliveryPlanViewTestMarkerList(t)
	plan.StyleSettings = deliveryPlanViewTestRuleList(t)
	plan.Description = types.StringNull()
	plan.TagStyleSettings = deliveryPlanTagTestList(t, deliveryPlanTagTestRule(t, "urgent", true, "#ff0000"))
	cResp := deliveryPlanViewTestCreate(t, r, plan)
	require.False(t, cResp.Diagnostics.HasError(), "%v", cResp.Diagnostics)

	got := deliveryPlanTestStateModel(t, cResp.State.Raw)
	var rules []deliveryPlanTagRuleModel
	require.False(t, got.TagStyleSettings.ElementsAs(context.Background(), &rules, false).HasError())
	require.Len(t, rules, 1)
	assert.Equal(t, "#ff0000", rules[0].Settings.Elements()["background-color"].(types.String).ValueString(), "state shows the settled plan")
}

func TestDeliveryPlanExpandTagRules_IsEnabledDefaultsToOn(t *testing.T) {
	list := deliveryPlanTagTestList(t, deliveryPlanTagRuleModel{
		Name: types.StringValue("plain"), IsEnabled: types.BoolUnknown(), Settings: types.MapNull(types.StringType),
	})
	rules, diags := deliveryPlanExpandTagRules(context.Background(), list)
	require.False(t, diags.HasError(), "%v", diags)
	require.Len(t, *rules, 1)
	assert.True(t, bool(*(*rules)[0].IsEnabled), "a rule is on unless the plan says otherwise")
	require.NotNil(t, (*rules)[0].Settings)

	none, diags := deliveryPlanExpandTagRules(context.Background(), types.ListNull(deliveryPlanTagRuleObjectType))
	require.False(t, diags.HasError())
	assert.Nil(t, none)
}

func TestDeliveryPlanResource_Update_KeepsTagStylesWhenNotPlanned(t *testing.T) {
	r, work, _ := deliveryPlanTestNewResource(t)
	current := deliveryPlanTestAPIPlan(t, "plan-a", 5, nil, deliveryPlanTagTestProperties("#ff0000"))
	work.EXPECT().GetPlan(gomock.Any(), gomock.Any()).Return(current, nil).AnyTimes()
	work.EXPECT().UpdatePlan(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azwork.UpdatePlanArgs) (*azwork.Plan, error) {
			props := args.UpdatedPlan.Properties.(map[string]interface{})
			assert.Len(t, props["tagStyleSettings"], 1, "tag styles the plan does not set are kept")
			return current, nil
		},
	)

	plan := deliveryPlanTestPlanModel(t, "plan-a", types.ObjectNull(deliveryPlanCardSettingsAttrTypes))
	resp := deliveryPlanTestUpdate(t, r, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}
