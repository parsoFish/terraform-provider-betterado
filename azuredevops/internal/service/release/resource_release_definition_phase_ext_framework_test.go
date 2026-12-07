//go:build all || resource_release_definition

package release

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// releaseDefinitionDeploymentInputModel returns an all-null deploymentInputModel to override.
func releaseDefinitionDeploymentInputModel() deploymentInputModel {
	return deploymentInputModel{
		QueueID:                   types.Int64Value(7),
		Condition:                 types.StringValue("succeeded()"),
		TimeoutInMinutes:          types.Int64Value(0),
		JobCancelTimeoutInMinutes: types.Int64Value(1),
		SkipArtifactsDownload:     types.BoolValue(false),
		EnableAccessToken:         types.BoolValue(false),
		AgentSpecification:        types.StringValue(""),
		OverrideInputs:            types.MapNull(types.StringType),
		Demands:                   types.ListNull(types.StringType),
		ParallelExecution:         types.ListNull(types.ObjectType{AttrTypes: parallelExecutionAttrTypes}),
		ImageID:                   types.Int64Null(),
		ArtifactsDownloadInput:    types.ObjectNull(releaseDefinitionArtifactsDownloadInputAttrTypes),
		DeploymentHealthOption:    types.StringNull(),
		HealthPercent:             types.Int64Null(),
		Tags:                      types.ListNull(types.StringType),
	}
}

func releaseDefinitionDownloadInputsObject(entries ...map[string]attr.Value) types.Object {
	objs := make([]attr.Value, len(entries))
	for i, e := range entries {
		objs[i] = types.ObjectValueMust(releaseDefinitionDownloadInputAttrTypes, e)
	}
	return types.ObjectValueMust(releaseDefinitionArtifactsDownloadInputAttrTypes, map[string]attr.Value{
		"download_inputs": types.ListValueMust(types.ObjectType{AttrTypes: releaseDefinitionDownloadInputAttrTypes}, objs),
	})
}

// TestReleaseDefinitionPhase_artifactsDownloadInputRoundTrip covers release-021..024.
func TestReleaseDefinitionPhase_artifactsDownloadInputRoundTrip(t *testing.T) {
	ctx := context.Background()
	m := releaseDefinitionDeploymentInputModel()
	m.ArtifactsDownloadInput = releaseDefinitionDownloadInputsObject(
		map[string]attr.Value{
			"alias":                  types.StringValue("_build"),
			"artifact_download_mode": types.StringValue("Selective"),
			"artifact_items":         releaseDefinitionStringList("drop/a.txt", "drop/b.txt"),
			"artifact_type":          types.StringValue("Build"),
		},
		map[string]attr.Value{
			"alias":                  types.StringValue("_other"),
			"artifact_download_mode": types.StringValue("Skip"),
			"artifact_items":         types.ListUnknown(types.StringType),
			"artifact_type":          types.StringUnknown(),
		},
	)

	di := expandDeploymentInputFramework(ctx, m, releaseDefinitionPhaseTypeAgent)
	require.NoError(t, releaseDefinitionApplyDeploymentInputExtras(ctx, m, releaseDefinitionPhaseTypeAgent, di))

	assert.Equal(t, map[string]interface{}{"downloadInputs": []interface{}{
		map[string]interface{}{
			"alias": "_build", "artifactDownloadMode": "Selective", "artifactType": "Build",
			"artifactItems": []string{"drop/a.txt", "drop/b.txt"},
		},
		map[string]interface{}{"alias": "_other", "artifactDownloadMode": "Skip"},
	}}, di["artifactsDownloadInput"])

	// The service echoes the entries, adding empty items and the artifact type.
	echoed := map[string]interface{}{"downloadInputs": []interface{}{
		map[string]interface{}{
			"alias": "_build", "artifactDownloadMode": "Selective", "artifactType": "Build",
			"artifactItems": []interface{}{"drop/a.txt", "drop/b.txt"},
		},
		map[string]interface{}{"alias": "_other", "artifactDownloadMode": "Skip", "artifactType": "Build", "artifactItems": []interface{}{}},
	}}
	flat, diags := releaseDefinitionFlattenArtifactsDownloadInput(echoed)
	require.False(t, diags.HasError(), "%s", diags)
	var model struct {
		DownloadInputs types.List `tfsdk:"download_inputs"`
	}
	require.False(t, flat.As(ctx, &model, basetypes.ObjectAsOptions{}).HasError())
	var entries []releaseDefinitionDownloadInputModel
	require.False(t, model.DownloadInputs.ElementsAs(ctx, &entries, false).HasError())
	require.Len(t, entries, 2)
	assert.Equal(t, "Selective", entries[0].ArtifactDownloadMode.ValueString())
	assert.Equal(t, "Build", entries[1].ArtifactType.ValueString())
	assert.Empty(t, entries[1].ArtifactItems.Elements())
}

// TestReleaseDefinitionPhase_artifactsDownloadInputDefault: the service returns an empty list on
// agent phases and nothing on runOnServer phases.
func TestReleaseDefinitionPhase_artifactsDownloadInputDefault(t *testing.T) {
	flat, diags := releaseDefinitionFlattenArtifactsDownloadInput(map[string]interface{}{"downloadInputs": []interface{}{}})
	require.False(t, diags.HasError(), "%s", diags)
	assert.False(t, flat.IsNull())
	assert.Len(t, flat.Attributes()["download_inputs"].(types.List).Elements(), 0)

	absent, diags := releaseDefinitionFlattenArtifactsDownloadInput(nil)
	require.False(t, diags.HasError(), "%s", diags)
	assert.True(t, absent.IsNull())
}

func TestReleaseDefinitionPhase_artifactsDownloadInputRejectedOnServerPhase(t *testing.T) {
	ctx := context.Background()
	m := releaseDefinitionDeploymentInputModel()
	m.ArtifactsDownloadInput = releaseDefinitionDownloadInputsObject()

	err := releaseDefinitionApplyDeploymentInputExtras(ctx, m, releaseDefinitionPhaseTypeServer, map[string]interface{}{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "artifacts_download_input")
}

// TestReleaseDefinitionPhase_imageID covers release-087.
func TestReleaseDefinitionPhase_imageID(t *testing.T) {
	ctx := context.Background()
	m := releaseDefinitionDeploymentInputModel()
	m.ImageID = types.Int64Value(123)

	di := expandDeploymentInputFramework(ctx, m, releaseDefinitionPhaseTypeAgent)
	require.NoError(t, releaseDefinitionApplyDeploymentInputExtras(ctx, m, releaseDefinitionPhaseTypeAgent, di))
	assert.Equal(t, 123, di["imageId"])

	// Not configured: nothing is sent and an absent value reads back as null.
	plain := releaseDefinitionDeploymentInputModel()
	di = expandDeploymentInputFramework(ctx, plain, releaseDefinitionPhaseTypeAgent)
	require.NoError(t, releaseDefinitionApplyDeploymentInputExtras(ctx, plain, releaseDefinitionPhaseTypeAgent, di))
	assert.NotContains(t, di, "imageId")

	flat, diags := flattenDeploymentInputFramework(ctx, map[string]interface{}{"imageId": float64(123), "queueId": float64(7)})
	require.False(t, diags.HasError(), "%s", diags)
	var models []deploymentInputModel
	require.False(t, flat.ElementsAs(ctx, &models, false).HasError())
	assert.Equal(t, int64(123), models[0].ImageID.ValueInt64())
	flat, _ = flattenDeploymentInputFramework(ctx, map[string]interface{}{"queueId": float64(7)})
	require.False(t, flat.ElementsAs(ctx, &models, false).HasError())
	assert.True(t, models[0].ImageID.IsNull())

	err := releaseDefinitionApplyDeploymentInputExtras(ctx, m, releaseDefinitionPhaseTypeServer, map[string]interface{}{})
	require.Error(t, err, "image_id is an agent phase attribute")
}

// TestReleaseDefinitionPhase_machineGroupInputs covers release-089, 090 and 091.
func TestReleaseDefinitionPhase_machineGroupInputs(t *testing.T) {
	ctx := context.Background()
	m := releaseDefinitionDeploymentInputModel()
	m.DeploymentHealthOption = types.StringValue("Custom")
	m.HealthPercent = types.Int64Value(60)
	m.Tags = releaseDefinitionStringList("web", "db")

	di := expandDeploymentInputFramework(ctx, m, releaseDefinitionPhaseTypeMachineGroup)
	require.NoError(t, releaseDefinitionApplyDeploymentInputExtras(ctx, m, releaseDefinitionPhaseTypeMachineGroup, di))
	assert.Equal(t, "Custom", di["deploymentHealthOption"])
	assert.Equal(t, 60, di["healthPercent"])
	assert.Equal(t, []string{"web", "db"}, di["tags"])
	assert.Equal(t, 7, di["queueId"], "the deployment group id travels as queueId")

	flat, diags := flattenDeploymentInputFramework(ctx, map[string]interface{}{
		"queueId": float64(7), "deploymentHealthOption": "Custom", "healthPercent": float64(60), "tags": []interface{}{"web", "db"},
	})
	require.False(t, diags.HasError(), "%s", diags)
	var models []deploymentInputModel
	require.False(t, flat.ElementsAs(ctx, &models, false).HasError())
	assert.Equal(t, "Custom", models[0].DeploymentHealthOption.ValueString())
	assert.Equal(t, int64(60), models[0].HealthPercent.ValueInt64())
	var tags []string
	require.False(t, models[0].Tags.ElementsAs(ctx, &tags, false).HasError())
	assert.Equal(t, []string{"web", "db"}, tags)

	// An agent phase does not return them.
	flat, _ = flattenDeploymentInputFramework(ctx, map[string]interface{}{"queueId": float64(7)})
	require.False(t, flat.ElementsAs(ctx, &models, false).HasError())
	assert.True(t, models[0].DeploymentHealthOption.IsNull())
	assert.True(t, models[0].HealthPercent.IsNull())
	assert.True(t, models[0].Tags.IsNull())
}

// TestReleaseDefinitionPhase_machineGroupInputsRejectedOnOtherPhases: configuring them on a phase that
// cannot carry them is an error at apply, not a silently dropped value.
func TestReleaseDefinitionPhase_machineGroupInputsRejectedOnOtherPhases(t *testing.T) {
	ctx := context.Background()
	for name, mutate := range map[string]func(*deploymentInputModel){
		"deployment_health_option": func(m *deploymentInputModel) { m.DeploymentHealthOption = types.StringValue("Custom") },
		"health_percent":           func(m *deploymentInputModel) { m.HealthPercent = types.Int64Value(50) },
		"tags":                     func(m *deploymentInputModel) { m.Tags = releaseDefinitionStringList("web") },
	} {
		m := releaseDefinitionDeploymentInputModel()
		mutate(&m)
		err := releaseDefinitionApplyDeploymentInputExtras(ctx, m, releaseDefinitionPhaseTypeAgent, map[string]interface{}{})
		require.Error(t, err, name)
		assert.Contains(t, err.Error(), name)
	}
}

// TestReleaseDefinitionPhase_refName covers release-086.
func TestReleaseDefinitionPhase_refName(t *testing.T) {
	ctx := context.Background()
	phase := func(ref types.String) types.List {
		obj := types.ObjectValueMust(deployPhaseAttrTypes, map[string]attr.Value{
			"name":             types.StringValue("Agent job"),
			"rank":             types.Int64Value(1),
			"phase_type":       types.StringValue(releaseDefinitionPhaseTypeAgent),
			"deployment_input": types.ListNull(types.ObjectType{AttrTypes: deploymentInputAttrTypes}),
			"workflow_task":    types.ListNull(types.ObjectType{AttrTypes: workflowTaskAttrTypes}),
			"ref_name":         ref,
		})
		return types.ListValueMust(types.ObjectType{AttrTypes: deployPhaseAttrTypes}, []attr.Value{obj})
	}

	phases, err := expandDeployPhasesFramework(ctx, phase(types.StringValue("myphase")))
	require.NoError(t, err)
	assert.Equal(t, "myphase", phases[0].(map[string]interface{})["refName"])

	phases, err = expandDeployPhasesFramework(ctx, phase(types.StringNull()))
	require.NoError(t, err)
	assert.NotContains(t, phases[0].(map[string]interface{}), "refName")

	// The service returns refName null for a phase without one.
	raw := &[]interface{}{
		map[string]interface{}{"name": "A", "rank": float64(1), "phaseType": releaseDefinitionPhaseTypeAgent, "refName": "myphase"},
		map[string]interface{}{"name": "B", "rank": float64(2), "phaseType": releaseDefinitionPhaseTypeAgent, "refName": nil},
	}
	flat, diags := flattenDeployPhasesFramework(ctx, raw)
	require.False(t, diags.HasError(), "%s", diags)
	var models []deployPhaseModel
	require.False(t, flat.ElementsAs(ctx, &models, false).HasError())
	assert.Equal(t, "myphase", models[0].RefName.ValueString())
	assert.True(t, models[1].RefName.IsNull())
}

// TestReleaseDefinitionPhase_parallelExecutionContinueOnError covers release-085.
func TestReleaseDefinitionPhase_parallelExecutionContinueOnError(t *testing.T) {
	ctx := context.Background()
	pe := parallelExecutionModel{
		Type:              types.StringValue("multiConfiguration"),
		MaxNumberOfAgents: types.Int64Value(2),
		Multipliers:       releaseDefinitionStringList("Configuration"),
		ContinueOnError:   types.BoolValue(true),
	}
	raw := expandParallelExecutionFramework(ctx, pe)
	assert.Equal(t, true, raw["continueOnError"])

	flat, diags := flattenParallelExecutionFramework(map[string]interface{}{
		"parallelExecutionType": "multiConfiguration", "maxNumberOfAgents": float64(2), "multipliers": "Configuration", "continueOnError": true,
	})
	require.False(t, diags.HasError(), "%s", diags)
	var models []parallelExecutionModel
	require.False(t, flat.ElementsAs(ctx, &models, false).HasError())
	assert.True(t, models[0].ContinueOnError.ValueBool())

	flat, _ = flattenParallelExecutionFramework(map[string]interface{}{
		"parallelExecutionType": "multiMachine", "maxNumberOfAgents": float64(2),
	})
	require.False(t, flat.ElementsAs(ctx, &models, false).HasError())
	assert.False(t, models[0].ContinueOnError.ValueBool(), "absent reads as false")
}

// TestReleaseDefinitionPhase_workflowTaskContinueOnErrorAndCheckConfig covers release-075 and 079.
func TestReleaseDefinitionPhase_workflowTaskContinueOnErrorAndCheckConfig(t *testing.T) {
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
		ContinueOnError:         types.BoolValue(true),
		CheckConfig:             types.ObjectUnknown(releaseDefinitionCheckConfigAttrTypes),
	}
	tasks, err := expandWorkflowTasksFramework(ctx, []workflowTaskModel{model})
	require.NoError(t, err)
	require.Len(t, tasks, 1)
	require.NotNil(t, tasks[0].ContinueOnError)
	assert.True(t, *tasks[0].ContinueOnError)

	flat, diags := flattenWorkflowTasksFramework(ctx, []interface{}{map[string]interface{}{
		"taskId": "d9bafed4-0b18-4f58-968d-86655b4d2ce9", "name": "Command Line", "version": "2.*", "continueOnError": true,
		"checkConfig": map[string]interface{}{"id": "chk-1", "resourceName": "prod", "resourceType": "environment", "version": "3"},
	}, map[string]interface{}{"taskId": "28782b92-5e8e-4458-9751-a71cd1492bae", "name": "Delay"}})
	require.False(t, diags.HasError(), "%s", diags)
	var models []workflowTaskModel
	require.False(t, flat.ElementsAs(ctx, &models, false).HasError())
	require.Len(t, models, 2)
	assert.True(t, models[0].ContinueOnError.ValueBool())
	cfg := models[0].CheckConfig.Attributes()
	assert.Equal(t, types.StringValue("chk-1"), cfg["id"])
	assert.Equal(t, types.StringValue("prod"), cfg["resource_name"])
	assert.Equal(t, types.StringValue("environment"), cfg["resource_type"])
	assert.Equal(t, types.StringValue("3"), cfg["version"])
	assert.False(t, models[1].ContinueOnError.ValueBool())
	assert.True(t, models[1].CheckConfig.IsNull(), "a task no check injected has no check_config")
}
