//go:build all || resource_build_definition_framework

package build

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	testNodeToolTaskID = "31c75bbb-bcdf-4706-8d7c-4da6a1959bc2"
	testCmdLineTaskID  = "d9bafed4-0b18-4f58-968d-86655b4d2ce9"
)

// classicProcessJSON is a designer process as the service returns it: a hosted agent job with
// two steps, a second job that depends on the first, and an agentless job.
const classicProcessJSON = `{
  "type": 1,
  "target": {"agentSpecification": {"identifier": "ubuntu-latest"}},
  "phases": [
    {
      "name": "Build", "refName": "Job_1", "condition": "succeeded()",
      "jobAuthorizationScope": "project", "jobTimeoutInMinutes": 30, "jobCancelTimeoutInMinutes": 5,
      "variables": {
        "Flavour": {"value": "release", "allowOverride": true, "isSecret": false},
        "Token": {"isSecret": true, "allowOverride": false}
      },
      "target": {
        "type": 1, "allowScriptsAuthAccessOption": true, "demands": ["npm", "Agent.Version -gtVersion 2.0.0"],
        "agentSpecification": {"identifier": "ubuntu-latest"},
        "queue": {"id": 12, "name": "Azure Pipelines", "pool": {"id": 9, "name": "Azure Pipelines"}},
        "executionOptions": {"type": 1, "continueOnError": true, "maxConcurrency": 4, "multipliers": ["Platform,Config"]}
      },
      "steps": [
        {
          "displayName": "Use Node", "enabled": true, "alwaysRun": false, "continueOnError": false,
          "condition": "succeeded()", "timeoutInMinutes": 10, "retryCountOnTaskFailure": 2, "refName": "node",
          "task": {"id": "` + testNodeToolTaskID + `", "versionSpec": "1.*", "definitionType": "task"},
          "environment": {"FOO": "bar"}, "inputs": {"versionSpec": "18.x"}
        },
        {
          "displayName": "Cleanup", "enabled": false, "alwaysRun": true, "continueOnError": true,
          "condition": "always()", "timeoutInMinutes": 0, "retryCountOnTaskFailure": 0,
          "task": {"id": "` + testCmdLineTaskID + `", "versionSpec": "2.*", "definitionType": "task"},
          "environment": {}, "inputs": {"script": "echo done"}
        }
      ]
    },
    {
      "name": "Gate", "refName": "Job_2", "condition": "succeeded()", "jobAuthorizationScope": "projectCollection",
      "jobTimeoutInMinutes": 0, "jobCancelTimeoutInMinutes": 1,
      "dependencies": [{"scope": "Job_1", "event": "Completed"}],
      "target": {"type": 2, "executionOptions": {"type": 0}},
      "steps": []
    }
  ]
}`

func decodeProcess(t *testing.T, raw string) interface{} {
	t.Helper()
	var v interface{}
	require.NoError(t, json.Unmarshal([]byte(raw), &v))
	return v
}

func objList[T any](t *testing.T, objType types.ObjectType, items ...T) types.List {
	t.Helper()
	l, diags := types.ListValueFrom(context.Background(), objType, items)
	require.False(t, diags.HasError(), "%s", diags)
	return l
}

func strMap(t *testing.T, kv map[string]string) types.Map {
	t.Helper()
	m, diags := types.MapValueFrom(context.Background(), types.StringType, kv)
	require.False(t, diags.HasError(), "%s", diags)
	return m
}

// jobsFromAPI flattens the sample classic process with no prior value (an import).
func jobsFromAPI(t *testing.T, raw string) []buildDefinitionJobModel {
	t.Helper()
	ctx := context.Background()
	jobs, err := flattenBdFwJobs(ctx, decodeProcess(t, raw), types.ListNull(bdFwJobObjType))
	require.NoError(t, err)
	var out []buildDefinitionJobModel
	require.False(t, jobs.ElementsAs(ctx, &out, false).HasError())
	return out
}

// completeJob, completeTarget and completeStep give every untyped (zero-value) collection field of
// a test literal its typed null, so literals only name the fields a case cares about.
func completeJob(j buildDefinitionJobModel) buildDefinitionJobModel {
	ctx := context.Background()
	if j.Variables.ElementType(ctx) == nil {
		j.Variables = types.MapNull(bdFwJobVariableObjType)
	}
	if j.Dependencies.ElementType(ctx) == nil {
		j.Dependencies = types.ListValueMust(bdFwJobDependencyObjType, nil)
	}
	if j.Target.ElementType(ctx) == nil {
		j.Target = types.ListValueMust(bdFwJobTargetObjType, nil)
	}
	if j.Steps.ElementType(ctx) == nil {
		j.Steps = types.ListValueMust(bdFwJobStepObjType, nil)
	}
	return j
}

func completeTarget(m buildDefinitionJobTargetModel) buildDefinitionJobTargetModel {
	ctx := context.Background()
	if m.Demands.ElementType(ctx) == nil {
		m.Demands = types.ListNull(types.StringType)
	}
	if m.ExecutionOptions.ElementType(ctx) == nil {
		m.ExecutionOptions = types.ListValueMust(bdFwJobExecutionOptionsObjType, nil)
	}
	if m.Queue.ElementType(ctx) == nil {
		m.Queue = types.ListValueMust(bdFwJobQueueObjType, nil)
	}
	return m
}

func completeStep(m buildDefinitionJobStepModel) buildDefinitionJobStepModel {
	ctx := context.Background()
	if m.Environment.ElementType(ctx) == nil {
		m.Environment = types.MapNull(types.StringType)
	}
	if m.Inputs.ElementType(ctx) == nil {
		m.Inputs = types.MapNull(types.StringType)
	}
	return m
}

// ── schema ───────────────────────────────────────────────────────────────────

func TestBuildDefinitionFramework_JobsSchema(t *testing.T) {
	t.Parallel()
	resp := &resource.SchemaResponse{}
	(&BuildDefinitionResource{}).Schema(context.Background(), resource.SchemaRequest{}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())

	jobs, ok := resp.Schema.Blocks["jobs"]
	require.True(t, ok, "jobs must be a block")
	nested := jobs.GetNestedObject()
	for _, name := range []string{
		"name", "ref_name", "condition", "job_timeout_in_minutes", "job_cancel_timeout_in_minutes",
		"job_authorization_scope", "variables",
	} {
		assert.Contains(t, nested.GetAttributes(), name, "jobs.%s", name)
	}
	assert.True(t, nested.GetAttributes()["name"].IsRequired())
	assert.True(t, nested.GetAttributes()["ref_name"].IsRequired())
	for _, name := range []string{"condition", "job_timeout_in_minutes", "job_cancel_timeout_in_minutes", "job_authorization_scope"} {
		a := nested.GetAttributes()[name]
		assert.True(t, a.IsOptional() && a.IsComputed(), "jobs.%s is optional and service-defaulted", name)
	}
	for _, name := range []string{"dependencies", "target", "steps"} {
		assert.Contains(t, nested.GetBlocks(), name, "jobs.%s", name)
	}

	target := nested.GetBlocks()["target"].GetNestedObject()
	for _, name := range []string{"type", "agent_specification", "allow_scripts_auth_access_option", "demands", "server_execution_options_type"} {
		assert.Contains(t, target.GetAttributes(), name, "jobs.target.%s", name)
	}
	assert.Contains(t, target.GetBlocks(), "execution_options")
	assert.Contains(t, target.GetBlocks(), "queue")

	step := nested.GetBlocks()["steps"].GetNestedObject()
	for _, name := range []string{
		"always_run", "condition", "continue_on_error", "display_name", "enabled", "environment", "inputs",
		"ref_name", "retry_count_on_task_failure", "task_definition_type", "task_id", "task_version_spec", "timeout_in_minutes",
	} {
		assert.Contains(t, step.GetAttributes(), name, "jobs.steps.%s", name)
	}
	assert.Contains(t, resp.Schema.Attributes, "latest_build")
	assert.True(t, resp.Schema.Attributes["latest_build"].IsComputed())
	assert.False(t, resp.Schema.Attributes["latest_build"].IsOptional())
}

// ── expand ───────────────────────────────────────────────────────────────────

func TestExpandJobs_RoundTripsTheServiceShape(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	jobs := jobsFromAPI(t, classicProcessJSON)
	list := objList(t, bdFwJobObjType, jobs...)

	phases, err := bdFwExpandJobs(ctx, list)
	require.NoError(t, err)
	got, err := json.Marshal(map[string]interface{}{"phases": phases})
	require.NoError(t, err)

	var want map[string]interface{}
	require.NoError(t, json.Unmarshal([]byte(classicProcessJSON), &want))
	delete(want, "type")
	delete(want, "target")
	wantJobs := want["phases"].([]interface{})
	// The expand sends the defaults the service requires; strip them from the comparison.
	// The queue override is not shown on import, so it is not sent back.
	delete(wantJobs[0].(map[string]interface{})["target"].(map[string]interface{}), "queue")
	wantJobs[0].(map[string]interface{})["variables"] = map[string]interface{}{
		"Flavour": map[string]interface{}{"value": "release", "allowOverride": true, "isSecret": false},
		"Token":   map[string]interface{}{"value": "", "allowOverride": false, "isSecret": true},
	}
	wantBytes, err := json.Marshal(want)
	require.NoError(t, err)
	assert.JSONEq(t, string(wantBytes), string(got))
}

func TestExpandJobs_SendsTheDefaultsTheServiceRequires(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	job := completeJob(buildDefinitionJobModel{
		Name: types.StringValue("Minimal"), RefName: types.StringValue("Job_1"),
		Condition: types.StringUnknown(), JobTimeoutInMinutes: types.Int64Unknown(),
		JobCancelTimeoutInMinutes: types.Int64Unknown(), JobAuthorizationScope: types.StringUnknown(),
		Variables:    types.MapNull(bdFwJobVariableObjType),
		Dependencies: types.ListValueMust(bdFwJobDependencyObjType, nil),
		Target: objList(t, bdFwJobTargetObjType, completeTarget(buildDefinitionJobTargetModel{
			Type: types.StringValue("AgentJob"), AllowScriptsAuthAccessOption: types.BoolUnknown(),
			AgentSpecification: types.StringNull(), Demands: types.ListUnknown(types.StringType),
			ServerExecutionOptionsType: types.StringNull(),
			ExecutionOptions:           types.ListValueMust(bdFwJobExecutionOptionsObjType, nil),
			Queue:                      types.ListValueMust(bdFwJobQueueObjType, nil),
		})),
		Steps: objList(t, bdFwJobStepObjType, completeStep(buildDefinitionJobStepModel{
			DisplayName: types.StringValue("Run"), TaskID: types.StringValue(testCmdLineTaskID), TaskVersionSpec: types.StringValue("2.*"),
			TaskDefinitionType: types.StringUnknown(), RefName: types.StringUnknown(), Condition: types.StringUnknown(),
			Enabled: types.BoolUnknown(), AlwaysRun: types.BoolUnknown(), ContinueOnError: types.BoolUnknown(),
			TimeoutInMinutes: types.Int64Unknown(), RetryCountOnTaskFailure: types.Int64Unknown(),
			Environment: types.MapUnknown(types.StringType), Inputs: strMap(t, map[string]string{"script": "x"}),
		})),
	})
	phases, err := bdFwExpandJobs(ctx, objList(t, bdFwJobObjType, job))
	require.NoError(t, err)
	got, err := json.Marshal(phases)
	require.NoError(t, err)
	assert.JSONEq(t, `[{
	  "name":"Minimal","refName":"Job_1","condition":"succeeded()","jobAuthorizationScope":"projectCollection",
	  "jobTimeoutInMinutes":0,"jobCancelTimeoutInMinutes":0,
	  "target":{"type":1,"allowScriptsAuthAccessOption":false,"executionOptions":{"type":0}},
	  "steps":[{"displayName":"Run","condition":"succeeded()","enabled":true,"alwaysRun":false,"continueOnError":false,
	    "timeoutInMinutes":0,"retryCountOnTaskFailure":0,"environment":{},"inputs":{"script":"x"},
	    "task":{"id":"`+testCmdLineTaskID+`","versionSpec":"2.*","definitionType":"task"}}]
	}]`, string(got))
}

func TestExpandJobs_AgentlessJobOmitsAgentSettings(t *testing.T) {
	t.Parallel()
	job := completeJob(buildDefinitionJobModel{
		Name: types.StringValue("Server"), RefName: types.StringValue("S"),
		Variables: types.MapNull(bdFwJobVariableObjType), Dependencies: types.ListValueMust(bdFwJobDependencyObjType, nil),
		Steps: types.ListValueMust(bdFwJobStepObjType, nil),
		Target: objList(t, bdFwJobTargetObjType, completeTarget(buildDefinitionJobTargetModel{
			Type: types.StringValue("AgentlessJob"), ServerExecutionOptionsType: types.StringValue("Multi-Configuration"),
			AgentSpecification: types.StringNull(), AllowScriptsAuthAccessOption: types.BoolNull(), Demands: types.ListNull(types.StringType),
			ExecutionOptions: objList(t, bdFwJobExecutionOptionsObjType, buildDefinitionJobExecutionOptionsModel{
				Type: types.StringValue("Multi-Configuration"), Multipliers: types.StringValue("Config"),
				MaxConcurrency: types.Int64Unknown(), ContinueOnError: types.BoolNull(),
			}),
			Queue: types.ListValueMust(bdFwJobQueueObjType, nil),
		})),
	})
	phases, err := bdFwExpandJobs(context.Background(), objList(t, bdFwJobObjType, job))
	require.NoError(t, err)
	target := phases[0].(map[string]interface{})["target"].(map[string]interface{})
	assert.Equal(t, 2, target["type"])
	assert.NotContains(t, target, "allowScriptsAuthAccessOption")
	assert.NotContains(t, target, "queue")
	assert.Equal(t, map[string]interface{}{
		"type": 1, "continueOnError": false, "multipliers": []interface{}{"Config"}, "maxConcurrency": defaultServerMaxParallel,
	}, target["executionOptions"])
}

func TestExpandJobs_QueueOverride(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, tc := range map[string]struct {
		queue buildDefinitionJobQueueModel
		want  map[string]interface{}
	}{
		"by id": {
			queue: buildDefinitionJobQueueModel{ID: types.Int64Value(12), Name: types.StringUnknown(), PoolID: types.Int64Unknown()},
			want:  map[string]interface{}{"id": 12},
		},
		"by name": {
			queue: buildDefinitionJobQueueModel{ID: types.Int64Unknown(), Name: types.StringValue("Azure Pipelines"), PoolID: types.Int64Unknown()},
			want:  map[string]interface{}{"name": "Azure Pipelines", "pool": map[string]interface{}{"name": "Azure Pipelines"}},
		},
	} {
		job := completeJob(buildDefinitionJobModel{
			Name: types.StringValue("J"), RefName: types.StringValue("J"),
			Target: objList(t, bdFwJobTargetObjType, completeTarget(buildDefinitionJobTargetModel{
				Type:  types.StringValue("AgentJob"),
				Queue: objList(t, bdFwJobQueueObjType, tc.queue),
			})),
		})
		phases, err := bdFwExpandJobs(ctx, objList(t, bdFwJobObjType, job))
		require.NoError(t, err, name)
		target := phases[0].(map[string]interface{})["target"].(map[string]interface{})
		assert.Equal(t, tc.want, target["queue"], name)
	}
}

func TestExpandJobs_Errors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	base := func() buildDefinitionJobModel {
		return completeJob(buildDefinitionJobModel{
			Name: types.StringValue("J"), RefName: types.StringValue("J"),
			Variables: types.MapNull(bdFwJobVariableObjType), Dependencies: types.ListValueMust(bdFwJobDependencyObjType, nil),
			Steps: types.ListValueMust(bdFwJobStepObjType, nil),
		})
	}
	target := func(m buildDefinitionJobTargetModel) types.List { return objList(t, bdFwJobTargetObjType, m) }
	noOpts := types.ListValueMust(bdFwJobExecutionOptionsObjType, nil)
	noQueue := types.ListValueMust(bdFwJobQueueObjType, nil)

	missing := base()
	missing.Target = types.ListValueMust(bdFwJobTargetObjType, nil)
	_, err := bdFwExpandJobs(ctx, objList(t, bdFwJobObjType, missing))
	assert.ErrorContains(t, err, "exactly one target")

	badType := base()
	badType.Target = target(completeTarget(buildDefinitionJobTargetModel{Type: types.StringValue("Robot"), ExecutionOptions: noOpts, Queue: noQueue}))
	_, err = bdFwExpandJobs(ctx, objList(t, bdFwJobObjType, badType))
	assert.ErrorContains(t, err, "unknown target type")

	serverNeedsBlock := base()
	serverNeedsBlock.Target = target(completeTarget(buildDefinitionJobTargetModel{
		Type: types.StringValue("AgentlessJob"), ServerExecutionOptionsType: types.StringValue("Multi-Configuration"),
		ExecutionOptions: noOpts, Queue: noQueue,
	}))
	_, err = bdFwExpandJobs(ctx, objList(t, bdFwJobObjType, serverNeedsBlock))
	assert.ErrorContains(t, err, "needs an execution_options block")

	emptyQueue := base()
	emptyQueue.Target = target(completeTarget(buildDefinitionJobTargetModel{
		Type: types.StringValue("AgentJob"), ExecutionOptions: noOpts,
		Queue: objList(t, bdFwJobQueueObjType, buildDefinitionJobQueueModel{ID: types.Int64Unknown(), Name: types.StringUnknown(), PoolID: types.Int64Unknown()}),
	}))
	_, err = bdFwExpandJobs(ctx, objList(t, bdFwJobObjType, emptyQueue))
	assert.ErrorContains(t, err, "queue needs an id or a name")

	phases, err := bdFwExpandJobs(ctx, types.ListNull(bdFwJobObjType))
	require.NoError(t, err)
	assert.Nil(t, phases, "no jobs means a YAML process")
}

func TestExpandProcess_JobsMakeADesignerProcess(t *testing.T) {
	t.Parallel()
	phases := []interface{}{map[string]interface{}{"name": "J"}}

	process, ok := expandBdFwProcess("ignored.yml", types.StringValue("ubuntu-latest"), phases).(map[string]interface{})
	require.True(t, ok)
	assert.Equal(t, designerProcessType, process["type"])
	assert.Equal(t, phases, process["phases"])
	assert.Equal(t, map[string]interface{}{"agentSpecification": map[string]interface{}{"identifier": "ubuntu-latest"}}, process["target"])
	assert.NotContains(t, process, "yamlFilename")

	withoutSpec := expandBdFwProcess("", types.StringNull(), phases).(map[string]interface{})
	assert.NotContains(t, withoutSpec, "target")
}

// ── validation ───────────────────────────────────────────────────────────────

func validationJob(t *testing.T, ref string, target buildDefinitionJobTargetModel) buildDefinitionJobModel {
	t.Helper()
	return completeJob(buildDefinitionJobModel{
		Name: types.StringValue(ref), RefName: types.StringValue(ref),
		Variables: types.MapNull(bdFwJobVariableObjType), Dependencies: types.ListValueMust(bdFwJobDependencyObjType, nil),
		Steps:  types.ListValueMust(bdFwJobStepObjType, nil),
		Target: objList(t, bdFwJobTargetObjType, target),
	})
}

func agentTarget(mod func(*buildDefinitionJobTargetModel)) buildDefinitionJobTargetModel {
	tm := completeTarget(buildDefinitionJobTargetModel{
		Type: types.StringValue("AgentJob"), AgentSpecification: types.StringNull(), AllowScriptsAuthAccessOption: types.BoolNull(),
		Demands: types.ListNull(types.StringType), ServerExecutionOptionsType: types.StringNull(),
		ExecutionOptions: types.ListValueMust(bdFwJobExecutionOptionsObjType, nil), Queue: types.ListValueMust(bdFwJobQueueObjType, nil),
	})
	if mod != nil {
		mod(&tm)
	}
	return tm
}

func execBlock(t *testing.T, typ string, multipliers string, concurrency int64) types.List {
	t.Helper()
	b := buildDefinitionJobExecutionOptionsModel{
		Type: types.StringValue(typ), MaxConcurrency: types.Int64Null(), Multipliers: types.StringNull(), ContinueOnError: types.BoolNull(),
	}
	if multipliers != "" {
		b.Multipliers = types.StringValue(multipliers)
	}
	if concurrency > 0 {
		b.MaxConcurrency = types.Int64Value(concurrency)
	}
	return objList(t, bdFwJobExecutionOptionsObjType, b)
}

func TestValidateJobs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ok := validationJob(t, "A", agentTarget(nil))

	cases := []struct {
		name    string
		jobs    types.List
		yml     types.String
		wantErr string
	}{
		{"no jobs", types.ListValueMust(bdFwJobObjType, nil), types.StringValue("a.yml"), ""},
		{"null jobs", types.ListNull(bdFwJobObjType), types.StringValue("a.yml"), ""},
		{"unknown jobs", types.ListUnknown(bdFwJobObjType), types.StringValue("a.yml"), ""},
		{"valid", objList(t, bdFwJobObjType, ok), types.StringNull(), ""},
		{"valid with empty yml_path", objList(t, bdFwJobObjType, ok), types.StringValue(""), ""},
		{"yml_path conflicts", objList(t, bdFwJobObjType, ok), types.StringValue("a.yml"), "leave repository.yml_path empty"},
		{"duplicate ref_name", objList(t, bdFwJobObjType, ok, ok), types.StringNull(), "already used"},
		{"agentless with agent spec", objList(t, bdFwJobObjType, validationJob(t, "S", agentTarget(func(m *buildDefinitionJobTargetModel) {
			m.Type = types.StringValue("AgentlessJob")
			m.AgentSpecification = types.StringValue("ubuntu-latest")
		}))), types.StringNull(), "AgentJob only"},
		{"agentless with demands", objList(t, bdFwJobObjType, validationJob(t, "S", agentTarget(func(m *buildDefinitionJobTargetModel) {
			m.Type = types.StringValue("AgentlessJob")
			m.Demands = strList(t, "npm")
		}))), types.StringNull(), "AgentJob only"},
		{"agentless with queue", objList(t, bdFwJobObjType, validationJob(t, "S", agentTarget(func(m *buildDefinitionJobTargetModel) {
			m.Type = types.StringValue("AgentlessJob")
			m.Queue = objList(t, bdFwJobQueueObjType, buildDefinitionJobQueueModel{ID: types.Int64Value(1), Name: types.StringNull(), PoolID: types.Int64Null()})
		}))), types.StringNull(), "queue applies to an AgentJob only"},
		{"agent job with server options type", objList(t, bdFwJobObjType, validationJob(t, "A", agentTarget(func(m *buildDefinitionJobTargetModel) {
			m.ServerExecutionOptionsType = types.StringValue("None")
		}))), types.StringNull(), "applies to an AgentlessJob"},
		{"server type needs block", objList(t, bdFwJobObjType, validationJob(t, "S", agentTarget(func(m *buildDefinitionJobTargetModel) {
			m.Type = types.StringValue("AgentlessJob")
			m.ServerExecutionOptionsType = types.StringValue("Multi-Configuration")
		}))), types.StringNull(), "needs an execution_options block"},
		{"server type conflicts with block", objList(t, bdFwJobObjType, validationJob(t, "S", agentTarget(func(m *buildDefinitionJobTargetModel) {
			m.Type = types.StringValue("AgentlessJob")
			m.ServerExecutionOptionsType = types.StringValue("None")
			m.ExecutionOptions = execBlock(t, "Multi-Configuration", "Config", 0)
		}))), types.StringNull(), "differs from execution_options.type"},
		{"multi-configuration without multipliers", objList(t, bdFwJobObjType, validationJob(t, "A", agentTarget(func(m *buildDefinitionJobTargetModel) {
			m.ExecutionOptions = execBlock(t, "Multi-Configuration", "", 3)
		}))), types.StringNull(), "multipliers must be set"},
		{"agent multi-configuration without concurrency", objList(t, bdFwJobObjType, validationJob(t, "A", agentTarget(func(m *buildDefinitionJobTargetModel) {
			m.ExecutionOptions = execBlock(t, "Multi-Configuration", "Config", 0)
		}))), types.StringNull(), "max_concurrency must be set"},
		{"agent multi-configuration complete", objList(t, bdFwJobObjType, validationJob(t, "A", agentTarget(func(m *buildDefinitionJobTargetModel) {
			m.ExecutionOptions = execBlock(t, "Multi-Configuration", "Config", 3)
		}))), types.StringNull(), ""},
		{"server multi-configuration needs no concurrency", objList(t, bdFwJobObjType, validationJob(t, "S", agentTarget(func(m *buildDefinitionJobTargetModel) {
			m.Type = types.StringValue("AgentlessJob")
			m.ServerExecutionOptionsType = types.StringValue("Multi-Configuration")
			m.ExecutionOptions = execBlock(t, "Multi-Configuration", "Config", 0)
		}))), types.StringNull(), ""},
		{"multi-agent on a server job", objList(t, bdFwJobObjType, validationJob(t, "S", agentTarget(func(m *buildDefinitionJobTargetModel) {
			m.Type = types.StringValue("AgentlessJob")
			m.ExecutionOptions = execBlock(t, "Multi-Agent", "", 0)
		}))), types.StringNull(), "only available for an AgentJob"},
		{"multi-agent with multipliers", objList(t, bdFwJobObjType, validationJob(t, "A", agentTarget(func(m *buildDefinitionJobTargetModel) {
			m.ExecutionOptions = execBlock(t, "Multi-Agent", "Config", 2)
		}))), types.StringNull(), "must not be set when execution_options.type is Multi-Agent"},
		{"multi-agent without concurrency", objList(t, bdFwJobObjType, validationJob(t, "A", agentTarget(func(m *buildDefinitionJobTargetModel) {
			m.ExecutionOptions = execBlock(t, "Multi-Agent", "", 0)
		}))), types.StringNull(), "max_concurrency must be set"},
		{"none with multipliers", objList(t, bdFwJobObjType, validationJob(t, "A", agentTarget(func(m *buildDefinitionJobTargetModel) {
			m.ExecutionOptions = execBlock(t, "None", "Config", 0)
		}))), types.StringNull(), "must not be set when execution_options.type is None"},
	}
	for _, c := range cases {
		diags := bdFwValidateJobs(ctx, c.jobs, c.yml)
		if c.wantErr == "" {
			assert.False(t, diags.HasError(), "%s: %s", c.name, diags)
			continue
		}
		require.True(t, diags.HasError(), c.name)
		found := false
		for _, e := range diags.Errors() {
			if strings.Contains(e.Detail(), c.wantErr) {
				found = true
			}
		}
		assert.True(t, found, "%s: want %q in %s", c.name, c.wantErr, diags)
	}
}

// ── latest_build ─────────────────────────────────────────────────────────────

func TestFlattenLatestBuild(t *testing.T) {
	t.Parallel()
	none, err := flattenBdFwLatestBuild(nil)
	require.NoError(t, err)
	assert.True(t, none.IsNull(), "a definition that was never run has no latest build")
}

func TestFlattenLatestBuild_Populated(t *testing.T) {
	t.Parallel()
	status, result := build.BuildStatusValues.Completed, build.BuildResultValues.Succeeded
	queued := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	started := queued.Add(time.Minute)
	finished := queued.Add(5 * time.Minute)
	obj, err := flattenBdFwLatestBuild(&build.Build{
		Id: converter.Int(129), BuildNumber: converter.String("20261201.1"), Status: &status, Result: &result,
		SourceBranch: converter.String("refs/heads/main"), SourceVersion: converter.String("abc123"),
		QueueTime: &azuredevops.Time{Time: queued}, StartTime: &azuredevops.Time{Time: started}, FinishTime: &azuredevops.Time{Time: finished},
	})
	require.NoError(t, err)
	attrs := obj.Attributes()
	assert.Equal(t, int64(129), attrs["id"].(types.Int64).ValueInt64())
	assert.Equal(t, "20261201.1", attrs["build_number"].(types.String).ValueString())
	assert.Equal(t, "completed", attrs["status"].(types.String).ValueString())
	assert.Equal(t, "succeeded", attrs["result"].(types.String).ValueString())
	assert.Equal(t, "refs/heads/main", attrs["source_branch"].(types.String).ValueString())
	assert.Equal(t, "2026-12-01T10:00:00Z", attrs["queue_time"].(types.String).ValueString())
	assert.Equal(t, "2026-12-01T10:05:00Z", attrs["finish_time"].(types.String).ValueString())

	// A queued build has no result or finish time yet.
	queuedStatus := build.BuildStatusValues.NotStarted
	pending, err := flattenBdFwLatestBuild(&build.Build{Id: converter.Int(130), Status: &queuedStatus})
	require.NoError(t, err)
	assert.True(t, pending.Attributes()["result"].IsNull())
	assert.True(t, pending.Attributes()["finish_time"].IsNull())
	assert.False(t, pending.Attributes()["id"].IsUnknown())
}
