//go:build all || resource_build_definition_framework

package build

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFlattenJobs_ReadsEveryField(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	jobs := jobsFromAPI(t, classicProcessJSON)
	require.Len(t, jobs, 2)

	build := jobs[0]
	assert.Equal(t, "Build", build.Name.ValueString())
	assert.Equal(t, "Job_1", build.RefName.ValueString())
	assert.Equal(t, "succeeded()", build.Condition.ValueString())
	assert.Equal(t, "project", build.JobAuthorizationScope.ValueString())
	assert.Equal(t, int64(30), build.JobTimeoutInMinutes.ValueInt64())
	assert.Equal(t, int64(5), build.JobCancelTimeoutInMinutes.ValueInt64())

	var vars map[string]buildDefinitionJobVariableModel
	require.False(t, build.Variables.ElementsAs(ctx, &vars, false).HasError())
	assert.Equal(t, "release", vars["Flavour"].Value.ValueString())
	assert.True(t, vars["Token"].IsSecret.ValueBool())
	assert.False(t, vars["Token"].AllowOverride.ValueBool())
	assert.True(t, vars["Token"].SecretValue.IsNull(), "the service never returns a secret")

	var targets []buildDefinitionJobTargetModel
	require.False(t, build.Target.ElementsAs(ctx, &targets, false).HasError())
	require.Len(t, targets, 1)
	assert.Equal(t, "AgentJob", targets[0].Type.ValueString())
	assert.Equal(t, "ubuntu-latest", targets[0].AgentSpecification.ValueString())
	assert.True(t, targets[0].AllowScriptsAuthAccessOption.ValueBool())
	assert.Len(t, targets[0].Demands.Elements(), 2)
	assert.True(t, targets[0].ServerExecutionOptionsType.IsNull(), "an AgentJob has no server execution options")

	var exec []buildDefinitionJobExecutionOptionsModel
	require.False(t, targets[0].ExecutionOptions.ElementsAs(ctx, &exec, false).HasError())
	require.Len(t, exec, 1)
	assert.Equal(t, "Multi-Configuration", exec[0].Type.ValueString())
	assert.Equal(t, int64(4), exec[0].MaxConcurrency.ValueInt64())
	assert.Equal(t, "Platform,Config", exec[0].Multipliers.ValueString())
	assert.True(t, exec[0].ContinueOnError.ValueBool())

	assert.Empty(t, targets[0].Queue.Elements(), "the queue override is shown only when configured")

	var steps []buildDefinitionJobStepModel
	require.False(t, build.Steps.ElementsAs(ctx, &steps, false).HasError())
	require.Len(t, steps, 2)
	assert.Equal(t, "Use Node", steps[0].DisplayName.ValueString())
	assert.Equal(t, testNodeToolTaskID, steps[0].TaskID.ValueString())
	assert.Equal(t, "1.*", steps[0].TaskVersionSpec.ValueString())
	assert.Equal(t, "task", steps[0].TaskDefinitionType.ValueString())
	assert.Equal(t, "node", steps[0].RefName.ValueString())
	assert.Equal(t, int64(10), steps[0].TimeoutInMinutes.ValueInt64())
	assert.Equal(t, int64(2), steps[0].RetryCountOnTaskFailure.ValueInt64())
	assert.Equal(t, map[string]string{"FOO": "bar"}, mapOf(t, steps[0].Environment))
	assert.Equal(t, map[string]string{"versionSpec": "18.x"}, mapOf(t, steps[0].Inputs))
	assert.False(t, steps[1].Enabled.ValueBool())
	assert.True(t, steps[1].AlwaysRun.ValueBool())
	assert.True(t, steps[1].ContinueOnError.ValueBool())
	assert.Equal(t, "always()", steps[1].Condition.ValueString())
	assert.True(t, steps[1].RefName.IsNull(), "a step without a refName has none")
	assert.False(t, steps[1].Environment.IsNull(), "an empty environment is an empty map, never unknown or null")

	gate := jobs[1]
	var deps []buildDefinitionJobDependencyModel
	require.False(t, gate.Dependencies.ElementsAs(ctx, &deps, false).HasError())
	require.Len(t, deps, 1)
	assert.Equal(t, "Job_1", deps[0].Scope.ValueString())
	assert.Equal(t, "Completed", deps[0].Event.ValueString())
	assert.True(t, gate.Variables.IsNull())
	assert.Empty(t, gate.Steps.Elements())

	var serverTargets []buildDefinitionJobTargetModel
	require.False(t, gate.Target.ElementsAs(ctx, &serverTargets, false).HasError())
	assert.Equal(t, "AgentlessJob", serverTargets[0].Type.ValueString())
	assert.True(t, serverTargets[0].ServerExecutionOptionsType.IsNull(), "None is the default and stays absent")
	assert.Empty(t, serverTargets[0].ExecutionOptions.Elements())
	assert.True(t, serverTargets[0].AllowScriptsAuthAccessOption.IsNull())
}

func mapOf(t *testing.T, m types.Map) map[string]string {
	t.Helper()
	out := map[string]string{}
	require.False(t, m.ElementsAs(context.Background(), &out, false).HasError())
	return out
}

func TestFlattenJobs_ServerExecutionOptionsType(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	raw := `{"type":1,"phases":[{"name":"S","refName":"S","jobAuthorizationScope":"projectCollection",
	  "target":{"type":2,"executionOptions":{"type":1,"maxConcurrency":50,"multipliers":["Config"],"continueOnError":false}},"steps":[]}]}`

	// Import: the non-default type is shown, together with the block that carries the multipliers.
	jobs := jobsFromAPI(t, raw)
	var targets []buildDefinitionJobTargetModel
	require.False(t, jobs[0].Target.ElementsAs(ctx, &targets, false).HasError())
	assert.Equal(t, "Multi-Configuration", targets[0].ServerExecutionOptionsType.ValueString())
	assert.Len(t, targets[0].ExecutionOptions.Elements(), 1)

	// A configuration that sets only the type, with no block, keeps the block absent.
	prior := objList(t, bdFwJobObjType, completeJob(buildDefinitionJobModel{
		Name: types.StringValue("S"), RefName: types.StringValue("S"),
		Target: objList(t, bdFwJobTargetObjType, completeTarget(buildDefinitionJobTargetModel{
			Type:                       types.StringValue("AgentlessJob"),
			ServerExecutionOptionsType: types.StringValue("Multi-Configuration"),
			ExecutionOptions:           types.ListValueMust(bdFwJobExecutionOptionsObjType, nil),
		})),
	}))
	got, err := flattenBdFwJobs(ctx, decodeProcess(t, raw), prior)
	require.NoError(t, err)
	var gotJobs []buildDefinitionJobModel
	require.False(t, got.ElementsAs(ctx, &gotJobs, false).HasError())
	require.False(t, gotJobs[0].Target.ElementsAs(ctx, &targets, false).HasError())
	assert.Equal(t, "Multi-Configuration", targets[0].ServerExecutionOptionsType.ValueString())
	assert.Empty(t, targets[0].ExecutionOptions.Elements(), "a block the configuration omits stays absent")
}

// An agentless job whose configuration sets the default type "None" keeps it, and an import (no prior
// value) leaves it null: the default type is not reported, so the acceptance configuration omits it.
func TestFlattenJobs_ServerExecutionOptionsTypeNone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	raw := `{"type":1,"phases":[{"name":"G","refName":"G","jobAuthorizationScope":"projectCollection",
	  "target":{"type":2,"executionOptions":{"type":0}},"steps":[]}]}`

	prior := objList(t, bdFwJobObjType, completeJob(buildDefinitionJobModel{
		Name: types.StringValue("G"), RefName: types.StringValue("G"),
		Target: objList(t, bdFwJobTargetObjType, completeTarget(buildDefinitionJobTargetModel{
			Type:                       types.StringValue("AgentlessJob"),
			ServerExecutionOptionsType: types.StringValue("None"),
			ExecutionOptions:           types.ListValueMust(bdFwJobExecutionOptionsObjType, nil),
		})),
	}))
	got, err := flattenBdFwJobs(ctx, decodeProcess(t, raw), prior)
	require.NoError(t, err)
	var gotJobs []buildDefinitionJobModel
	require.False(t, got.ElementsAs(ctx, &gotJobs, false).HasError())
	var targets []buildDefinitionJobTargetModel
	require.False(t, gotJobs[0].Target.ElementsAs(ctx, &targets, false).HasError())
	assert.Equal(t, "None", targets[0].ServerExecutionOptionsType.ValueString())

	jobs := jobsFromAPI(t, raw)
	require.False(t, jobs[0].Target.ElementsAs(ctx, &targets, false).HasError())
	assert.True(t, targets[0].ServerExecutionOptionsType.IsNull(), "an import does not report the default type")
}

func TestFlattenJobs_QueueIsReadWhenConfigured(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	prior := objList(t, bdFwJobObjType, completeJob(buildDefinitionJobModel{
		Name: types.StringValue("Build"), RefName: types.StringValue("Job_1"),
		Target: objList(t, bdFwJobTargetObjType, completeTarget(buildDefinitionJobTargetModel{
			Type: types.StringValue("AgentJob"),
			Queue: objList(t, bdFwJobQueueObjType, buildDefinitionJobQueueModel{
				ID: types.Int64Null(), Name: types.StringValue("Azure Pipelines"), PoolID: types.Int64Unknown(),
			}),
		})),
	}))
	got, err := flattenBdFwJobs(ctx, decodeProcess(t, classicProcessJSON), prior)
	require.NoError(t, err)
	var jobs []buildDefinitionJobModel
	require.False(t, got.ElementsAs(ctx, &jobs, false).HasError())
	var targets []buildDefinitionJobTargetModel
	require.False(t, jobs[0].Target.ElementsAs(ctx, &targets, false).HasError())
	var queues []buildDefinitionJobQueueModel
	require.False(t, targets[0].Queue.ElementsAs(ctx, &queues, false).HasError())
	require.Len(t, queues, 1)
	assert.Equal(t, int64(12), queues[0].ID.ValueInt64())
	assert.Equal(t, "Azure Pipelines", queues[0].Name.ValueString())
	assert.Equal(t, int64(9), queues[0].PoolID.ValueInt64())
}

func TestFlattenJobs_PriorShapesOptionalBlocks(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	// The service reports a queue and a multi-configuration block; the configuration omitted both.
	prior := objList(t, bdFwJobObjType, completeJob(buildDefinitionJobModel{
		Name: types.StringValue("Build"), RefName: types.StringValue("Job_1"),
		Variables: types.MapNull(bdFwJobVariableObjType),
		Target: objList(t, bdFwJobTargetObjType, completeTarget(buildDefinitionJobTargetModel{
			Type:             types.StringValue("AgentJob"),
			ExecutionOptions: types.ListValueMust(bdFwJobExecutionOptionsObjType, nil),
			Queue:            types.ListValueMust(bdFwJobQueueObjType, nil),
		})),
	}))
	got, err := flattenBdFwJobs(ctx, decodeProcess(t, classicProcessJSON), prior)
	require.NoError(t, err)
	var jobs []buildDefinitionJobModel
	require.False(t, got.ElementsAs(ctx, &jobs, false).HasError())
	var targets []buildDefinitionJobTargetModel
	require.False(t, jobs[0].Target.ElementsAs(ctx, &targets, false).HasError())
	assert.Empty(t, targets[0].Queue.Elements())
	assert.Empty(t, targets[0].ExecutionOptions.Elements())
}

func TestFlattenJobs_SecretValueAndAgentSpecificationComeFromPrior(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	raw := `{"type":1,"phases":[{"name":"P","refName":"P","jobAuthorizationScope":"projectCollection",
	  "variables":{"Token":{"isSecret":true,"allowOverride":true}},
	  "target":{"type":1,"executionOptions":{"type":0}},"steps":[]}]}`
	prior := objList(t, bdFwJobObjType, completeJob(buildDefinitionJobModel{
		Name: types.StringValue("P"), RefName: types.StringValue("P"),
		Variables: func() types.Map {
			m, d := types.MapValueFrom(ctx, bdFwJobVariableObjType, map[string]buildDefinitionJobVariableModel{
				"Token": {
					Value: types.StringNull(), SecretValue: types.StringValue("s3cret"),
					IsSecret: types.BoolValue(true), AllowOverride: types.BoolNull(),
				},
			})
			require.False(t, d.HasError())
			return m
		}(),
		Target: objList(t, bdFwJobTargetObjType, completeTarget(buildDefinitionJobTargetModel{
			Type: types.StringValue("AgentJob"), AgentSpecification: types.StringValue("windows-latest"),
		})),
	}))
	got, err := flattenBdFwJobs(ctx, decodeProcess(t, raw), prior)
	require.NoError(t, err)
	var jobs []buildDefinitionJobModel
	require.False(t, got.ElementsAs(ctx, &jobs, false).HasError())

	var vars map[string]buildDefinitionJobVariableModel
	require.False(t, jobs[0].Variables.ElementsAs(ctx, &vars, false).HasError())
	assert.Equal(t, "s3cret", vars["Token"].SecretValue.ValueString())
	assert.True(t, vars["Token"].AllowOverride.IsNull(), "the default folds back to the configured null")
	assert.True(t, vars["Token"].Value.IsNull())

	var targets []buildDefinitionJobTargetModel
	require.False(t, jobs[0].Target.ElementsAs(ctx, &targets, false).HasError())
	assert.Equal(t, "windows-latest", targets[0].AgentSpecification.ValueString(), "a dropped agent specification is kept from the configuration")
}

func TestFlattenJobs_YAMLProcessHasNoJobs(t *testing.T) {
	t.Parallel()
	for name, process := range map[string]interface{}{
		"yaml":       map[string]interface{}{"type": float64(2), "yamlFilename": "a.yml"},
		"nil":        nil,
		"no phases":  map[string]interface{}{"type": float64(1)},
		"zero phase": map[string]interface{}{"type": float64(1), "phases": []interface{}{}},
	} {
		got, err := flattenBdFwJobs(context.Background(), process, types.ListNull(bdFwJobObjType))
		require.NoError(t, err, name)
		assert.False(t, got.IsNull(), name)
		assert.Empty(t, got.Elements(), name)
	}
}

func TestFlattenJobs_RejectsWhatItDoesNotUnderstand(t *testing.T) {
	t.Parallel()
	for name, raw := range map[string]string{
		"unknown target type":    `{"phases":[{"name":"a","refName":"a","target":{"type":9},"steps":[]}]}`,
		"no target type":         `{"phases":[{"name":"a","refName":"a","target":{},"steps":[]}]}`,
		"unknown exec type":      `{"phases":[{"name":"a","refName":"a","target":{"type":1,"executionOptions":{"type":7}},"steps":[]}]}`,
		"non-string input":       `{"phases":[{"name":"a","refName":"a","target":{"type":1},"steps":[{"inputs":{"n":3}}]}]}`,
		"phase is not an obj":    `{"phases":["x"]}`,
		"step is not an obj":     `{"phases":[{"name":"a","refName":"a","target":{"type":1},"steps":[5]}]}`,
		"non-string environment": `{"phases":[{"name":"a","refName":"a","target":{"type":1},"steps":[{"environment":{"n":true}}]}]}`,
	} {
		_, err := flattenBdFwJobs(context.Background(), decodeProcess(t, raw), types.ListNull(bdFwJobObjType))
		assert.Error(t, err, name)
	}
}
