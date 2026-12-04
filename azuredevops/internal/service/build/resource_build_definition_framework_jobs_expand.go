package build

// resource_build_definition_framework_jobs_expand.go — model -> API for the `jobs` block of
// betterado_build_definition. The classic designer process is sent as a map because the SDK's
// typed Phase/PhaseTarget cannot carry the execution options, queue and demands of a target.

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/model"
)

const (
	// designerProcessType is the API's process type of a classic designer pipeline (2 is YAML).
	designerProcessType = 1
	// Service defaults sent when the configuration leaves a field the service requires unset.
	defaultJobCondition      = "succeeded()"
	defaultStepCondition     = "succeeded()"
	defaultTaskDefinition    = "task"
	defaultServerMaxParallel = 50
)

// bdFwKnown reports whether a framework value carries a configured or planned value.
func bdFwKnown(v attr.Value) bool { return !v.IsNull() && !v.IsUnknown() }

// bdFwExpandJobs converts the jobs list to the API phases. A null, unknown or empty list yields nil.
func bdFwExpandJobs(ctx context.Context, jobs types.List) ([]interface{}, error) {
	if !bdFwKnown(jobs) || len(jobs.Elements()) == 0 {
		return nil, nil
	}
	var models []buildDefinitionJobModel
	if diags := jobs.ElementsAs(ctx, &models, false); diags.HasError() {
		return nil, fmt.Errorf("expanding jobs: %s", diags)
	}
	phases := make([]interface{}, 0, len(models))
	for i, j := range models {
		phase, err := bdFwExpandJob(ctx, j)
		if err != nil {
			return nil, fmt.Errorf("jobs[%d] (%s): %w", i, j.Name.ValueString(), err)
		}
		phases = append(phases, phase)
	}
	return phases, nil
}

func bdFwExpandJob(ctx context.Context, j buildDefinitionJobModel) (map[string]interface{}, error) {
	phase := map[string]interface{}{
		"name":                      j.Name.ValueString(),
		"refName":                   j.RefName.ValueString(),
		"condition":                 bdFwStringOr(j.Condition, defaultJobCondition),
		"jobAuthorizationScope":     bdFwStringOr(j.JobAuthorizationScope, string(build.BuildAuthorizationScopeValues.ProjectCollection)),
		"jobTimeoutInMinutes":       bdFwIntOr(j.JobTimeoutInMinutes, 0),
		"jobCancelTimeoutInMinutes": bdFwIntOr(j.JobCancelTimeoutInMinutes, 0),
	}

	deps, err := bdFwExpandJobDependencies(ctx, j.Dependencies)
	if err != nil {
		return nil, err
	}
	if len(deps) > 0 {
		phase["dependencies"] = deps
	}

	vars, err := bdFwExpandJobVariables(ctx, j.Variables)
	if err != nil {
		return nil, err
	}
	if len(vars) > 0 {
		phase["variables"] = vars
	}

	target, err := bdFwExpandJobTarget(ctx, j.Target)
	if err != nil {
		return nil, err
	}
	phase["target"] = target

	steps, err := bdFwExpandJobSteps(ctx, j.Steps)
	if err != nil {
		return nil, err
	}
	phase["steps"] = steps
	return phase, nil
}

func bdFwExpandJobDependencies(ctx context.Context, list types.List) ([]interface{}, error) {
	if !bdFwKnown(list) {
		return nil, nil
	}
	var deps []buildDefinitionJobDependencyModel
	if diags := list.ElementsAs(ctx, &deps, false); diags.HasError() {
		return nil, fmt.Errorf("expanding dependencies: %s", diags)
	}
	out := make([]interface{}, 0, len(deps))
	for _, d := range deps {
		out = append(out, map[string]interface{}{
			"scope": d.Scope.ValueString(),
			"event": bdFwStringOr(d.Event, "Completed"),
		})
	}
	return out, nil
}

func bdFwExpandJobVariables(ctx context.Context, m types.Map) (map[string]interface{}, error) {
	if !bdFwKnown(m) {
		return nil, nil
	}
	var vars map[string]buildDefinitionJobVariableModel
	if diags := m.ElementsAs(ctx, &vars, false); diags.HasError() {
		return nil, fmt.Errorf("expanding variables: %s", diags)
	}
	out := make(map[string]interface{}, len(vars))
	for name, v := range vars {
		isSecret := v.IsSecret.ValueBool()
		value := v.Value.ValueString()
		if isSecret {
			value = v.SecretValue.ValueString()
		}
		out[name] = map[string]interface{}{
			"value":         value,
			"isSecret":      isSecret,
			"allowOverride": !bdFwKnown(v.AllowOverride) || v.AllowOverride.ValueBool(),
		}
	}
	return out, nil
}

func bdFwExpandJobTarget(ctx context.Context, list types.List) (map[string]interface{}, error) {
	var targets []buildDefinitionJobTargetModel
	if bdFwKnown(list) {
		if diags := list.ElementsAs(ctx, &targets, false); diags.HasError() {
			return nil, fmt.Errorf("expanding target: %s", diags)
		}
	}
	if len(targets) != 1 {
		return nil, fmt.Errorf("exactly one target block is required; got %d", len(targets))
	}
	t := targets[0]
	jobType, ok := model.PipelineJobTypeTypeValueMap[t.Type.ValueString()]
	if !ok {
		return nil, fmt.Errorf("unknown target type %q", t.Type.ValueString())
	}
	agentJob := jobType == model.PipelineJobTypeTypeValueMap[string(model.PipelineJobTypeValues.AgentJob)]

	exec, err := bdFwExpandExecutionOptions(ctx, t, agentJob)
	if err != nil {
		return nil, err
	}
	target := map[string]interface{}{"type": jobType, "executionOptions": exec}

	if !agentJob {
		return target, nil
	}
	target["allowScriptsAuthAccessOption"] = bdFwKnown(t.AllowScriptsAuthAccessOption) && t.AllowScriptsAuthAccessOption.ValueBool()
	if bdFwKnown(t.AgentSpecification) && t.AgentSpecification.ValueString() != "" {
		target["agentSpecification"] = map[string]interface{}{"identifier": t.AgentSpecification.ValueString()}
	}
	if bdFwKnown(t.Demands) {
		var demands []string
		if diags := t.Demands.ElementsAs(ctx, &demands, false); diags.HasError() {
			return nil, fmt.Errorf("expanding demands: %s", diags)
		}
		if len(demands) > 0 {
			raw := make([]interface{}, len(demands))
			for i, d := range demands {
				raw[i] = d
			}
			target["demands"] = raw
		}
	}
	queue, err := bdFwExpandJobQueue(ctx, t.Queue)
	if err != nil {
		return nil, err
	}
	if queue != nil {
		target["queue"] = queue
	}
	return target, nil
}

// bdFwExpandExecutionOptions builds target.executionOptions: the execution_options block when
// present, else the server-target type of an agentless job, else `None`.
func bdFwExpandExecutionOptions(ctx context.Context, t buildDefinitionJobTargetModel, agentJob bool) (map[string]interface{}, error) {
	var blocks []buildDefinitionJobExecutionOptionsModel
	if bdFwKnown(t.ExecutionOptions) {
		if diags := t.ExecutionOptions.ElementsAs(ctx, &blocks, false); diags.HasError() {
			return nil, fmt.Errorf("expanding execution_options: %s", diags)
		}
	}
	if len(blocks) == 0 {
		optType := string(model.JobExecutionOptionsTypeValues.None)
		if !agentJob && bdFwKnown(t.ServerExecutionOptionsType) {
			optType = t.ServerExecutionOptionsType.ValueString()
		}
		if optType != string(model.JobExecutionOptionsTypeValues.None) {
			return nil, fmt.Errorf("server_execution_options_type %q needs an execution_options block", optType)
		}
		return map[string]interface{}{"type": 0}, nil
	}

	b := blocks[0]
	optType := model.JobExecutionOptionsType(b.Type.ValueString())
	switch optType {
	case model.JobExecutionOptionsTypeValues.None:
		return map[string]interface{}{"type": 0}, nil
	case model.JobExecutionOptionsTypeValues.MultiConfiguration:
		out := map[string]interface{}{
			"type":            1,
			"continueOnError": bdFwKnown(b.ContinueOnError) && b.ContinueOnError.ValueBool(),
			"multipliers":     []interface{}{b.Multipliers.ValueString()},
		}
		switch {
		case bdFwKnown(b.MaxConcurrency):
			out["maxConcurrency"] = int(b.MaxConcurrency.ValueInt64())
		case !agentJob:
			out["maxConcurrency"] = defaultServerMaxParallel
		}
		return out, nil
	case model.JobExecutionOptionsTypeValues.MultiAgent:
		out := map[string]interface{}{
			"type":            2,
			"continueOnError": bdFwKnown(b.ContinueOnError) && b.ContinueOnError.ValueBool(),
		}
		if bdFwKnown(b.MaxConcurrency) {
			out["maxConcurrency"] = int(b.MaxConcurrency.ValueInt64())
		}
		return out, nil
	}
	return nil, fmt.Errorf("unknown execution_options type %q", b.Type.ValueString())
}

func bdFwExpandJobQueue(ctx context.Context, list types.List) (map[string]interface{}, error) {
	if !bdFwKnown(list) {
		return nil, nil
	}
	var queues []buildDefinitionJobQueueModel
	if diags := list.ElementsAs(ctx, &queues, false); diags.HasError() {
		return nil, fmt.Errorf("expanding queue: %s", diags)
	}
	if len(queues) == 0 {
		return nil, nil
	}
	q := queues[0]
	out := map[string]interface{}{}
	if bdFwKnown(q.ID) {
		out["id"] = int(q.ID.ValueInt64())
	}
	if bdFwKnown(q.Name) && q.Name.ValueString() != "" {
		out["name"] = q.Name.ValueString()
		out["pool"] = map[string]interface{}{"name": q.Name.ValueString()}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("queue needs an id or a name")
	}
	return out, nil
}

func bdFwExpandJobSteps(ctx context.Context, list types.List) ([]interface{}, error) {
	if !bdFwKnown(list) {
		return []interface{}{}, nil
	}
	var steps []buildDefinitionJobStepModel
	if diags := list.ElementsAs(ctx, &steps, false); diags.HasError() {
		return nil, fmt.Errorf("expanding steps: %s", diags)
	}
	out := make([]interface{}, 0, len(steps))
	for i, s := range steps {
		environment, err := bdFwStringMap(ctx, s.Environment)
		if err != nil {
			return nil, fmt.Errorf("steps[%d].environment: %w", i, err)
		}
		inputs, err := bdFwStringMap(ctx, s.Inputs)
		if err != nil {
			return nil, fmt.Errorf("steps[%d].inputs: %w", i, err)
		}
		step := map[string]interface{}{
			"displayName": s.DisplayName.ValueString(),
			"task": map[string]interface{}{
				"id":             s.TaskID.ValueString(),
				"versionSpec":    s.TaskVersionSpec.ValueString(),
				"definitionType": bdFwStringOr(s.TaskDefinitionType, defaultTaskDefinition),
			},
			"condition":               bdFwStringOr(s.Condition, defaultStepCondition),
			"enabled":                 !bdFwKnown(s.Enabled) || s.Enabled.ValueBool(),
			"alwaysRun":               bdFwKnown(s.AlwaysRun) && s.AlwaysRun.ValueBool(),
			"continueOnError":         bdFwKnown(s.ContinueOnError) && s.ContinueOnError.ValueBool(),
			"timeoutInMinutes":        bdFwIntOr(s.TimeoutInMinutes, 0),
			"retryCountOnTaskFailure": bdFwIntOr(s.RetryCountOnTaskFailure, 0),
			"environment":             environment,
			"inputs":                  inputs,
		}
		if bdFwKnown(s.RefName) && s.RefName.ValueString() != "" {
			step["refName"] = s.RefName.ValueString()
		}
		out = append(out, step)
	}
	return out, nil
}

// bdFwStringMap converts a Terraform string map to a Go map; a null or unknown map yields an
// empty one (the service stores an absent map as empty).
func bdFwStringMap(ctx context.Context, m types.Map) (map[string]string, error) {
	out := map[string]string{}
	if !bdFwKnown(m) {
		return out, nil
	}
	if diags := m.ElementsAs(ctx, &out, false); diags.HasError() {
		return nil, fmt.Errorf("%s", diags)
	}
	return out, nil
}

func bdFwStringOr(v types.String, fallback string) string {
	if bdFwKnown(v) {
		return v.ValueString()
	}
	return fallback
}

func bdFwIntOr(v types.Int64, fallback int) int {
	if bdFwKnown(v) {
		return int(v.ValueInt64())
	}
	return fallback
}
