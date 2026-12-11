//go:build all || resource_release_definition

package release

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func releaseDefinitionTaskTestMap(entries map[string]string) types.Map {
	elems := make(map[string]attr.Value, len(entries))
	for k, v := range entries {
		elems[k] = types.StringValue(v)
	}
	return types.MapValueMust(types.StringType, elems)
}

// TestReleaseDefinitionTask_workflowTaskRefNameEnvironmentOverrideInputs: the reference name, the environment
// variables and the override inputs of a deploy phase task are written and read back.
func TestReleaseDefinitionTask_workflowTaskRefNameEnvironmentOverrideInputs(t *testing.T) {
	ctx := context.Background()
	model := workflowTaskModel{
		TaskID:                  types.StringValue("d9bafed4-0b18-4f58-968d-86655b4d2ce9"),
		DisplayName:             types.StringValue("Command Line"),
		VersionSpec:             types.StringValue("2.*"),
		Enabled:                 types.BoolValue(true),
		AlwaysRun:               types.BoolValue(false),
		Condition:               types.StringValue("succeeded()"),
		TimeoutInMinutes:        types.Int64Value(0),
		RetryCountOnTaskFailure: types.Int64Value(0),
		Inputs:                  types.MapNull(types.StringType),
		DefinitionType:          types.StringValue("task"),
		ContinueOnError:         types.BoolValue(false),
		CheckConfig:             types.ObjectUnknown(releaseDefinitionCheckConfigAttrTypes),
		RefName:                 types.StringValue("build"),
		Environment:             releaseDefinitionTaskTestMap(map[string]string{"FOO": "bar"}),
		OverrideInputs:          releaseDefinitionTaskTestMap(map[string]string{"TimeoutInMinutes": "7"}),
	}
	tasks, err := expandWorkflowTasksFramework(ctx, []workflowTaskModel{model})
	require.NoError(t, err)
	require.Len(t, tasks, 1)
	assert.Equal(t, "build", converter.ToString(tasks[0].RefName, ""))
	require.NotNil(t, tasks[0].Environment)
	assert.Equal(t, map[string]string{"FOO": "bar"}, *tasks[0].Environment)
	require.NotNil(t, tasks[0].OverrideInputs)
	assert.Equal(t, map[string]string{"TimeoutInMinutes": "7"}, *tasks[0].OverrideInputs)

	// Unset: nothing is sent.
	model.RefName = types.StringNull()
	model.Environment = types.MapUnknown(types.StringType)
	model.OverrideInputs = types.MapValueMust(types.StringType, map[string]attr.Value{})
	tasks, err = expandWorkflowTasksFramework(ctx, []workflowTaskModel{model})
	require.NoError(t, err)
	assert.Nil(t, tasks[0].RefName)
	assert.Nil(t, tasks[0].Environment)
	assert.Nil(t, tasks[0].OverrideInputs)

	flat, diags := flattenWorkflowTasksFramework(ctx, []interface{}{
		map[string]interface{}{
			"taskId": "d9bafed4-0b18-4f58-968d-86655b4d2ce9", "name": "Command Line", "version": "2.*",
			"refName": "build", "environment": map[string]interface{}{"FOO": "bar"}, "overrideInputs": map[string]interface{}{"TimeoutInMinutes": "7"},
		},
		map[string]interface{}{"taskId": "28782b92-5e8e-4458-9751-a71cd1492bae", "name": "Delay", "refName": "", "environment": map[string]interface{}{}},
	})
	require.False(t, diags.HasError(), "%s", diags)
	var models []workflowTaskModel
	require.False(t, flat.ElementsAs(ctx, &models, false).HasError())
	require.Len(t, models, 2)
	assert.Equal(t, "build", models[0].RefName.ValueString())
	assert.Equal(t, map[string]attr.Value{"FOO": types.StringValue("bar")}, models[0].Environment.Elements())
	assert.Equal(t, map[string]attr.Value{"TimeoutInMinutes": types.StringValue("7")}, models[0].OverrideInputs.Elements())
	assert.True(t, models[1].RefName.IsNull(), "an empty reference name is unset")
	assert.False(t, models[1].Environment.IsNull())
	assert.Empty(t, models[1].Environment.Elements())
	assert.Empty(t, models[1].OverrideInputs.Elements())
}

// TestReleaseDefinitionTask_gateTaskAttributes: a gate task carries continue-on-error, the reference name, the
// environment variables and the override inputs, and reads the injected check reference back.
func TestReleaseDefinitionTask_gateTaskAttributes(t *testing.T) {
	ctx := context.Background()
	model := gateTaskModel{
		TaskID:                  types.StringValue("f1e4b0e6-017e-4819-8a48-ef19ae96e289"),
		DisplayName:             types.StringValue("Query Work Items"),
		VersionSpec:             types.StringValue("0.*"),
		Enabled:                 types.BoolValue(true),
		AlwaysRun:               types.BoolValue(false),
		Condition:               types.StringValue("succeeded()"),
		TimeoutInMinutes:        types.Int64Value(0),
		RetryCountOnTaskFailure: types.Int64Value(0),
		Inputs:                  types.MapNull(types.StringType),
		DefinitionType:          types.StringValue("task"),
		ContinueOnError:         types.BoolValue(true),
		CheckConfig:             types.ObjectUnknown(releaseDefinitionCheckConfigAttrTypes),
		RefName:                 types.StringValue("gate1"),
		Environment:             releaseDefinitionTaskTestMap(map[string]string{"G": "1"}),
		OverrideInputs:          releaseDefinitionTaskTestMap(map[string]string{"TimeoutInMinutes": "9"}),
	}
	tasks, err := expandWorkflowTasksFramework(ctx, []gateTaskModel{model})
	require.NoError(t, err)
	require.Len(t, tasks, 1)
	require.NotNil(t, tasks[0].ContinueOnError)
	assert.True(t, *tasks[0].ContinueOnError)
	assert.Equal(t, "gate1", converter.ToString(tasks[0].RefName, ""))
	assert.Equal(t, map[string]string{"G": "1"}, *tasks[0].Environment)
	assert.Equal(t, map[string]string{"TimeoutInMinutes": "9"}, *tasks[0].OverrideInputs)

	// The default (continue on error false) is still sent as false.
	model.ContinueOnError = types.BoolValue(false)
	tasks, err = expandWorkflowTasksFramework(ctx, []gateTaskModel{model})
	require.NoError(t, err)
	require.NotNil(t, tasks[0].ContinueOnError)
	assert.False(t, *tasks[0].ContinueOnError)

	taskID := uuid.MustParse("f1e4b0e6-017e-4819-8a48-ef19ae96e289")
	flat, diags := flattenGateTasksFramework(&[]releaseapi.WorkflowTask{
		{
			TaskId: &taskID, Name: converter.String("Query Work Items"), ContinueOnError: converter.Bool(true), RefName: converter.String("gate1"),
			Environment: &map[string]string{"G": "1"}, OverrideInputs: &map[string]string{"TimeoutInMinutes": "9"},
			CheckConfig: &releaseapi.WorkflowTaskCheckConfig{
				Id: converter.String("chk-1"), ResourceName: converter.String("prod"), ResourceType: converter.String("environment"), Version: converter.String("3"),
			},
		},
		{TaskId: &taskID, Name: converter.String("Plain"), RefName: converter.String("")},
	})
	require.False(t, diags.HasError(), "%s", diags)
	var models []gateTaskModel
	require.False(t, flat.ElementsAs(ctx, &models, false).HasError())
	require.Len(t, models, 2)
	assert.True(t, models[0].ContinueOnError.ValueBool())
	assert.Equal(t, "gate1", models[0].RefName.ValueString())
	assert.Equal(t, map[string]attr.Value{"G": types.StringValue("1")}, models[0].Environment.Elements())
	assert.Equal(t, map[string]attr.Value{"TimeoutInMinutes": types.StringValue("9")}, models[0].OverrideInputs.Elements())
	cfg := models[0].CheckConfig.Attributes()
	assert.Equal(t, types.StringValue("chk-1"), cfg["id"])
	assert.Equal(t, types.StringValue("prod"), cfg["resource_name"])
	assert.Equal(t, types.StringValue("environment"), cfg["resource_type"])
	assert.Equal(t, types.StringValue("3"), cfg["version"])
	assert.False(t, models[1].ContinueOnError.ValueBool())
	assert.True(t, models[1].RefName.IsNull())
	assert.True(t, models[1].CheckConfig.IsNull(), "a gate task no check injected has no check_config")
	assert.False(t, models[1].Environment.IsNull())
	assert.Empty(t, models[1].Environment.Elements())
}

// TestReleaseDefinitionTask_schemasCarryTheSameAttributes: gate tasks and deploy phase tasks expose the shared
// attributes, with the shape the models and attribute type maps expect.
func TestReleaseDefinitionTask_schemasCarryTheSameAttributes(t *testing.T) {
	for name, tc := range map[string]struct {
		attrs map[string]schema.Attribute
		types map[string]attr.Type
	}{
		"workflow_task": {workflowTaskNestedAttributes(), workflowTaskAttrTypes},
		"gate task":     {gateTaskNestedAttributes(), gateTaskAttrTypes},
	} {
		t.Run(name, func(t *testing.T) {
			for _, attrName := range []string{"ref_name", "environment", "override_inputs", "continue_on_error", "check_config"} {
				a, ok := tc.attrs[attrName]
				require.True(t, ok, attrName)
				assert.True(t, a.GetType().Equal(tc.types[attrName]), "%s: schema type %s, attr type %s", attrName, a.GetType(), tc.types[attrName])
			}
			assert.Len(t, tc.attrs, len(tc.types), "schema and attribute type map list the same attributes")
		})
	}
}
