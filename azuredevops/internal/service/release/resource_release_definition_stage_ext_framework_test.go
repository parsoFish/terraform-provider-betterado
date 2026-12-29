//go:build all || resource_release_definition

package release

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/distributedtaskcommon"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// releaseDefinitionStageParitySchemaAttribute walks the resource schema down a path of attribute names.
func releaseDefinitionStageParitySchemaAttribute(t *testing.T, names ...string) schema.Attribute {
	t.Helper()
	var resp resource.SchemaResponse
	NewReleaseDefinitionResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	current, ok := resp.Schema.Attributes[names[0]]
	require.True(t, ok, "attribute %s", names[0])
	for _, name := range names[1:] {
		var attrs map[string]schema.Attribute
		switch typed := current.(type) {
		case schema.ListNestedAttribute:
			attrs = typed.NestedObject.Attributes
		case schema.SingleNestedAttribute:
			attrs = typed.Attributes
		default:
			t.Fatalf("attribute before %s is %T, which has no nested attributes", name, current)
		}
		next, ok := attrs[name]
		require.True(t, ok, "attribute %s", name)
		current = next
	}
	return current
}

func releaseDefinitionStageParityStringProblems(t *testing.T, a schema.Attribute, value string) bool {
	t.Helper()
	attribute, ok := a.(schema.StringAttribute)
	require.True(t, ok, "%T is not a string attribute", a)
	require.NotEmpty(t, attribute.Validators)
	failed := false
	for _, v := range attribute.Validators {
		var resp validator.StringResponse
		v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("x"), ConfigValue: types.StringValue(value)}, &resp)
		failed = failed || resp.Diagnostics.HasError()
	}
	return failed
}

func releaseDefinitionStageParityInt64Problems(t *testing.T, a schema.Attribute, value int64) bool {
	t.Helper()
	attribute, ok := a.(schema.Int64Attribute)
	require.True(t, ok, "%T is not an int64 attribute", a)
	require.NotEmpty(t, attribute.Validators)
	failed := false
	for _, v := range attribute.Validators {
		var resp validator.Int64Response
		v.ValidateInt64(context.Background(), validator.Int64Request{Path: path.Root("x"), ConfigValue: types.Int64Value(value)}, &resp)
		failed = failed || resp.Diagnostics.HasError()
	}
	return failed
}

// TestReleaseDefinitionStage_validatorsRejectWhatTheServiceRejects: the enumerations and bounded numbers of the stage are
// checked at plan time with the values the service accepts.
func TestReleaseDefinitionStage_validatorsRejectWhatTheServiceRejects(t *testing.T) {
	stage := func(names ...string) []string { return append([]string{"stages"}, names...) }
	phase := func(names ...string) []string { return stage(append([]string{"deploy_phase"}, names...)...) }
	stringCases := []struct {
		name     string
		path     []string
		accepted []string
		rejected []string
	}{
		{
			name: "condition_type", path: stage("condition", "condition_type"),
			accepted: []string{"undefined", "event", "environmentState", "artifact"},
			rejected: []string{"", "when", "Event", "environment"},
		},
		{
			name: "phase_type", path: phase("phase_type"),
			accepted: []string{"agentBasedDeployment", "runOnServer", "machineGroupBasedDeployment", "deploymentGates"},
			rejected: []string{"", "undefined", "agentless", "AgentBasedDeployment"},
		},
		{
			name: "parallel_execution.type", path: phase("deployment_input", "parallel_execution", "type"),
			accepted: []string{"none", "multiConfiguration", "multiMachine"},
			rejected: []string{"noPar", "None", "multi", ""},
		},
		{
			name: "task_id", path: phase("workflow_task", "task_id"),
			accepted: []string{"f1e4b0e6-017e-4819-8a48-ef19ae96e289", "F1E4B0E6-017E-4819-8A48-EF19AE96E289"},
			rejected: []string{"", "CmdLine@2", "f1e4b0e6017e48198a48ef19ae96e289", "f1e4b0e6-017e-4819-8a48-ef19ae96e28", "{f1e4b0e6-017e-4819-8a48-ef19ae96e289}"},
		},
		{
			name: "email_notification_type", path: stage("environment_options", "email_notification_type"),
			accepted: []string{"OnlyOnFailure", "Always", "Never"},
			rejected: []string{"", "onlyonfailure", "Sometimes"},
		},
		{
			name: "environment_trigger.trigger_type", path: stage("environment_trigger", "trigger_type"),
			accepted: []string{"", "undefined", "deploymentGroupRedeploy", "rollbackRedeploy"},
			rejected: []string{"rollback", "RollbackRedeploy"},
		},
		{
			name: "approval_options.execution_order", path: stage("pre_deploy_approval", "approval_options", "execution_order"),
			accepted: []string{"beforeGates", "afterSuccessfulGates", "afterGatesAlways"},
			rejected: []string{"", "inSequence", "BeforeGates"},
		},
		{
			name: "post approval_options.execution_order", path: stage("post_deploy_approval", "approval_options", "execution_order"),
			accepted: []string{"beforeGates", "afterSuccessfulGates", "afterGatesAlways"},
			rejected: []string{"inParallel"},
		},
	}
	for _, tc := range stringCases {
		t.Run(tc.name, func(t *testing.T) {
			a := releaseDefinitionStageParitySchemaAttribute(t, tc.path...)
			for _, value := range tc.accepted {
				assert.False(t, releaseDefinitionStageParityStringProblems(t, a, value), "%q must be accepted", value)
			}
			for _, value := range tc.rejected {
				assert.True(t, releaseDefinitionStageParityStringProblems(t, a, value), "%q must be rejected", value)
			}
		})
	}

	numbers := []struct {
		name     string
		path     []string
		accepted []int64
		rejected []int64
	}{
		{
			name: "queue_depth_count", path: stage("execution_policy", "queue_depth_count"),
			accepted: []int64{0, 1}, rejected: []int64{-1, 2, 10},
		},
		{
			name: "pre approval timeout_in_minutes", path: stage("pre_deploy_approval", "approval_options", "timeout_in_minutes"),
			accepted: []int64{0, 1, 43200, 525600}, rejected: []int64{-1, 525601},
		},
		{
			name: "post approval timeout_in_minutes", path: stage("post_deploy_approval", "approval_options", "timeout_in_minutes"),
			accepted: []int64{0, 525600}, rejected: []int64{525601},
		},
	}
	for _, tc := range numbers {
		t.Run(tc.name, func(t *testing.T) {
			a := releaseDefinitionStageParitySchemaAttribute(t, tc.path...)
			for _, value := range tc.accepted {
				assert.False(t, releaseDefinitionStageParityInt64Problems(t, a, value), "%d must be accepted", value)
			}
			for _, value := range tc.rejected {
				assert.True(t, releaseDefinitionStageParityInt64Problems(t, a, value), "%d must be rejected", value)
			}
		})
	}
}

// TestReleaseDefinitionStage_validatorsSkipUnknownValues: a value known only after apply (a task group id, say) passes.
func TestReleaseDefinitionStage_validatorsSkipUnknownValues(t *testing.T) {
	a := releaseDefinitionStageParitySchemaAttribute(t, "stages", "deploy_phase", "workflow_task", "task_id").(schema.StringAttribute)
	for _, v := range a.Validators {
		var resp validator.StringResponse
		v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("x"), ConfigValue: types.StringUnknown()}, &resp)
		assert.False(t, resp.Diagnostics.HasError())
	}
}

// TestReleaseDefinitionStage_computedAttributesAreComputedOnly: the references the service computes cannot be configured.
func TestReleaseDefinitionStage_computedAttributesAreComputedOnly(t *testing.T) {
	for _, names := range [][]string{
		{"stages", "current_release_id"},
		{"stages", "deploy_step_id"},
		{"stages", "condition", "result"},
		{"stages", "environment_trigger", "release_definition_id"},
	} {
		a := releaseDefinitionStageParitySchemaAttribute(t, names...)
		assert.True(t, a.IsComputed(), "%v", names)
		assert.False(t, a.IsOptional(), "%v", names)
		assert.False(t, a.IsRequired(), "%v", names)
	}
}

// TestReleaseDefinitionStage_flattenConditionResult: the evaluation result reads as null when the service sends none.
func TestReleaseDefinitionStage_flattenConditionResult(t *testing.T) {
	event := releaseapi.ConditionType("event")
	flat, diags := flattenConditionsFramework(&[]releaseapi.Condition{
		{ConditionType: &event, Name: converter.String("ReleaseStarted")},
		{ConditionType: &event, Name: converter.String("Other"), Result: converter.Bool(true)},
		{ConditionType: &event, Name: converter.String("Third"), Result: converter.Bool(false)},
	})
	require.False(t, diags.HasError(), "%s", diags)
	var models []conditionModel
	require.False(t, flat.ElementsAs(context.Background(), &models, false).HasError())
	require.Len(t, models, 3)
	assert.True(t, models[0].Result.IsNull())
	assert.True(t, models[1].Result.ValueBool())
	assert.False(t, models[2].Result.IsNull())
	assert.False(t, models[2].Result.ValueBool())

	// What is read from a condition is never written back.
	list, d := flattenConditionsFramework(&[]releaseapi.Condition{{ConditionType: &event, Name: converter.String("x"), Result: converter.Bool(true)}})
	require.False(t, d.HasError())
	expanded, err := expandConditionsFramework(context.Background(), list)
	require.NoError(t, err)
	require.Len(t, expanded, 1)
	assert.Nil(t, expanded[0].Result)
}

// TestReleaseDefinitionStage_flattenEnvironmentTriggerDefinition: the definition of a trigger is read, null when absent.
func TestReleaseDefinitionStage_flattenEnvironmentTriggerDefinition(t *testing.T) {
	rollback := releaseapi.EnvironmentTriggerType("rollbackRedeploy")
	flat, diags := flattenEnvironmentTriggersFramework(&[]releaseapi.EnvironmentTrigger{
		{TriggerType: &rollback, DefinitionEnvironmentId: converter.Int(5), ReleaseDefinitionId: converter.Int(42)},
		{TriggerType: &rollback},
	})
	require.False(t, diags.HasError(), "%s", diags)
	var models []environmentTriggerModel
	require.False(t, flat.ElementsAs(context.Background(), &models, false).HasError())
	require.Len(t, models, 2)
	assert.Equal(t, int64(42), models[0].ReleaseDefinitionID.ValueInt64())
	assert.Equal(t, int64(5), models[0].DefinitionEnvironmentID.ValueInt64())
	assert.True(t, models[1].ReleaseDefinitionID.IsNull())
}

func releaseDefinitionStageParityFlatten(t *testing.T, env releaseapi.ReleaseDefinitionEnvironment, existing types.List) stageModel {
	t.Helper()
	list, diags := flattenStagesFramework(context.Background(), []releaseapi.ReleaseDefinitionEnvironment{env}, existing, flattenVariablesFramework)
	require.False(t, diags.HasError(), "%s", diags)
	var models []stageModel
	require.False(t, list.ElementsAs(context.Background(), &models, false).HasError())
	require.Len(t, models, 1)
	return models[0]
}

// TestReleaseDefinitionStage_flattenCurrentReleaseAndDeployStep: the service sends a current release with id 0 while no release
// was deployed to the stage; that reads as null.
func TestReleaseDefinitionStage_flattenCurrentReleaseAndDeployStep(t *testing.T) {
	none := releaseDefinitionStageParityFlatten(t, releaseapi.ReleaseDefinitionEnvironment{
		Name:           converter.String("Production"),
		CurrentRelease: &releaseapi.ReleaseShallowReference{Id: converter.Int(0)},
		DeployStep:     &releaseapi.ReleaseDefinitionDeployStep{Id: converter.Int(17625)},
	}, types.ListNull(types.ObjectType{AttrTypes: stageAttrTypes}))
	assert.True(t, none.CurrentReleaseID.IsNull())
	assert.Equal(t, int64(17625), none.DeployStepID.ValueInt64())

	deployed := releaseDefinitionStageParityFlatten(t, releaseapi.ReleaseDefinitionEnvironment{
		Name:           converter.String("Production"),
		CurrentRelease: &releaseapi.ReleaseShallowReference{Id: converter.Int(7)},
	}, types.ListNull(types.ObjectType{AttrTypes: stageAttrTypes}))
	assert.Equal(t, int64(7), deployed.CurrentReleaseID.ValueInt64())
	assert.True(t, deployed.DeployStepID.IsNull())

	bare := releaseDefinitionStageParityFlatten(t, releaseapi.ReleaseDefinitionEnvironment{Name: converter.String("Production")}, types.ListNull(types.ObjectType{AttrTypes: stageAttrTypes}))
	assert.True(t, bare.CurrentReleaseID.IsNull())
	assert.True(t, bare.DeployStepID.IsNull())
}

func releaseDefinitionStageParityBindingList(t *testing.T, values ...map[string]attr.Value) types.List {
	t.Helper()
	objs := make([]attr.Value, 0, len(values))
	for _, v := range values {
		full := map[string]attr.Value{
			"callback_context_template":  types.StringNull(),
			"callback_required_template": types.StringNull(),
			"data_source_name":           types.StringNull(),
			"endpoint_id":                types.StringNull(),
			"endpoint_url":               types.StringNull(),
			"headers":                    types.MapNull(types.StringType),
			"initial_context_template":   types.StringNull(),
			"parameters":                 types.MapNull(types.StringType),
			"request_content":            types.StringNull(),
			"request_verb":               types.StringNull(),
			"result_selector":            types.StringNull(),
			"result_template":            types.StringNull(),
			"target":                     types.StringNull(),
		}
		for k, val := range v {
			full[k] = val
		}
		objs = append(objs, types.ObjectValueMust(releaseDefinitionDataSourceBindingAttrTypes, full))
	}
	return types.ListValueMust(types.ObjectType{AttrTypes: releaseDefinitionDataSourceBindingAttrTypes}, objs)
}

// TestReleaseDefinitionStage_dataSourceBindingRoundTrip: every binding attribute is written and read back.
func TestReleaseDefinitionStage_dataSourceBindingRoundTrip(t *testing.T) {
	ctx := context.Background()
	list := releaseDefinitionStageParityBindingList(
		t,
		map[string]attr.Value{
			"data_source_name":           types.StringValue("ListRegions"),
			"endpoint_id":                types.StringValue("0b2b4c0e-7e7d-4a0c-9d57-6a38b0a7a001"),
			"endpoint_url":               types.StringValue("https://example.invalid/regions"),
			"callback_context_template":  types.StringValue(`{"skip":"{{ctx}}"}`),
			"callback_required_template": types.StringValue("true"),
			"initial_context_template":   types.StringValue(`{"top":"10"}`),
			"headers":                    types.MapValueMust(types.StringType, map[string]attr.Value{"X-Zeta": types.StringValue("z"), "X-Alpha": types.StringValue("a")}),
			"parameters":                 types.MapValueMust(types.StringType, map[string]attr.Value{"p1": types.StringValue("v1")}),
		},
		map[string]attr.Value{"data_source_name": types.StringValue("Plain")},
	)

	expanded, err := releaseDefinitionExpandDataSourceBindings(ctx, list)
	require.NoError(t, err)
	require.NotNil(t, expanded)
	require.Len(t, *expanded, 2)
	first := (*expanded)[0]
	assert.Equal(t, "ListRegions", *first.DataSourceName)
	assert.Equal(t, "https://example.invalid/regions", *first.EndpointUrl)
	assert.Equal(t, "true", *first.CallbackRequiredTemplate)
	require.NotNil(t, first.Headers)
	assert.Equal(t, []distributedtaskcommon.AuthorizationHeader{
		{Name: converter.String("X-Alpha"), Value: converter.String("a")},
		{Name: converter.String("X-Zeta"), Value: converter.String("z")},
	}, *first.Headers, "headers are written in name order")
	assert.Equal(t, map[string]string{"p1": "v1"}, *first.Parameters)
	second := (*expanded)[1]
	assert.Nil(t, second.Headers)
	assert.Nil(t, second.Parameters)
	assert.Nil(t, second.EndpointId)

	flat, diags := releaseDefinitionFlattenDataSourceBindings(expanded)
	require.False(t, diags.HasError(), "%s", diags)
	assert.True(t, list.Equal(flat), "flattened %s\nwant %s", flat, list)
}

// TestReleaseDefinitionStage_dataSourceBindingUnset: no binding is neither written nor read as anything but an empty list.
func TestReleaseDefinitionStage_dataSourceBindingUnset(t *testing.T) {
	ctx := context.Background()
	for _, list := range []types.List{
		types.ListNull(types.ObjectType{AttrTypes: releaseDefinitionDataSourceBindingAttrTypes}),
		types.ListUnknown(types.ObjectType{AttrTypes: releaseDefinitionDataSourceBindingAttrTypes}),
		releaseDefinitionStageParityBindingList(t),
	} {
		expanded, err := releaseDefinitionExpandDataSourceBindings(ctx, list)
		require.NoError(t, err)
		assert.Nil(t, expanded)
	}
	for _, in := range []*[]distributedtaskcommon.DataSourceBindingBase{nil, {}} {
		flat, diags := releaseDefinitionFlattenDataSourceBindings(in)
		require.False(t, diags.HasError())
		assert.False(t, flat.IsNull())
		assert.Empty(t, flat.Elements())
	}

	// Fields the service holds empty read as null.
	flat, diags := releaseDefinitionFlattenDataSourceBindings(&[]distributedtaskcommon.DataSourceBindingBase{{
		DataSourceName: converter.String("Plain"), EndpointUrl: converter.String(""),
		Headers: &[]distributedtaskcommon.AuthorizationHeader{}, Parameters: &map[string]string{},
	}})
	require.False(t, diags.HasError())
	var models []releaseDefinitionDataSourceBindingModel
	require.False(t, flat.ElementsAs(ctx, &models, false).HasError())
	require.Len(t, models, 1)
	assert.True(t, models[0].EndpointURL.IsNull())
	assert.True(t, models[0].Headers.IsNull())
	assert.True(t, models[0].Parameters.IsNull())
}

// TestReleaseDefinitionStage_processParametersCarryBindings: the bindings travel with the process parameters in both
// directions.
func TestReleaseDefinitionStage_processParametersCarryBindings(t *testing.T) {
	flat, diags := flattenProcessParametersFramework(&distributedtaskcommon.ProcessParameters{
		Inputs: &[]distributedtaskcommon.TaskInputDefinitionBase{{Name: converter.String("region"), DefaultValue: converter.String("west"), Type: converter.String("string")}},
		DataSourceBindings: &[]distributedtaskcommon.DataSourceBindingBase{
			{DataSourceName: converter.String("ListRegions"), Parameters: &map[string]string{"a": "b"}},
		},
	})
	require.False(t, diags.HasError(), "%s", diags)
	var models []processParametersModel
	require.False(t, flat.ElementsAs(context.Background(), &models, false).HasError())
	require.Len(t, models, 1)
	assert.Len(t, models[0].Input.Elements(), 1)
	require.Len(t, models[0].DataSourceBinding.Elements(), 1)

	// No bindings: an empty list, not null (the attribute is computed).
	flat, diags = flattenProcessParametersFramework(&distributedtaskcommon.ProcessParameters{})
	require.False(t, diags.HasError())
	require.False(t, flat.ElementsAs(context.Background(), &models, false).HasError())
	assert.False(t, models[0].DataSourceBinding.IsNull())
	assert.Empty(t, models[0].DataSourceBinding.Elements())
}

// TestReleaseDefinitionStage_staleReadAfterWriteKeepsThePlan: Create and Update build the state from the plan and fill the
// computed values from the write's own response. A response that carries none of them (a read straight after the
// write can be behind) leaves them null rather than failing, and never replaces a configured value.
func TestReleaseDefinitionStage_staleReadAfterWriteKeepsThePlan(t *testing.T) {
	ctx := context.Background()

	planObj := releaseDefinitionStageParityObject(t, releaseapi.ReleaseDefinitionEnvironment{
		Name:               converter.String("Production"),
		EnvironmentOptions: &releaseapi.EnvironmentOptions{EmailNotificationType: converter.String("Always")},
	})
	// The plan leaves the computed values unknown.
	attrs := planObj.Attributes()
	attrs["current_release_id"] = types.Int64Unknown()
	attrs["deploy_step_id"] = types.Int64Unknown()
	plan := types.ObjectValueMust(stageAttrTypes, attrs)

	for name, env := range map[string]releaseapi.ReleaseDefinitionEnvironment{
		"response with the references": {
			Name:               converter.String("Production"),
			EnvironmentOptions: &releaseapi.EnvironmentOptions{EmailNotificationType: converter.String("OnlyOnFailure")},
			CurrentRelease:     &releaseapi.ReleaseShallowReference{Id: converter.Int(9)},
			DeployStep:         &releaseapi.ReleaseDefinitionDeployStep{Id: converter.Int(31)},
		},
		"response without them": {Name: converter.String("Production")},
	} {
		t.Run(name, func(t *testing.T) {
			api := releaseDefinitionStageParityObject(t, env)
			planRaw, err := plan.ToTerraformValue(ctx)
			require.NoError(t, err)
			apiRaw, err := api.ToTerraformValue(ctx)
			require.NoError(t, err)
			merged := stripUnknowns(mergePlanComputed(planRaw, apiRaw))
			value, err := releaseDefinitionStageParityObjectType(t).ValueFromTerraform(ctx, merged)
			require.NoError(t, err)
			got := value.(types.Object).Attributes()
			assert.Equal(t, api.Attributes()["current_release_id"], got["current_release_id"])
			assert.Equal(t, api.Attributes()["deploy_step_id"], got["deploy_step_id"])
			assert.False(t, got["current_release_id"].IsUnknown())
			assert.False(t, got["deploy_step_id"].IsUnknown())
			// The configured value is the plan's, whatever the response says.
			opts := got["environment_options"].(types.List).Elements()
			require.Len(t, opts, 1)
			assert.Equal(t, "Always", opts[0].(types.Object).Attributes()["email_notification_type"].(types.String).ValueString())
		})
	}
}

func releaseDefinitionStageParityObjectType(t *testing.T) attr.Type {
	t.Helper()
	return types.ObjectType{AttrTypes: stageAttrTypes}
}

func releaseDefinitionStageParityObject(t *testing.T, env releaseapi.ReleaseDefinitionEnvironment) types.Object {
	t.Helper()
	list, diags := flattenStagesFramework(context.Background(), []releaseapi.ReleaseDefinitionEnvironment{env}, types.ListNull(types.ObjectType{AttrTypes: stageAttrTypes}), flattenVariablesFramework)
	require.False(t, diags.HasError(), "%s", diags)
	return list.Elements()[0].(types.Object)
}
