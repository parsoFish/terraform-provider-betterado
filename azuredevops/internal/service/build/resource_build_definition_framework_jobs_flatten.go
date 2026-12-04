package build

// resource_build_definition_framework_jobs_flatten.go — API -> model for the `jobs` block of
// betterado_build_definition. The service returns the designer process as a decoded JSON map.
//
// Prior state decides only what the service cannot: secret values it never returns, optional
// blocks the configuration may legitimately omit (they stay absent while the service reports the
// default; the queue override stays absent unless configured), and the agent specification it
// may drop. Everything else is the service's value.

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/model"
)

// bdFwEmptyJobs is the jobs value of a definition that is not a classic designer pipeline.
func bdFwEmptyJobs() types.List { return types.ListValueMust(bdFwJobObjType, []attr.Value{}) }

// flattenBdFwJobs maps the phases of a designer process onto the jobs list. A process without
// phases (a YAML pipeline) yields an empty list. prior supplies the secret values and the
// optional blocks of the configuration.
func flattenBdFwJobs(ctx context.Context, process interface{}, prior types.List) (types.List, error) {
	pm, ok := process.(map[string]interface{})
	if !ok {
		return bdFwEmptyJobs(), nil
	}
	rawPhases, ok := pm["phases"].([]interface{})
	if !ok || len(rawPhases) == 0 {
		return bdFwEmptyJobs(), nil
	}
	var priorJobs []buildDefinitionJobModel
	if bdFwKnown(prior) {
		if diags := prior.ElementsAs(ctx, &priorJobs, false); diags.HasError() {
			priorJobs = nil
		}
	}
	jobs := make([]buildDefinitionJobModel, 0, len(rawPhases))
	for i, raw := range rawPhases {
		phase, ok := raw.(map[string]interface{})
		if !ok {
			return bdFwEmptyJobs(), fmt.Errorf("phase %d of the process is not an object", i)
		}
		var priorJob *buildDefinitionJobModel
		if i < len(priorJobs) {
			priorJob = &priorJobs[i]
		}
		job, err := flattenBdFwJob(ctx, phase, priorJob)
		if err != nil {
			return bdFwEmptyJobs(), fmt.Errorf("phase %d: %w", i, err)
		}
		jobs = append(jobs, job)
	}
	list, diags := types.ListValueFrom(ctx, bdFwJobObjType, jobs)
	if diags.HasError() {
		return bdFwEmptyJobs(), fmt.Errorf("converting jobs to list value: %s", diags)
	}
	return list, nil
}

func flattenBdFwJob(ctx context.Context, phase map[string]interface{}, prior *buildDefinitionJobModel) (buildDefinitionJobModel, error) {
	job := buildDefinitionJobModel{
		Name:                      bdFwProcString(phase, "name"),
		RefName:                   bdFwProcString(phase, "refName"),
		Condition:                 bdFwProcString(phase, "condition"),
		JobTimeoutInMinutes:       bdFwProcInt(phase, "jobTimeoutInMinutes"),
		JobCancelTimeoutInMinutes: bdFwProcInt(phase, "jobCancelTimeoutInMinutes"),
		JobAuthorizationScope:     bdFwProcString(phase, "jobAuthorizationScope"),
	}
	if prior == nil {
		prior = &buildDefinitionJobModel{
			Variables: types.MapNull(bdFwJobVariableObjType),
			Target:    types.ListNull(bdFwJobTargetObjType),
		}
	}

	vars, err := flattenBdFwJobVariables(ctx, phase["variables"], prior.Variables)
	if err != nil {
		return job, err
	}
	job.Variables = vars

	deps := []buildDefinitionJobDependencyModel{}
	if rawDeps, ok := phase["dependencies"].([]interface{}); ok {
		for _, rd := range rawDeps {
			if d, ok := rd.(map[string]interface{}); ok {
				deps = append(deps, buildDefinitionJobDependencyModel{
					Scope: bdFwProcString(d, "scope"),
					Event: bdFwProcString(d, "event"),
				})
			}
		}
	}
	if job.Dependencies, err = bdFwListOf(ctx, bdFwJobDependencyObjType, deps); err != nil {
		return job, fmt.Errorf("dependencies: %w", err)
	}

	var priorTarget *buildDefinitionJobTargetModel
	hasPrior := false
	if bdFwKnown(prior.Target) {
		var targets []buildDefinitionJobTargetModel
		if diags := prior.Target.ElementsAs(ctx, &targets, false); !diags.HasError() && len(targets) > 0 {
			priorTarget = &targets[0]
		}
		hasPrior = true
	}
	rawTarget, _ := phase["target"].(map[string]interface{})
	target, err := flattenBdFwJobTarget(ctx, rawTarget, priorTarget, hasPrior)
	if err != nil {
		return job, fmt.Errorf("target: %w", err)
	}
	if job.Target, err = bdFwListOf(ctx, bdFwJobTargetObjType, []buildDefinitionJobTargetModel{target}); err != nil {
		return job, fmt.Errorf("target: %w", err)
	}

	steps := []buildDefinitionJobStepModel{}
	if rawSteps, ok := phase["steps"].([]interface{}); ok {
		for i, rs := range rawSteps {
			s, ok := rs.(map[string]interface{})
			if !ok {
				return job, fmt.Errorf("step %d is not an object", i)
			}
			step, err := flattenBdFwJobStep(ctx, s)
			if err != nil {
				return job, fmt.Errorf("step %d: %w", i, err)
			}
			steps = append(steps, step)
		}
	}
	if job.Steps, err = bdFwListOf(ctx, bdFwJobStepObjType, steps); err != nil {
		return job, fmt.Errorf("steps: %w", err)
	}
	return job, nil
}

// flattenBdFwJobVariables maps the phase variables. No variables yields null unless the prior
// value was an explicit empty map. Secret values are kept from the prior value.
func flattenBdFwJobVariables(ctx context.Context, raw interface{}, prior types.Map) (types.Map, error) {
	api, _ := raw.(map[string]interface{})
	if len(api) == 0 {
		if bdFwKnown(prior) && len(prior.Elements()) == 0 {
			return prior, nil
		}
		return types.MapNull(bdFwJobVariableObjType), nil
	}
	priorByName := map[string]buildDefinitionJobVariableModel{}
	if bdFwKnown(prior) {
		if diags := prior.ElementsAs(ctx, &priorByName, false); diags.HasError() {
			priorByName = map[string]buildDefinitionJobVariableModel{}
		}
	}
	out := make(map[string]buildDefinitionJobVariableModel, len(api))
	for name, rv := range api {
		v, _ := rv.(map[string]interface{})
		isSecret := bdFwProcBool(v, "isSecret").ValueBool()
		allowOverride := bdFwProcBool(v, "allowOverride").ValueBool()
		apiValue := ""
		if s, ok := v["value"].(string); ok && !isSecret {
			apiValue = s
		}
		p := priorByName[name]
		vm := buildDefinitionJobVariableModel{
			Value:         types.StringValue(apiValue),
			SecretValue:   types.StringNull(),
			IsSecret:      types.BoolValue(isSecret),
			AllowOverride: types.BoolValue(allowOverride),
		}
		if !isSecret && p.IsSecret.IsNull() {
			vm.IsSecret = types.BoolNull()
		}
		if allowOverride && p.AllowOverride.IsNull() {
			vm.AllowOverride = types.BoolNull()
		}
		if apiValue == "" && (p.Value.IsNull() || p.Value.ValueString() != "") {
			vm.Value = types.StringNull()
		}
		if bdFwKnown(p.SecretValue) {
			vm.SecretValue = p.SecretValue
		}
		out[name] = vm
	}
	m, diags := types.MapValueFrom(ctx, bdFwJobVariableObjType, out)
	if diags.HasError() {
		return types.MapNull(bdFwJobVariableObjType), fmt.Errorf("converting variables: %s", diags)
	}
	return m, nil
}

// flattenBdFwJobTarget maps phase.target. hasPrior is true when the job exists in the prior
// value (create, update, refresh); false on import, where every block the service reports is
// shown.
func flattenBdFwJobTarget(ctx context.Context, raw map[string]interface{}, prior *buildDefinitionJobTargetModel, hasPrior bool) (buildDefinitionJobTargetModel, error) {
	t := buildDefinitionJobTargetModel{
		AgentSpecification:           types.StringNull(),
		AllowScriptsAuthAccessOption: bdFwProcBool(raw, "allowScriptsAuthAccessOption"),
		ServerExecutionOptionsType:   types.StringNull(),
		Demands:                      types.ListNull(types.StringType),
		ExecutionOptions:             types.ListValueMust(bdFwJobExecutionOptionsObjType, []attr.Value{}),
		Queue:                        types.ListValueMust(bdFwJobQueueObjType, []attr.Value{}),
	}
	typeNum, ok := bdFwProcIntValue(raw, "type")
	if !ok {
		return t, fmt.Errorf("the service returned no target type")
	}
	typeName, ok := model.PipelineJobTypeValueTypeMap[typeNum]
	if !ok {
		return t, fmt.Errorf("unsupported target type %d", typeNum)
	}
	t.Type = types.StringValue(typeName)
	agentJob := typeName == string(model.PipelineJobTypeValues.AgentJob)

	if spec, ok := raw["agentSpecification"].(map[string]interface{}); ok {
		t.AgentSpecification = bdFwProcString(spec, "identifier")
	} else if prior != nil && bdFwKnown(prior.AgentSpecification) {
		t.AgentSpecification = prior.AgentSpecification
	}

	priorEmptyDemands := prior != nil && bdFwKnown(prior.Demands) && len(prior.Demands.Elements()) == 0
	var demands []string
	if rawDemands, ok := raw["demands"].([]interface{}); ok {
		for _, d := range rawDemands {
			if s, ok := d.(string); ok {
				demands = append(demands, s)
			}
		}
	}
	switch {
	case len(demands) > 0:
		list, diags := types.ListValueFrom(ctx, types.StringType, demands)
		if diags.HasError() {
			return t, fmt.Errorf("converting demands: %s", diags)
		}
		t.Demands = list
	case priorEmptyDemands:
		t.Demands = prior.Demands
	}
	if !agentJob {
		// Agent-only settings do not apply to a server job.
		t.AllowScriptsAuthAccessOption = types.BoolNull()
	}

	exec, _ := raw["executionOptions"].(map[string]interface{})
	execType, _ := bdFwProcIntValue(exec, "type")
	priorExec := prior != nil && bdFwKnown(prior.ExecutionOptions) && len(prior.ExecutionOptions.Elements()) > 0
	if priorExec || (!hasPrior && execType != 0) {
		block, err := flattenBdFwJobExecutionOptions(exec)
		if err != nil {
			return t, err
		}
		list, diags := types.ListValueFrom(ctx, bdFwJobExecutionOptionsObjType, []buildDefinitionJobExecutionOptionsModel{block})
		if diags.HasError() {
			return t, fmt.Errorf("converting execution_options: %s", diags)
		}
		t.ExecutionOptions = list
	}
	if !agentJob {
		priorServerType := prior != nil && bdFwKnown(prior.ServerExecutionOptionsType)
		if name, ok := model.JobExecutionOptionsTypValueTypeMap[execType]; ok && (priorServerType || execType != 0) {
			t.ServerExecutionOptionsType = types.StringValue(name)
		}
	}

	priorQueue := prior != nil && bdFwKnown(prior.Queue) && len(prior.Queue.Elements()) > 0
	// The queue is an override: it is shown only for a job whose configuration sets it, so the queue
	// the service may attach to every agent job never appears as a difference.
	if rawQueue, ok := raw["queue"].(map[string]interface{}); ok && priorQueue {
		q := buildDefinitionJobQueueModel{
			ID:     bdFwProcInt(rawQueue, "id"),
			Name:   bdFwProcString(rawQueue, "name"),
			PoolID: types.Int64Null(),
		}
		if pool, ok := rawQueue["pool"].(map[string]interface{}); ok {
			q.PoolID = bdFwProcInt(pool, "id")
		}
		list, diags := types.ListValueFrom(ctx, bdFwJobQueueObjType, []buildDefinitionJobQueueModel{q})
		if diags.HasError() {
			return t, fmt.Errorf("converting queue: %s", diags)
		}
		t.Queue = list
	}
	return t, nil
}

func flattenBdFwJobExecutionOptions(exec map[string]interface{}) (buildDefinitionJobExecutionOptionsModel, error) {
	typeNum, _ := bdFwProcIntValue(exec, "type")
	name, ok := model.JobExecutionOptionsTypValueTypeMap[typeNum]
	if !ok {
		return buildDefinitionJobExecutionOptionsModel{}, fmt.Errorf("unsupported execution options type %d", typeNum)
	}
	block := buildDefinitionJobExecutionOptionsModel{
		Type:            types.StringValue(name),
		MaxConcurrency:  bdFwProcInt(exec, "maxConcurrency"),
		Multipliers:     types.StringNull(),
		ContinueOnError: bdFwProcBool(exec, "continueOnError"),
	}
	if rawMult, ok := exec["multipliers"].([]interface{}); ok && len(rawMult) > 0 {
		parts := make([]string, 0, len(rawMult))
		for _, m := range rawMult {
			if s, ok := m.(string); ok {
				parts = append(parts, s)
			}
		}
		block.Multipliers = types.StringValue(strings.Join(parts, ","))
	}
	return block, nil
}

func flattenBdFwJobStep(ctx context.Context, raw map[string]interface{}) (buildDefinitionJobStepModel, error) {
	step := buildDefinitionJobStepModel{
		DisplayName:             bdFwProcString(raw, "displayName"),
		RefName:                 bdFwProcString(raw, "refName"),
		Condition:               bdFwProcString(raw, "condition"),
		Enabled:                 bdFwProcBool(raw, "enabled"),
		AlwaysRun:               bdFwProcBool(raw, "alwaysRun"),
		ContinueOnError:         bdFwProcBool(raw, "continueOnError"),
		TimeoutInMinutes:        bdFwProcInt(raw, "timeoutInMinutes"),
		RetryCountOnTaskFailure: bdFwProcInt(raw, "retryCountOnTaskFailure"),
		TaskID:                  types.StringNull(),
		TaskVersionSpec:         types.StringNull(),
		TaskDefinitionType:      types.StringNull(),
	}
	if task, ok := raw["task"].(map[string]interface{}); ok {
		step.TaskID = bdFwProcString(task, "id")
		step.TaskVersionSpec = bdFwProcString(task, "versionSpec")
		step.TaskDefinitionType = bdFwProcString(task, "definitionType")
	}
	var err error
	if step.Environment, err = bdFwProcStringMap(ctx, raw["environment"]); err != nil {
		return step, fmt.Errorf("environment: %w", err)
	}
	if step.Inputs, err = bdFwProcStringMap(ctx, raw["inputs"]); err != nil {
		return step, fmt.Errorf("inputs: %w", err)
	}
	return step, nil
}

// bdFwListOf converts a model slice to a list value of the given object type; an empty slice
// yields an empty (non-null) list, the value of an absent block.
func bdFwListOf[T any](ctx context.Context, objType types.ObjectType, items []T) (types.List, error) {
	if len(items) == 0 {
		return types.ListValueMust(objType, []attr.Value{}), nil
	}
	list, diags := types.ListValueFrom(ctx, objType, items)
	if diags.HasError() {
		return types.ListNull(objType), fmt.Errorf("%s", diags)
	}
	return list, nil
}

// ── JSON accessors for the decoded process map ───────────────────────────────

func bdFwProcString(m map[string]interface{}, key string) types.String {
	if s, ok := m[key].(string); ok {
		return types.StringValue(s)
	}
	return types.StringNull()
}

func bdFwProcBool(m map[string]interface{}, key string) types.Bool {
	if b, ok := m[key].(bool); ok {
		return types.BoolValue(b)
	}
	return types.BoolNull()
}

// bdFwProcIntValue reads a JSON number as an int.
func bdFwProcIntValue(m map[string]interface{}, key string) (int, bool) {
	switch n := m[key].(type) {
	case float64:
		return int(n), true
	case int:
		return n, true
	case int64:
		return int(n), true
	}
	return 0, false
}

func bdFwProcInt(m map[string]interface{}, key string) types.Int64 {
	if n, ok := bdFwProcIntValue(m, key); ok {
		return types.Int64Value(int64(n))
	}
	return types.Int64Null()
}

// bdFwProcStringMap converts a decoded JSON object of strings to a map value; absent yields an
// empty map. A non-string member is a service response this provider does not understand.
func bdFwProcStringMap(ctx context.Context, raw interface{}) (types.Map, error) {
	out := map[string]string{}
	if m, ok := raw.(map[string]interface{}); ok {
		for k, v := range m {
			s, ok := v.(string)
			if !ok {
				return types.MapNull(types.StringType), fmt.Errorf("value of %q is %T, not a string", k, v)
			}
			out[k] = s
		}
	}
	m, diags := types.MapValueFrom(ctx, types.StringType, out)
	if diags.HasError() {
		return types.MapNull(types.StringType), fmt.Errorf("%s", diags)
	}
	return m, nil
}
