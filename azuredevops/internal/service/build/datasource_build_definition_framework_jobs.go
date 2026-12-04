package build

// datasource_build_definition_framework_jobs.go — the `jobs` attribute of
// data.betterado_build_definition: the phases of a classic designer pipeline with their settings,
// dependencies, variables, target and task steps.
//
// The target and the steps reuse the resource's own object types and step flatten, so the data
// source reports them exactly as the resource does. What differs is that nothing is prior state:
// every value the service reports is shown, and an agent queue is shown whenever the job has one.

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/model"
)

var (
	bddsDsJobVariableObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"value":          types.StringType,
		"is_secret":      types.BoolType,
		"allow_override": types.BoolType,
	}}
	bddsDsJobObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"name":                          types.StringType,
		"ref_name":                      types.StringType,
		"condition":                     types.StringType,
		"job_timeout_in_minutes":        types.Int64Type,
		"job_cancel_timeout_in_minutes": types.Int64Type,
		"job_authorization_scope":       types.StringType,
		"variables":                     types.MapType{ElemType: bddsDsJobVariableObjType},
		"dependencies":                  types.ListType{ElemType: bdFwJobDependencyObjType},
		"target":                        types.ListType{ElemType: bdFwJobTargetObjType},
		"steps":                         types.ListType{ElemType: bdFwJobStepObjType},
	}}
)

func bddsDsJobsAttribute() schema.Attribute {
	return schema.ListNestedAttribute{
		Computed:    true,
		Description: "The jobs (phases) of a classic designer pipeline; empty for a YAML pipeline.",
		NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"name":                          schema.StringAttribute{Computed: true, Description: "The display name of the job."},
			"ref_name":                      schema.StringAttribute{Computed: true, Description: "The reference name of the job, which other jobs name in `dependencies.scope`."},
			"condition":                     schema.StringAttribute{Computed: true, Description: "The condition under which the job runs."},
			"job_timeout_in_minutes":        schema.Int64Attribute{Computed: true, Description: "The job execution timeout in minutes."},
			"job_cancel_timeout_in_minutes": schema.Int64Attribute{Computed: true, Description: "The job cancel timeout in minutes."},
			"job_authorization_scope":       schema.StringAttribute{Computed: true, Description: "The authorization scope of the job: `projectCollection` or `project`."},
			"variables": schema.MapNestedAttribute{
				Computed:    true,
				Description: "The variables scoped to the job, keyed by variable name. The value of a secret variable is never returned by the service.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"value":          schema.StringAttribute{Computed: true, Description: "The value of the variable; null for a secret."},
					"is_secret":      schema.BoolAttribute{Computed: true, Description: "Whether the variable is secret."},
					"allow_override": schema.BoolAttribute{Computed: true, Description: "Whether the variable can be overridden at queue time."},
				}},
			},
			"dependencies": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The jobs this job depends on.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"scope": schema.StringAttribute{Computed: true, Description: "The reference name of the job depended on."},
					"event": schema.StringAttribute{Computed: true, Description: "The event of that job this job waits for."},
				}},
			},
			"target": bddsDsJobTargetAttribute(),
			"steps":  bddsDsJobStepsAttribute(),
		}},
	}
}

func bddsDsJobTargetAttribute() schema.Attribute {
	return schema.ListNestedAttribute{
		Computed:    true,
		Description: "Where the job runs.",
		NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"type":                             schema.StringAttribute{Computed: true, Description: "The kind of job: `AgentJob` (runs on an agent) or `AgentlessJob` (runs on the server)."},
			"agent_specification":              schema.StringAttribute{Computed: true, Description: "The agent specification (image identifier) of an agent job; null when the service reports none."},
			"allow_scripts_auth_access_option": schema.BoolAttribute{Computed: true, Description: "Whether scripts and other processes of an agent job can access the OAuth token; null for an agentless job."},
			"demands": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The demands of an agent job; null when it has none.",
			},
			"server_execution_options_type": schema.StringAttribute{
				Computed: true,
				Description: "The execution options type of an agentless (server) job: `None`, `Multi-Configuration` or `Multi-Agent`. " +
					"Null for a job that runs on an agent.",
			},
			"execution_options": schema.ListNestedAttribute{
				Computed:    true,
				Description: "How the job fans out; empty when the service reports no execution options.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"type":              schema.StringAttribute{Computed: true, Description: "`None`, `Multi-Configuration` or `Multi-Agent`."},
					"max_concurrency":   schema.Int64Attribute{Computed: true, Description: "The maximum number of parallel executions."},
					"multipliers":       schema.StringAttribute{Computed: true, Description: "Comma-separated variables whose values multiply the job."},
					"continue_on_error": schema.BoolAttribute{Computed: true, Description: "Whether the remaining executions continue when one fails."},
				}},
			},
			"queue": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The agent queue of the job; empty when the job has none of its own.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":      schema.Int64Attribute{Computed: true, Description: "The ID of the agent queue."},
					"name":    schema.StringAttribute{Computed: true, Description: "The name of the agent queue."},
					"pool_id": schema.Int64Attribute{Computed: true, Description: "The ID of the agent pool the queue serves."},
				}},
			},
		}},
	}
}

func bddsDsJobStepsAttribute() schema.Attribute {
	return schema.ListNestedAttribute{
		Computed:    true,
		Description: "The task steps of the job, in order.",
		NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"display_name":                schema.StringAttribute{Computed: true, Description: "The display name of the step."},
			"task_id":                     schema.StringAttribute{Computed: true, Description: "The ID (GUID) of the task the step runs."},
			"task_version_spec":           schema.StringAttribute{Computed: true, Description: "The version of the task, for example `2.*`."},
			"task_definition_type":        schema.StringAttribute{Computed: true, Description: "The kind of task: `task` or `metaTask` (a task group)."},
			"ref_name":                    schema.StringAttribute{Computed: true, Description: "The reference name of the step."},
			"condition":                   schema.StringAttribute{Computed: true, Description: "The condition under which the step runs."},
			"enabled":                     schema.BoolAttribute{Computed: true, Description: "Whether the step is enabled."},
			"always_run":                  schema.BoolAttribute{Computed: true, Description: "Whether the step runs even when a previous step failed."},
			"continue_on_error":           schema.BoolAttribute{Computed: true, Description: "Whether the job continues when the step fails."},
			"timeout_in_minutes":          schema.Int64Attribute{Computed: true, Description: "The time in minutes the step may run; `0` means no timeout."},
			"retry_count_on_task_failure": schema.Int64Attribute{Computed: true, Description: "How many times the step is retried when it fails."},
			"environment":                 schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "The environment variables of the step."},
			"inputs":                      schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "The inputs of the task."},
		}},
	}
}

// bddsDsFlattenJobs maps the designer phases of the process onto jobs. A process without phases
// (a YAML pipeline) yields an empty list.
func bddsDsFlattenJobs(ctx context.Context, process interface{}) (types.List, error) {
	empty := types.ListValueMust(bddsDsJobObjType, []attr.Value{})
	pm, ok := process.(map[string]interface{})
	if !ok {
		return empty, nil
	}
	phases, _ := pm["phases"].([]interface{})
	jobs := make([]attr.Value, 0, len(phases))
	for i, raw := range phases {
		phase, ok := raw.(map[string]interface{})
		if !ok {
			return empty, fmt.Errorf("phase %d of the process is not an object", i)
		}
		job, err := bddsDsFlattenJob(ctx, phase)
		if err != nil {
			return empty, fmt.Errorf("phase %d: %w", i, err)
		}
		jobs = append(jobs, job)
	}
	return types.ListValueMust(bddsDsJobObjType, jobs), nil
}

func bddsDsFlattenJob(ctx context.Context, phase map[string]interface{}) (types.Object, error) {
	deps := []buildDefinitionJobDependencyModel{}
	if rawDeps, ok := phase["dependencies"].([]interface{}); ok {
		for j, rd := range rawDeps {
			d, ok := rd.(map[string]interface{})
			if !ok {
				return types.ObjectNull(bddsDsJobObjType.AttrTypes), fmt.Errorf("dependency %d is not an object", j)
			}
			deps = append(deps, buildDefinitionJobDependencyModel{Scope: bdFwProcString(d, "scope"), Event: bdFwProcString(d, "event")})
		}
	}
	depList, err := bdFwListOf(ctx, bdFwJobDependencyObjType, deps)
	if err != nil {
		return types.ObjectNull(bddsDsJobObjType.AttrTypes), fmt.Errorf("dependencies: %w", err)
	}

	rawTarget, _ := phase["target"].(map[string]interface{})
	target, err := bddsDsFlattenJobTarget(ctx, rawTarget)
	if err != nil {
		return types.ObjectNull(bddsDsJobObjType.AttrTypes), fmt.Errorf("target: %w", err)
	}
	targetList, err := bdFwListOf(ctx, bdFwJobTargetObjType, []buildDefinitionJobTargetModel{target})
	if err != nil {
		return types.ObjectNull(bddsDsJobObjType.AttrTypes), fmt.Errorf("target: %w", err)
	}

	steps := []buildDefinitionJobStepModel{}
	if rawSteps, ok := phase["steps"].([]interface{}); ok {
		for i, rs := range rawSteps {
			s, ok := rs.(map[string]interface{})
			if !ok {
				return types.ObjectNull(bddsDsJobObjType.AttrTypes), fmt.Errorf("step %d is not an object", i)
			}
			step, err := flattenBdFwJobStep(ctx, s)
			if err != nil {
				return types.ObjectNull(bddsDsJobObjType.AttrTypes), fmt.Errorf("step %d: %w", i, err)
			}
			steps = append(steps, step)
		}
	}
	stepList, err := bdFwListOf(ctx, bdFwJobStepObjType, steps)
	if err != nil {
		return types.ObjectNull(bddsDsJobObjType.AttrTypes), fmt.Errorf("steps: %w", err)
	}

	return types.ObjectValueMust(bddsDsJobObjType.AttrTypes, map[string]attr.Value{
		"name":                          bdFwProcString(phase, "name"),
		"ref_name":                      bdFwProcString(phase, "refName"),
		"condition":                     bdFwProcString(phase, "condition"),
		"job_timeout_in_minutes":        bdFwProcInt(phase, "jobTimeoutInMinutes"),
		"job_cancel_timeout_in_minutes": bdFwProcInt(phase, "jobCancelTimeoutInMinutes"),
		"job_authorization_scope":       bdFwProcString(phase, "jobAuthorizationScope"),
		"variables":                     bddsDsFlattenJobVariables(phase["variables"]),
		"dependencies":                  depList,
		"target":                        targetList,
		"steps":                         stepList,
	}), nil
}

// bddsDsFlattenJobVariables maps the phase variables. The service never returns the value of a
// secret, so it is null; a job without variables yields an empty map.
func bddsDsFlattenJobVariables(raw interface{}) types.Map {
	api, _ := raw.(map[string]interface{})
	out := make(map[string]attr.Value, len(api))
	for name, rv := range api {
		v, _ := rv.(map[string]interface{})
		isSecret := bdFwProcBool(v, "isSecret")
		value := types.StringNull()
		if !isSecret.ValueBool() {
			value = bdFwProcString(v, "value")
		}
		out[name] = types.ObjectValueMust(bddsDsJobVariableObjType.AttrTypes, map[string]attr.Value{
			"value":          value,
			"is_secret":      types.BoolValue(isSecret.ValueBool()),
			"allow_override": bdFwProcBool(v, "allowOverride"),
		})
	}
	return types.MapValueMust(bddsDsJobVariableObjType, out)
}

// bddsDsFlattenJobTarget maps phase.target with the resource's own flatten, then reports what the
// resource shows only when configured: the execution options and queue the service returns, and
// the execution options type of every agentless job.
func bddsDsFlattenJobTarget(ctx context.Context, raw map[string]interface{}) (buildDefinitionJobTargetModel, error) {
	t, err := flattenBdFwJobTarget(ctx, raw, nil, false)
	if err != nil {
		return t, err
	}
	agentJob := t.Type.ValueString() == string(model.PipelineJobTypeValues.AgentJob)
	exec, hasExec := raw["executionOptions"].(map[string]interface{})
	if !hasExec && !agentJob {
		t.ServerExecutionOptionsType = types.StringValue(model.JobExecutionOptionsTypValueTypeMap[0])
	}
	if hasExec {
		block, err := flattenBdFwJobExecutionOptions(exec)
		if err != nil {
			return t, err
		}
		if t.ExecutionOptions, err = bdFwListOf(ctx, bdFwJobExecutionOptionsObjType, []buildDefinitionJobExecutionOptionsModel{block}); err != nil {
			return t, fmt.Errorf("execution_options: %w", err)
		}
		if !agentJob {
			t.ServerExecutionOptionsType = block.Type
		}
	}
	if rawQueue, ok := raw["queue"].(map[string]interface{}); ok {
		q := buildDefinitionJobQueueModel{
			ID:     bdFwProcInt(rawQueue, "id"),
			Name:   bdFwProcString(rawQueue, "name"),
			PoolID: types.Int64Null(),
		}
		if pool, ok := rawQueue["pool"].(map[string]interface{}); ok {
			q.PoolID = bdFwProcInt(pool, "id")
		}
		if t.Queue, err = bdFwListOf(ctx, bdFwJobQueueObjType, []buildDefinitionJobQueueModel{q}); err != nil {
			return t, fmt.Errorf("queue: %w", err)
		}
	}
	return t, nil
}
