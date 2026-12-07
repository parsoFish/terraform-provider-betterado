//go:build all || work

package work

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func deliveryPlanObjectAsOptions() basetypes.ObjectAsOptions { return basetypes.ObjectAsOptions{} }

func TestDeliveryPlanMergeProperties_OverlaysManagedAndKeepsTheRest(t *testing.T) {
	current := map[string]interface{}{
		"criteria": []interface{}{"keep"},
		"cardSettings": map[string]interface{}{
			"fields": map[string]interface{}{"showId": false, "coreFields": []interface{}{"derived"}},
			"other":  "kept",
		},
	}
	merged, err := deliveryPlanMergeProperties(current, deliveryPlanManaged{
		CardFields: &azwork.CardFieldSettings{ShowId: converter.Bool(true)},
	})
	require.NoError(t, err)

	assert.Equal(t, []interface{}{"keep"}, merged["criteria"])
	cardSettings := merged["cardSettings"].(map[string]interface{})
	assert.Equal(t, "kept", cardSettings["other"])
	fields := cardSettings["fields"].(map[string]interface{})
	assert.Equal(t, true, fields["showId"])
	assert.Equal(t, []interface{}{"derived"}, fields["coreFields"])

	// The input is never mutated.
	assert.Equal(t, false, current["cardSettings"].(map[string]interface{})["fields"].(map[string]interface{})["showId"])
}

func TestDeliveryPlanMergeProperties_RejectsMalformedProperties(t *testing.T) {
	_, err := deliveryPlanMergeProperties("not an object", deliveryPlanManaged{})
	assert.Error(t, err)
	_, err = deliveryPlanMergeProperties(map[string]interface{}{"cardSettings": "x"},
		deliveryPlanManaged{CardFields: &azwork.CardFieldSettings{}})
	assert.Error(t, err)
}

func TestDeliveryPlanMergeProperties_NilPropertiesGiveAnEmptyObject(t *testing.T) {
	merged, err := deliveryPlanMergeProperties(nil, deliveryPlanManaged{})
	require.NoError(t, err)
	assert.NotNil(t, merged)
	assert.Empty(t, merged)
}

// The SDK models some properties wrongly (Rule.IsEnabled is a string, the
// service sends a boolean): only the managed keys are decoded, so a plan that
// carries such a property still reads.
func TestDeliveryPlanDecodeProperties_IgnoresPropertiesItDoesNotManage(t *testing.T) {
	var plan azwork.Plan
	require.NoError(t, json.Unmarshal([]byte(`{
		"id": "11111111-1111-1111-1111-111111111111",
		"properties": {
			"styleSettings": [{"name": "r", "isEnabled": true, "settings": {"background-color": "#fff"}}],
			"cardSettings": {"fields": {"showId": true, "assignedToDisplayFormat": "fullName"}},
			"teamBacklogMappings": [{"teamId": "33333333-3333-3333-3333-333333333333", "categoryReferenceName": "Microsoft.EpicCategory"}]
		}
	}`), &plan))

	managed, err := deliveryPlanDecodeProperties(plan.Properties)
	require.NoError(t, err)
	assert.True(t, *managed.CardFields.ShowId)
	assert.Equal(t, azwork.IdentityDisplayFormatValues.FullName, *managed.CardFields.AssignedToDisplayFormat)
	require.Len(t, *managed.TeamBacklogMappings, 1)
	assert.Equal(t, "Microsoft.EpicCategory", *(*managed.TeamBacklogMappings)[0].CategoryReferenceName)
}

func TestDeliveryPlanDecodeProperties_EmptyAndMalformed(t *testing.T) {
	managed, err := deliveryPlanDecodeProperties(nil)
	require.NoError(t, err)
	assert.Nil(t, managed.CardFields)
	assert.Nil(t, managed.TeamBacklogMappings)

	_, err = deliveryPlanDecodeProperties([]interface{}{})
	assert.Error(t, err)
	_, err = deliveryPlanDecodeProperties(map[string]interface{}{"cardSettings": "x"})
	assert.Error(t, err)
}

// The service sends userPermissions as the numeric flag value; the generated
// model declares a string. A plan must decode either.
func TestPlanDecodesNumericAndTextUserPermissions(t *testing.T) {
	cases := map[string]azwork.PlanUserPermissions{
		`15`:        azwork.PlanUserPermissionsValues.AllPermissions,
		`0`:         azwork.PlanUserPermissionsValues.None,
		`3`:         "view, edit",
		`"manage"`:  azwork.PlanUserPermissionsValues.Manage,
		`"view, 2"`: "view, 2",
	}
	for raw, want := range cases {
		var plan azwork.Plan
		require.NoError(t, json.Unmarshal([]byte(`{"userPermissions": `+raw+`}`), &plan), raw)
		assert.Equal(t, want, *plan.UserPermissions, raw)
	}
	var plan azwork.Plan
	assert.Error(t, json.Unmarshal([]byte(`{"userPermissions": true}`), &plan))
}

func TestDeliveryPlanFlatten_CoreFieldsAndIdentity(t *testing.T) {
	ctx := context.Background()
	plan := deliveryPlanTestAPIPlan(t, "p", 1, deliveryPlanTestAPIFields(true, azwork.IdentityDisplayFormatValues.AvatarOnly), nil)

	model := deliveryPlanTestNullModel()
	require.False(t, deliveryPlanFlatten(ctx, plan, &model).HasError())

	var cs deliveryPlanCardSettingsModel
	require.False(t, model.CardSettings.As(ctx, &cs, deliveryPlanObjectAsOptions()).HasError())
	assert.Equal(t, "avatarOnly", cs.AssignedToDisplayFormat.ValueString())
	var core []deliveryPlanFieldInfoModel
	require.False(t, cs.CoreFields.ElementsAs(ctx, &core, false).HasError())
	require.Len(t, core, 2)
	assert.Equal(t, "System.Id", core[1].ReferenceName.ValueString())
	assert.Equal(t, "integer", core[1].FieldType.ValueString())
	assert.False(t, core[1].IsIdentity.ValueBool())
	assert.Equal(t, "Fabrikam Admin", model.CreatedBy.Attributes()["display_name"].(types.String).ValueString())
}

func TestDeliveryPlanFlatten_PlanWithoutPropertiesLeavesNullNotUnknown(t *testing.T) {
	model := deliveryPlanTestNullModel()
	model.CardSettings = types.ObjectUnknown(deliveryPlanCardSettingsAttrTypes)
	model.CreatedBy = types.ObjectUnknown(deliveryPlanIdentityAttrTypes)
	model.TeamBacklogMappings = types.ListUnknown(deliveryPlanTeamBacklogMappingObjectType)

	require.False(t, deliveryPlanFlatten(context.Background(), &azwork.Plan{Id: &deliveryPlanTestPlanID}, &model).HasError())
	assert.True(t, model.CardSettings.IsNull())
	assert.True(t, model.CreatedBy.IsNull())
	assert.True(t, model.TeamBacklogMappings.IsNull())
}

func TestDeliveryPlanExpandTeamBacklogMappings_RejectsANonUUIDTeam(t *testing.T) {
	list, diags := types.ListValueFrom(context.Background(), deliveryPlanTeamBacklogMappingObjectType, []deliveryPlanTeamBacklogMappingModel{
		{TeamID: types.StringValue("not-a-uuid"), CategoryReferenceName: types.StringValue("Microsoft.EpicCategory")},
	})
	require.False(t, diags.HasError())
	_, diags = deliveryPlanExpandTeamBacklogMappings(context.Background(), list)
	assert.True(t, diags.HasError())
}

func TestDeliveryPlanValueSatisfied_SkipsUnknownAndNullPlannedValues(t *testing.T) {
	assert.True(t, deliveryPlanValueSatisfied(types.StringUnknown(), types.StringValue("x")))
	assert.True(t, deliveryPlanValueSatisfied(types.StringNull(), types.StringValue("x")))
	assert.True(t, deliveryPlanValueSatisfied(types.BoolValue(true), types.BoolValue(true)))
	assert.False(t, deliveryPlanValueSatisfied(types.BoolValue(true), types.BoolValue(false)))
	assert.False(t, deliveryPlanValueSatisfied(types.BoolValue(true), types.BoolNull()))
}
