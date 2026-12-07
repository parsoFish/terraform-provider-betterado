//go:build all || work

package work

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// deliveryPlanViewTestViewProperties is the properties the service holds for a
// plan with the given criteria value, one marker and one style rule.
func deliveryPlanViewTestViewProperties(criteriaValue string) map[string]interface{} {
	return map[string]interface{}{
		"criteria": []interface{}{map[string]interface{}{"fieldName": "System.Tags", "operator": "Contains", "value": criteriaValue}},
		"markers":  []interface{}{map[string]interface{}{"color": "#f00", "date": "2031-01-31T00:00:00Z", "label": "Launch"}},
		"styleSettings": []interface{}{map[string]interface{}{
			"name": "Roadmap", "isEnabled": "True", "filter": "", "clauses": []interface{}{}, "settings": map[string]interface{}{"title-color": "#333"},
		}},
	}
}

// deliveryPlanViewTestPlanWithViewSettings is the planned plan with a
// description, criteria, a marker and a style rule.
func deliveryPlanViewTestPlanWithViewSettings(t *testing.T, criteriaValue string) deliveryPlanModel {
	t.Helper()
	m := deliveryPlanTestPlanModel(t, "plan-a", types.ObjectUnknown(deliveryPlanCardSettingsAttrTypes))
	m.Description = types.StringValue("about")
	m.Criteria = deliveryPlanViewTestClauseList(t, deliveryPlanViewTestClause("System.Tags", "Contains", criteriaValue))
	m.Markers = deliveryPlanViewTestMarkerList(t, deliveryPlanMarkerModel{
		Color: types.StringValue("#f00"), Date: types.StringValue("2031-01-31T00:00:00Z"), Label: types.StringValue("Launch"),
	})
	settings, diags := types.MapValueFrom(context.Background(), types.StringType, map[string]string{"title-color": "#333"})
	require.False(t, diags.HasError())
	m.StyleSettings = deliveryPlanViewTestRuleList(t, deliveryPlanStyleRuleModel{
		Name: types.StringValue("Roadmap"), IsEnabled: types.BoolValue(true), Filter: types.StringValue(""),
		Clauses: deliveryPlanViewTestClauseList(t), Settings: settings,
	})
	return m
}

func deliveryPlanViewTestAPIPlan(t *testing.T, revision int, criteriaValue string) *azwork.Plan {
	t.Helper()
	plan := deliveryPlanTestAPIPlan(t, "plan-a", revision, deliveryPlanTestAPIFields(false, azwork.IdentityDisplayFormatValues.AvatarAndFullName), deliveryPlanViewTestViewProperties(criteriaValue))
	plan.Description = nil
	return plan
}

func deliveryPlanViewTestCreate(t *testing.T, r *DeliveryPlanResource, plan deliveryPlanModel) *resource.CreateResponse {
	t.Helper()
	resp, schemaType := deliveryPlanTestSchemaType(t)
	cResp := &resource.CreateResponse{State: tfsdk.State{Schema: resp.Schema, Raw: tftypes.NewValue(schemaType, nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: resp.Schema, Raw: deliveryPlanTestRaw(t, plan)}}, cResp)
	return cResp
}

func TestDeliveryPlanResource_Create_ViewSettingsAreWrittenByAnUpdate(t *testing.T) {
	r, work, _ := deliveryPlanTestNewResource(t)

	work.EXPECT().CreatePlan(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azwork.CreatePlanArgs) (*azwork.Plan, error) {
			assert.Equal(t, "about", *args.PostedPlan.Description)
			return deliveryPlanTestAPIPlan(t, "plan-a", 1, deliveryPlanTestAPIFields(false, azwork.IdentityDisplayFormatValues.AvatarAndFullName), nil), nil
		},
	)
	work.EXPECT().UpdatePlan(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azwork.UpdatePlanArgs) (*azwork.Plan, error) {
			assert.Equal(t, 1, *args.UpdatedPlan.Revision, "the update carries the revision the create returned")
			assert.Equal(t, "about", *args.UpdatedPlan.Description)
			props := args.UpdatedPlan.Properties.(map[string]interface{})
			criteria := props["criteria"].([]interface{})
			require.Len(t, criteria, 1)
			assert.Equal(t, "System.Tags", criteria[0].(map[string]interface{})["fieldName"])
			assert.Equal(t, float64(0), criteria[0].(map[string]interface{})["index"])
			assert.Len(t, props["markers"], 1)
			rule := props["styleSettings"].([]interface{})[0].(map[string]interface{})
			assert.Equal(t, true, rule["isEnabled"])
			assert.Equal(t, "", rule["filter"])
			assert.Contains(t, props, "teamBacklogMappings")
			written := deliveryPlanViewTestAPIPlan(t, 2, "roadmap")
			written.Description = args.UpdatedPlan.Description
			return written, nil
		},
	)

	cResp := deliveryPlanViewTestCreate(t, r, deliveryPlanViewTestPlanWithViewSettings(t, "roadmap"))
	require.False(t, cResp.Diagnostics.HasError(), "%v", cResp.Diagnostics)

	got := deliveryPlanTestStateModel(t, cResp.State.Raw)
	assert.Equal(t, "about", got.Description.ValueString())
	assert.Equal(t, int64(2), got.Revision.ValueInt64())
	assert.Len(t, got.Criteria.Elements(), 1)
	assert.Len(t, got.Markers.Elements(), 1)
	assert.Len(t, got.StyleSettings.Elements(), 1)
	assert.Equal(t, "Fabrikam Admin", got.ModifiedBy.Attributes()["display_name"].(types.String).ValueString())
}

// A write response that does not yet show the written criteria must not become
// state: the read is polled until it does.
func TestDeliveryPlanResource_Create_StaleCriteriaArePolledUntilTheyShow(t *testing.T) {
	r, work, _ := deliveryPlanTestNewResource(t)

	created := deliveryPlanTestAPIPlan(t, "plan-a", 1, deliveryPlanTestAPIFields(false, azwork.IdentityDisplayFormatValues.AvatarAndFullName), nil)
	stale := deliveryPlanViewTestAPIPlan(t, 2, "older")
	stale.Description = created.Description
	fresh := deliveryPlanViewTestAPIPlan(t, 2, "roadmap")
	fresh.Description = created.Description
	work.EXPECT().CreatePlan(gomock.Any(), gomock.Any()).Return(created, nil)
	work.EXPECT().UpdatePlan(gomock.Any(), gomock.Any()).Return(stale, nil)
	gomock.InOrder(
		work.EXPECT().GetPlan(gomock.Any(), gomock.Any()).Return(stale, nil),
		work.EXPECT().GetPlan(gomock.Any(), gomock.Any()).Return(fresh, nil),
	)

	plan := deliveryPlanViewTestPlanWithViewSettings(t, "roadmap")
	plan.Description = types.StringValue("kept")
	cResp := deliveryPlanViewTestCreate(t, r, plan)
	require.False(t, cResp.Diagnostics.HasError(), "%v", cResp.Diagnostics)

	got := deliveryPlanTestStateModel(t, cResp.State.Raw)
	var criteria []deliveryPlanClauseModel
	require.False(t, got.Criteria.ElementsAs(context.Background(), &criteria, false).HasError())
	assert.Equal(t, "roadmap", criteria[0].Value.ValueString(), "state shows the settled plan, not the stale response")
}

func TestDeliveryPlanResource_Update_ChangesDescriptionAndViewSettings(t *testing.T) {
	r, work, _ := deliveryPlanTestNewResource(t)

	current := deliveryPlanViewTestAPIPlan(t, 7, "older")
	work.EXPECT().GetPlan(gomock.Any(), gomock.Any()).Return(current, nil)
	work.EXPECT().UpdatePlan(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azwork.UpdatePlanArgs) (*azwork.Plan, error) {
			assert.Equal(t, 7, *args.UpdatedPlan.Revision)
			assert.Equal(t, "about", *args.UpdatedPlan.Description)
			criteria := args.UpdatedPlan.Properties.(map[string]interface{})["criteria"].([]interface{})
			assert.Equal(t, "roadmap", criteria[0].(map[string]interface{})["value"])
			written := deliveryPlanViewTestAPIPlan(t, 8, "roadmap")
			written.Description = args.UpdatedPlan.Description
			return written, nil
		},
	)

	uResp := deliveryPlanTestUpdate(t, r, deliveryPlanViewTestPlanWithViewSettings(t, "roadmap"))
	require.False(t, uResp.Diagnostics.HasError(), "%v", uResp.Diagnostics)
	got := deliveryPlanTestStateModel(t, uResp.State.Raw)
	assert.Equal(t, "about", got.Description.ValueString())
	assert.Equal(t, int64(8), got.Revision.ValueInt64())
}

// A plan that leaves the lists unknown (not configured) keeps what the service
// holds: nothing is sent for them.
func TestDeliveryPlanResource_Update_UnconfiguredViewSettingsAreKept(t *testing.T) {
	r, work, _ := deliveryPlanTestNewResource(t)

	current := deliveryPlanViewTestAPIPlan(t, 7, "older")
	work.EXPECT().GetPlan(gomock.Any(), gomock.Any()).Return(current, nil)
	work.EXPECT().UpdatePlan(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azwork.UpdatePlanArgs) (*azwork.Plan, error) {
			props := args.UpdatedPlan.Properties.(map[string]interface{})
			assert.Equal(t, current.Properties.(map[string]interface{})["criteria"], props["criteria"])
			assert.Equal(t, current.Properties.(map[string]interface{})["markers"], props["markers"])
			written := deliveryPlanTestAPIPlan(t, "plan-a", 8, deliveryPlanTestAPIFields(true, azwork.IdentityDisplayFormatValues.FullName), props)
			return written, nil
		},
	)

	plan := deliveryPlanTestPlanModel(t, "plan-a", deliveryPlanTestCardSettings(t, true, ""))
	uResp := deliveryPlanTestUpdate(t, r, plan)
	require.False(t, uResp.Diagnostics.HasError(), "%v", uResp.Diagnostics)
}

func TestDeliveryPlanResource_Read_FlattensViewSettings(t *testing.T) {
	r, work, _ := deliveryPlanTestNewResource(t)
	work.EXPECT().GetPlan(gomock.Any(), gomock.Any()).Return(deliveryPlanViewTestAPIPlan(t, 3, "roadmap"), nil)

	rResp := deliveryPlanTestRead(t, r)
	require.False(t, rResp.Diagnostics.HasError(), "%v", rResp.Diagnostics)
	got := deliveryPlanTestStateModel(t, rResp.State.Raw)
	assert.Equal(t, int64(3), got.Revision.ValueInt64())
	assert.Len(t, got.Criteria.Elements(), 1)
	assert.Len(t, got.Markers.Elements(), 1)
	var rules []deliveryPlanStyleRuleModel
	require.False(t, got.StyleSettings.ElementsAs(context.Background(), &rules, false).HasError())
	assert.True(t, rules[0].IsEnabled.ValueBool())
}
