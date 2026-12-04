//go:build all || workitemtrackingprocess

package workitemtrackingprocess

import (
	"context"
	"reflect"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const ruleTestWitRef = "Custom.Thing"

// ruleEnumValues lists every string constant of an SDK enum values struct
// (RuleConditionTypeValues, RuleActionTypeValues).
func ruleEnumValues(t *testing.T, enumValues any) []string {
	t.Helper()
	v := reflect.ValueOf(enumValues)
	out := make([]string, 0, v.NumField())
	for i := 0; i < v.NumField(); i++ {
		out = append(out, v.Field(i).String())
	}
	require.NotEmpty(t, out)
	return out
}

func ruleValidateString(t *testing.T, v validator.String, value string) bool {
	t.Helper()
	req := validator.StringRequest{ConfigValue: types.StringValue(value)}
	resp := &validator.StringResponse{}
	v.ValidateString(context.Background(), req, resp)
	return !resp.Diagnostics.HasError()
}

// ruleServiceRefusedConditionTypes and ruleServiceRefusedActionTypes are SDK
// enum values the live service returns on system rules but refuses on a write
// (checked against the live organisation: "VS1640105: Unrecognized value
// '$whenStateChangedTo' for property condition.conditionType"; setDefaultFromCurrentUser
// answers "VS1640103: Missing required property action.actionType"). The
// validators reject them at plan time, as the service does at apply time.
var (
	ruleServiceRefusedConditionTypes = []string{
		"whenStateChangedTo", "whenStateChangedFromAndTo", "whenWorkItemIsCreated", "whenValueIsDefined", "whenValueIsNotDefined",
	}
	ruleServiceRefusedActionTypes = []string{"setDefaultFromCurrentUser"}
)

// Every SDK enum value is either accepted or on the documented refused list, so
// a new value in the SDK enum is noticed here.
func TestUnitRuleResource_ConditionTypeMatchesTheServiceOnWrites(t *testing.T) {
	values := ruleEnumValues(t, workitemtrackingprocess.RuleConditionTypeValues)
	require.Len(t, values, 12)
	for _, value := range values {
		refused := slices.Contains(ruleServiceRefusedConditionTypes, value)
		assert.Equal(t, !refused, ruleValidateString(t, ruleConditionTypeValidator{}, value), "condition_type %q", value)
	}
}

func TestUnitRuleResource_ConditionTypeRejectsUnknownValues(t *testing.T) {
	for _, value := range []string{"", "bogus", "When", "whenchanged", "$when"} {
		assert.False(t, ruleValidateString(t, ruleConditionTypeValidator{}, value), "condition_type %q must be rejected", value)
	}
}

func TestUnitRuleResource_ActionTypeMatchesTheServiceOnWrites(t *testing.T) {
	values := ruleEnumValues(t, workitemtrackingprocess.RuleActionTypeValues)
	require.Len(t, values, 15)
	for _, value := range values {
		refused := slices.Contains(ruleServiceRefusedActionTypes, value)
		assert.Equal(t, !refused, ruleValidateString(t, ruleActionTypeValidator{}, value), "action_type %q", value)
	}
}

func TestUnitRuleResource_ActionTypeRejectsUnknownValues(t *testing.T) {
	for _, value := range []string{"", "bogus", "MakeRequired", "$makeRequired"} {
		assert.False(t, ruleValidateString(t, ruleActionTypeValidator{}, value), "action_type %q must be rejected", value)
	}
}

func ruleTestResource(t *testing.T, mock *azdosdkmocks.MockWorkitemtrackingprocessClient) resource.Resource {
	t.Helper()
	r := NewRuleResource()
	var resp resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(),
		resource.ConfigureRequest{ProviderData: &client.AggregatedClient{WorkItemTrackingProcessClient: mock}}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return r
}

func ruleTestSetType(t *testing.T, objType tftypes.Object, attr string) tftypes.Set {
	t.Helper()
	nested, ok := objType.AttributeTypes[attr].(tftypes.Set)
	require.True(t, ok, "%s is a set block", attr)
	return nested
}

// ruleTestPlan is a plan for a rule with one condition and one action; the
// computed attributes are unknown, as they are at create time.
func ruleTestPlan(t *testing.T, objType tftypes.Object) tftypes.Value {
	t.Helper()
	condSet := ruleTestSetType(t, objType, "condition")
	actSet := ruleTestSetType(t, objType, "action")
	cond := tftypes.NewValue(condSet.ElementType, map[string]tftypes.Value{
		"condition_type": tftypes.NewValue(tftypes.String, "when"),
		"field":          tftypes.NewValue(tftypes.String, "System.State"),
		"value":          tftypes.NewValue(tftypes.String, "Active"),
	})
	act := tftypes.NewValue(actSet.ElementType, map[string]tftypes.Value{
		"action_type":  tftypes.NewValue(tftypes.String, "copyFromCurrentUser"),
		"target_field": tftypes.NewValue(tftypes.String, "System.AssignedTo"),
		"value":        tftypes.NewValue(tftypes.String, nil),
	})
	return rawObject(t, objType, map[string]tftypes.Value{
		"id":                 tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"process_id":         tftypes.NewValue(tftypes.String, testProcessID),
		"work_item_type_id":  tftypes.NewValue(tftypes.String, ruleTestWitRef),
		"name":               tftypes.NewValue(tftypes.String, "rule"),
		"is_enabled":         tftypes.NewValue(tftypes.Bool, true),
		"url":                tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"customization_type": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"condition":          tftypes.NewValue(condSet, []tftypes.Value{cond}),
		"action":             tftypes.NewValue(actSet, []tftypes.Value{act}),
	})
}

func ruleTestAPIRule(id uuid.UUID, customization *workitemtrackingprocess.CustomizationType) *workitemtrackingprocess.ProcessRule {
	conditionType := workitemtrackingprocess.RuleConditionTypeValues.When
	actionType := workitemtrackingprocess.RuleActionTypeValues.CopyFromCurrentUser
	return &workitemtrackingprocess.ProcessRule{
		Id:                &id,
		Name:              strPtr("rule"),
		IsDisabled:        boolPtr(false),
		CustomizationType: customization,
		Url:               strPtr("https://example.invalid/rules/" + id.String()),
		Conditions:        &[]workitemtrackingprocess.RuleCondition{{ConditionType: &conditionType, Field: strPtr("System.State"), Value: strPtr("Active")}},
		Actions:           &[]workitemtrackingprocess.RuleAction{{ActionType: &actionType, TargetField: strPtr("System.AssignedTo")}},
	}
}

func ruleTestCreate(t *testing.T, r resource.Resource, plan tftypes.Value) *resource.CreateResponse {
	t.Helper()
	schemaResp, objType := resourceSchemaType(t, r)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: schemaResp.Schema, Raw: plan}}, resp)
	return resp
}

func TestUnitRuleResource_CreateSetsCustomizationType(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(gomock.NewController(t))
	id := uuid.New()
	custom := workitemtrackingprocess.CustomizationTypeValues.Custom
	mock.EXPECT().AddProcessWorkItemTypeRule(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.AddProcessWorkItemTypeRuleArgs) (*workitemtrackingprocess.ProcessRule, error) {
			require.NotNil(t, args.ProcessRuleCreate.Conditions)
			require.NotNil(t, args.ProcessRuleCreate.Actions)
			assert.Equal(t, workitemtrackingprocess.RuleConditionTypeValues.When, *(*args.ProcessRuleCreate.Conditions)[0].ConditionType)
			assert.Equal(t, workitemtrackingprocess.RuleActionTypeValues.CopyFromCurrentUser, *(*args.ProcessRuleCreate.Actions)[0].ActionType)
			return ruleTestAPIRule(id, &custom), nil
		},
	)
	r := ruleTestResource(t, mock)
	_, objType := resourceSchemaType(t, r)

	resp := ruleTestCreate(t, r, ruleTestPlan(t, objType))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model ruleResourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, id.String(), model.ID.ValueString())
	assert.Equal(t, "custom", model.CustomizationType.ValueString())
	assert.False(t, model.URL.IsUnknown())
}

// A response that carries no customizationType must still leave the computed
// attribute known after apply.
func TestUnitRuleResource_CreateWithoutCustomizationTypeIsKnown(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(gomock.NewController(t))
	mock.EXPECT().AddProcessWorkItemTypeRule(gomock.Any(), gomock.Any()).Return(ruleTestAPIRule(uuid.New(), nil), nil)
	r := ruleTestResource(t, mock)
	_, objType := resourceSchemaType(t, r)

	resp := ruleTestCreate(t, r, ruleTestPlan(t, objType))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model ruleResourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.False(t, model.CustomizationType.IsUnknown(), "no value from the API is null, never unknown")
	assert.True(t, model.CustomizationType.IsNull())
}

func TestUnitRuleResource_ReadRefreshesCustomizationType(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(gomock.NewController(t))
	id := uuid.New()
	inherited := workitemtrackingprocess.CustomizationTypeValues.Inherited
	mock.EXPECT().GetProcessWorkItemTypeRule(gomock.Any(), gomock.Any()).Return(ruleTestAPIRule(id, &inherited), nil)
	r := ruleTestResource(t, mock)
	schemaResp, objType := resourceSchemaType(t, r)

	// An imported rule has only its identity in state.
	prior := rawObject(t, objType, map[string]tftypes.Value{
		"id":                tftypes.NewValue(tftypes.String, id.String()),
		"process_id":        tftypes.NewValue(tftypes.String, testProcessID),
		"work_item_type_id": tftypes.NewValue(tftypes.String, ruleTestWitRef),
		"condition":         tftypes.NewValue(ruleTestSetType(t, objType, "condition"), []tftypes.Value{}),
		"action":            tftypes.NewValue(ruleTestSetType(t, objType, "action"), []tftypes.Value{}),
	})
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: prior}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: schemaResp.Schema, Raw: prior}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model ruleResourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "inherited", model.CustomizationType.ValueString())
	assert.Len(t, model.Conditions.Elements(), 1)
}

func TestUnitRuleResource_CustomizationTypeIsComputedOnly(t *testing.T) {
	r := NewRuleResource()
	schemaResp, _ := resourceSchemaType(t, r)
	attribute, ok := schemaResp.Schema.Attributes["customization_type"]
	require.True(t, ok, "customization_type must be in the schema")
	assert.True(t, attribute.IsComputed())
	assert.False(t, attribute.IsRequired())
	assert.False(t, attribute.IsOptional())
}
