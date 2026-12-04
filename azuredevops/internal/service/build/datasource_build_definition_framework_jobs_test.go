//go:build all || datasource_build_definition_framework

package build

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const bddsDsJobsDesignerProcess = `{"type":1,"phases":[
  {"name":"build","refName":"Job_1","condition":"succeeded()","jobTimeoutInMinutes":30,"jobCancelTimeoutInMinutes":5,
   "jobAuthorizationScope":"project",
   "variables":{"Flavour":{"value":"release","allowOverride":true},"Token":{"isSecret":true,"allowOverride":false}},
   "target":{"type":1,"agentSpecification":{"identifier":"ubuntu-latest"},"allowScriptsAuthAccessOption":true,
     "demands":["npm","Agent.Version -gtVersion 2.0.0"],"executionOptions":{"type":2,"maxConcurrency":3,"continueOnError":true},
     "queue":{"id":7,"name":"Default","pool":{"id":9,"name":"Azure Pipelines"}}},
   "steps":[
     {"displayName":"Say hello","refName":"hello","condition":"succeededOrFailed()","enabled":false,"alwaysRun":true,
      "continueOnError":true,"timeoutInMinutes":5,"retryCountOnTaskFailure":2,
      "environment":{"GREETING":"hi"},"inputs":{"script":"echo hello"},
      "task":{"id":"d9bafed4-0b18-4f58-968d-86655b4d2ce9","versionSpec":"2.*","definitionType":"task"}}]},
  {"name":"gate","refName":"Job_2","target":{"type":2,"executionOptions":{"type":1,"multipliers":["a","b"]}},"steps":[]}]}`

func bddsDsJobAttrs(t *testing.T, jobs types.List, i int) map[string]attr.Value {
	t.Helper()
	require.Greater(t, len(jobs.Elements()), i)
	return jobs.Elements()[i].(types.Object).Attributes()
}

func bddsDsTargetAttrs(t *testing.T, job map[string]attr.Value) map[string]attr.Value {
	t.Helper()
	targets := job["target"].(types.List).Elements()
	require.Len(t, targets, 1)
	return targets[0].(types.Object).Attributes()
}

// build-174: the variables of a job; a secret's value is never returned.
func TestDataSourceRead_ReportsTheJobVariables(t *testing.T) {
	def := apiDefinition()
	def.Process = bddsDsJSON(t, bddsDsJobsDesignerProcess)
	resp, got := bddsDsFieldsReadByName(t, def)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	vars := bddsDsJobAttrs(t, got.Jobs, 0)["variables"].(types.Map).Elements()
	require.Len(t, vars, 2)
	flavour := vars["Flavour"].(types.Object).Attributes()
	assert.Equal(t, "release", flavour["value"].(types.String).ValueString())
	assert.False(t, flavour["is_secret"].(types.Bool).ValueBool())
	assert.True(t, flavour["allow_override"].(types.Bool).ValueBool())
	token := vars["Token"].(types.Object).Attributes()
	assert.True(t, token["value"].(types.String).IsNull(), "the service never returns a secret")
	assert.True(t, token["is_secret"].(types.Bool).ValueBool())
	assert.False(t, token["allow_override"].(types.Bool).ValueBool())

	none := bddsDsJobAttrs(t, got.Jobs, 1)["variables"].(types.Map)
	assert.False(t, none.IsNull())
	assert.Empty(t, none.Elements())
}

// build-175..180: the target of a job.
func TestDataSourceRead_ReportsTheJobTarget(t *testing.T) {
	def := apiDefinition()
	def.Process = bddsDsJSON(t, bddsDsJobsDesignerProcess)
	resp, got := bddsDsFieldsReadByName(t, def)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	agent := bddsDsTargetAttrs(t, bddsDsJobAttrs(t, got.Jobs, 0))
	assert.Equal(t, "AgentJob", agent["type"].(types.String).ValueString())
	assert.Equal(t, "ubuntu-latest", agent["agent_specification"].(types.String).ValueString())
	assert.True(t, agent["allow_scripts_auth_access_option"].(types.Bool).ValueBool())
	var demands []string
	require.False(t, agent["demands"].(types.List).ElementsAs(context.Background(), &demands, false).HasError())
	assert.Equal(t, []string{"npm", "Agent.Version -gtVersion 2.0.0"}, demands)
	assert.True(t, agent["server_execution_options_type"].(types.String).IsNull())

	exec := agent["execution_options"].(types.List).Elements()
	require.Len(t, exec, 1, "the service's execution options are reported without being configured")
	execAttrs := exec[0].(types.Object).Attributes()
	assert.Equal(t, "Multi-Agent", execAttrs["type"].(types.String).ValueString())
	assert.Equal(t, int64(3), execAttrs["max_concurrency"].(types.Int64).ValueInt64())
	assert.True(t, execAttrs["continue_on_error"].(types.Bool).ValueBool())

	queue := agent["queue"].(types.List).Elements()
	require.Len(t, queue, 1, "the queue is reported whenever the job has one")
	queueAttrs := queue[0].(types.Object).Attributes()
	assert.Equal(t, int64(7), queueAttrs["id"].(types.Int64).ValueInt64())
	assert.Equal(t, "Default", queueAttrs["name"].(types.String).ValueString())
	assert.Equal(t, int64(9), queueAttrs["pool_id"].(types.Int64).ValueInt64())

	server := bddsDsTargetAttrs(t, bddsDsJobAttrs(t, got.Jobs, 1))
	assert.Equal(t, "AgentlessJob", server["type"].(types.String).ValueString())
	assert.Equal(t, "Multi-Configuration", server["server_execution_options_type"].(types.String).ValueString())
	assert.True(t, server["allow_scripts_auth_access_option"].(types.Bool).IsNull(), "an agentless job has none")
	assert.True(t, server["agent_specification"].(types.String).IsNull())
	assert.True(t, server["demands"].(types.List).IsNull())
	assert.Empty(t, server["queue"].(types.List).Elements())
	serverExec := server["execution_options"].(types.List).Elements()
	require.Len(t, serverExec, 1)
	assert.Equal(t, "a,b", serverExec[0].(types.Object).Attributes()["multipliers"].(types.String).ValueString())
}

func TestDataSourceRead_AgentlessJobWithoutExecutionOptionsIsNone(t *testing.T) {
	def := apiDefinition()
	def.Process = bddsDsJSON(t, `{"type":1,"phases":[{"name":"s","refName":"s","target":{"type":2},"steps":[]}]}`)
	resp, got := bddsDsFieldsReadByName(t, def)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	target := bddsDsTargetAttrs(t, bddsDsJobAttrs(t, got.Jobs, 0))
	assert.Equal(t, "None", target["server_execution_options_type"].(types.String).ValueString())
	assert.Empty(t, target["execution_options"].(types.List).Elements())
}

func TestDataSourceRead_JobWithoutATargetTypeIsAnError(t *testing.T) {
	def := apiDefinition()
	def.Process = bddsDsJSON(t, `{"type":1,"phases":[{"name":"s","refName":"s","steps":[]}]}`)
	resp, _ := bddsDsFieldsReadByName(t, def)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "no target type")
}

// build-181..193: the steps of a job.
func TestDataSourceRead_ReportsTheJobSteps(t *testing.T) {
	def := apiDefinition()
	def.Process = bddsDsJSON(t, bddsDsJobsDesignerProcess)
	resp, got := bddsDsFieldsReadByName(t, def)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	steps := bddsDsJobAttrs(t, got.Jobs, 0)["steps"].(types.List).Elements()
	require.Len(t, steps, 1)
	s := steps[0].(types.Object).Attributes()
	assert.Equal(t, "Say hello", s["display_name"].(types.String).ValueString())
	assert.Equal(t, "d9bafed4-0b18-4f58-968d-86655b4d2ce9", s["task_id"].(types.String).ValueString())
	assert.Equal(t, "2.*", s["task_version_spec"].(types.String).ValueString())
	assert.Equal(t, "task", s["task_definition_type"].(types.String).ValueString())
	assert.Equal(t, "hello", s["ref_name"].(types.String).ValueString())
	assert.Equal(t, "succeededOrFailed()", s["condition"].(types.String).ValueString())
	assert.False(t, s["enabled"].(types.Bool).ValueBool())
	assert.True(t, s["always_run"].(types.Bool).ValueBool())
	assert.True(t, s["continue_on_error"].(types.Bool).ValueBool())
	assert.Equal(t, int64(5), s["timeout_in_minutes"].(types.Int64).ValueInt64())
	assert.Equal(t, int64(2), s["retry_count_on_task_failure"].(types.Int64).ValueInt64())
	assert.Equal(t, "hi", s["environment"].(types.Map).Elements()["GREETING"].(types.String).ValueString())
	assert.Equal(t, "echo hello", s["inputs"].(types.Map).Elements()["script"].(types.String).ValueString())

	assert.Empty(t, bddsDsJobAttrs(t, got.Jobs, 1)["steps"].(types.List).Elements())
}

func TestDataSourceFlattenJobs_NonObjectStepIsAnError(t *testing.T) {
	_, err := bddsDsFlattenJobs(context.Background(), map[string]interface{}{"phases": []interface{}{
		map[string]interface{}{"name": "a", "target": map[string]interface{}{"type": float64(1)}, "steps": []interface{}{"oops"}},
	}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "step 0")
}
