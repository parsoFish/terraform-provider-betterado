//go:build all || resource_build_definition_framework

package build

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// updatedClassicJobsProcessJSON is the designer process the service returns for the update step of
// TestAccBuildDefinition_Framework_classicJobs (hclBuildDefinitionClassicJobs with updated = true):
// an agent job with a Multi-Configuration fan-out, and an agentless Gate job that depends on it,
// carries the job variable Matrix and is Multi-Configuration over the variable Matrix.
const updatedClassicJobsProcessJSON = `{"type":1,"target":{"agentSpecification":{"identifier":"ubuntu-latest"}},"phases":[
  {"name":"Build","refName":"Job_1","condition":"succeededOrFailed()","jobAuthorizationScope":"project",
   "jobTimeoutInMinutes":60,"jobCancelTimeoutInMinutes":10,
   "variables":{"Flavour":{"value":"debug","allowOverride":true,"isSecret":false}},
   "target":{"type":1,"allowScriptsAuthAccessOption":false,"demands":["npm"],
     "agentSpecification":{"identifier":"ubuntu-latest"},
     "executionOptions":{"type":1,"maxConcurrency":2,"multipliers":["Flavour"],"continueOnError":false}},
   "steps":[{"displayName":"Say goodbye","enabled":false,"alwaysRun":true,"continueOnError":true,
     "condition":"succeeded()","timeoutInMinutes":5,"retryCountOnTaskFailure":1,"refName":"hello",
     "task":{"id":"` + testCmdLineTaskID + `","versionSpec":"2.*","definitionType":"task"},
     "environment":{"GREETING":"hi"},"inputs":{"script":"echo goodbye"}}]},
  {"name":"Gate","refName":"Job_2","condition":"succeeded()","jobAuthorizationScope":"projectCollection",
   "jobTimeoutInMinutes":0,"jobCancelTimeoutInMinutes":1,
   "dependencies":[{"scope":"Job_1","event":"Completed"}],
   "variables":{"Matrix":{"value":"a","allowOverride":true,"isSecret":false}},
   "target":{"type":2,"executionOptions":{"type":1,"maxConcurrency":0,"multipliers":["Matrix"],"continueOnError":false}},
   "steps":[]}]}`

// updatedClassicJobsPrior is the jobs value of the update step's configuration: what the user wrote.
func updatedClassicJobsPrior(t *testing.T) types.List {
	t.Helper()
	variable := func(name, value string) types.Map {
		m, diags := types.MapValueFrom(context.Background(), bdFwJobVariableObjType, map[string]buildDefinitionJobVariableModel{
			name: {Value: types.StringValue(value), SecretValue: types.StringNull(), IsSecret: types.BoolNull(), AllowOverride: types.BoolNull()},
		})
		require.False(t, diags.HasError(), "%s", diags)
		return m
	}
	buildExec := buildDefinitionJobExecutionOptionsModel{
		Type: types.StringValue("Multi-Configuration"), MaxConcurrency: types.Int64Value(2),
		Multipliers: types.StringValue("Flavour"), ContinueOnError: types.BoolUnknown(),
	}
	gateExec := buildDefinitionJobExecutionOptionsModel{
		Type: types.StringValue("Multi-Configuration"), MaxConcurrency: types.Int64Unknown(),
		Multipliers: types.StringValue("Matrix"), ContinueOnError: types.BoolUnknown(),
	}
	step := completeStep(buildDefinitionJobStepModel{
		DisplayName: types.StringValue("Say goodbye"), TaskID: types.StringValue(testCmdLineTaskID), TaskVersionSpec: types.StringValue("2.*"),
		TaskDefinitionType: types.StringUnknown(), RefName: types.StringValue("hello"), Condition: types.StringUnknown(),
		Enabled: types.BoolValue(false), AlwaysRun: types.BoolValue(true), ContinueOnError: types.BoolValue(true),
		TimeoutInMinutes: types.Int64Value(5), RetryCountOnTaskFailure: types.Int64Value(1),
		Environment: strMap(t, map[string]string{"GREETING": "hi"}), Inputs: strMap(t, map[string]string{"script": "echo goodbye"}),
	})
	demands, diags := types.ListValueFrom(context.Background(), types.StringType, []string{"npm"})
	require.False(t, diags.HasError(), "%s", diags)
	buildTarget := completeTarget(buildDefinitionJobTargetModel{
		Type: types.StringValue("AgentJob"), AgentSpecification: types.StringValue("ubuntu-latest"),
		AllowScriptsAuthAccessOption: types.BoolValue(false), Demands: demands,
		ServerExecutionOptionsType: types.StringNull(),
		ExecutionOptions:           objList(t, bdFwJobExecutionOptionsObjType, buildExec),
	})
	gateTarget := completeTarget(buildDefinitionJobTargetModel{
		Type: types.StringValue("AgentlessJob"), AgentSpecification: types.StringNull(),
		AllowScriptsAuthAccessOption: types.BoolUnknown(), Demands: types.ListNull(types.StringType),
		ServerExecutionOptionsType: types.StringValue("Multi-Configuration"),
		ExecutionOptions:           objList(t, bdFwJobExecutionOptionsObjType, gateExec),
	})
	return objList(
		t, bdFwJobObjType,
		completeJob(buildDefinitionJobModel{
			Name: types.StringValue("Build"), RefName: types.StringValue("Job_1"), Condition: types.StringValue("succeededOrFailed()"),
			JobTimeoutInMinutes: types.Int64Value(60), JobCancelTimeoutInMinutes: types.Int64Value(10),
			JobAuthorizationScope: types.StringValue("project"), Variables: variable("Flavour", "debug"),
			Target: objList(t, bdFwJobTargetObjType, buildTarget), Steps: objList(t, bdFwJobStepObjType, step),
		}),
		completeJob(buildDefinitionJobModel{
			Name: types.StringValue("Gate"), RefName: types.StringValue("Job_2"), Condition: types.StringUnknown(),
			JobTimeoutInMinutes: types.Int64Unknown(), JobCancelTimeoutInMinutes: types.Int64Unknown(), JobAuthorizationScope: types.StringUnknown(),
			Variables:    variable("Matrix", "a"),
			Dependencies: objList(t, bdFwJobDependencyObjType, buildDefinitionJobDependencyModel{Scope: types.StringValue("Job_1"), Event: types.StringValue("Completed")}),
			Target:       objList(t, bdFwJobTargetObjType, gateTarget),
		}),
	)
}

// updatedClassicJobsStatePath turns the dotted attribute address the acceptance test asserts
// ("jobs.1.target.0.execution_options.0.multipliers") into the framework path it addresses: a number
// indexes a list, and the segment after a map attribute names a key.
func updatedClassicJobsStatePath(t *testing.T, address string) path.Path {
	t.Helper()
	segments := strings.Split(address, ".")
	p := path.Root(segments[0])
	for i := 1; i < len(segments); i++ {
		seg := segments[i]
		if n, err := strconv.Atoi(seg); err == nil {
			p = p.AtListIndex(n)
			continue
		}
		switch segments[i-1] {
		case "variables", "environment", "inputs":
			p = p.AtMapKey(seg)
		default:
			p = p.AtName(seg)
		}
	}
	return p
}

// The update step of TestAccBuildDefinition_Framework_classicJobs asserts these attribute
// addresses; the acceptance test skips where classic pipelines are disabled, so this proves them
// instead: the service's process for the updated configuration is flattened over that
// configuration, written to a state of the real resource schema, and each address is read back.
func TestFlattenJobs_UpdatedClassicJobsAddressesTheAcceptanceTestAsserts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	jobs, err := flattenBdFwJobs(ctx, decodeProcess(t, updatedClassicJobsProcessJSON), updatedClassicJobsPrior(t))
	require.NoError(t, err)

	require.Len(t, jobs.Elements(), 2)
	model := newTestModel(t)
	model.Jobs = jobs
	s := bdSchema(t).Schema
	state := tfsdk.State{Schema: s, Raw: bdRaw(t, model)}

	want := map[string]string{
		"jobs.0.job_timeout_in_minutes":                         "60",
		"jobs.0.job_cancel_timeout_in_minutes":                  "10",
		"jobs.0.condition":                                      "succeededOrFailed()",
		"jobs.0.variables.Flavour.value":                        "debug",
		"jobs.0.target.0.allow_scripts_auth_access_option":      "false",
		"jobs.0.target.0.execution_options.0.type":              "Multi-Configuration",
		"jobs.0.target.0.execution_options.0.multipliers":       "Flavour",
		"jobs.0.target.0.execution_options.0.max_concurrency":   "2",
		"jobs.0.steps.0.display_name":                           "Say goodbye",
		"jobs.0.steps.0.enabled":                                "false",
		"jobs.0.steps.0.inputs.script":                          "echo goodbye",
		"jobs.1.name":                                           "Gate",
		"jobs.1.dependencies.0.scope":                           "Job_1",
		"jobs.1.variables.Matrix.value":                         "a",
		"jobs.1.target.0.type":                                  "AgentlessJob",
		"jobs.1.target.0.server_execution_options_type":         "Multi-Configuration",
		"jobs.1.target.0.execution_options.0.type":              "Multi-Configuration",
		"jobs.1.target.0.execution_options.0.multipliers":       "Matrix",
		"jobs.1.target.0.execution_options.0.continue_on_error": "false",
		"jobs.0.target.0.demands.0":                             "npm",
		"jobs.0.target.0.agent_specification":                   "ubuntu-latest",
		"jobs.0.steps.0.environment.GREETING":                   "hi",
		"jobs.0.steps.0.task_id":                                testCmdLineTaskID,
		"jobs.0.steps.0.timeout_in_minutes":                     "5",
		"jobs.0.steps.0.retry_count_on_task_failure":            "1",
		"jobs.0.steps.0.always_run":                             "true",
		"jobs.0.steps.0.continue_on_error":                      "true",
		"jobs.0.steps.0.ref_name":                               "hello",
		"jobs.0.job_authorization_scope":                        "project",
		"jobs.1.dependencies.0.event":                           "Completed",
		"jobs.1.condition":                                      "succeeded()",
		"jobs.1.target.0.execution_options.0.max_concurrency":   "0",
		"jobs.1.variables.Matrix.is_secret":                     "<null>",
		"jobs.1.target.0.demands":                               "<null>",
		"jobs.1.target.0.allow_scripts_auth_access_option":      "<null>",
		"jobs.1.target.0.agent_specification":                   "<null>",
		"jobs.0.target.0.server_execution_options_type":         "<null>",
	}
	for address, expected := range want {
		var got attr.Value
		diags := state.GetAttribute(ctx, updatedClassicJobsStatePath(t, address), &got)
		require.False(t, diags.HasError(), "%s: %s", address, diags)
		rendered := "<null>"
		if !got.IsNull() {
			switch v := got.(type) {
			case types.String:
				rendered = v.ValueString()
			case types.Int64:
				rendered = strconv.FormatInt(v.ValueInt64(), 10)
			case types.Bool:
				rendered = strconv.FormatBool(v.ValueBool())
			default:
				t.Fatalf("%s: unexpected %T", address, got)
			}
		}
		assert.Equal(t, expected, rendered, address)
	}
}
