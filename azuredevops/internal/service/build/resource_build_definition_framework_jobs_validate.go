package build

// resource_build_definition_framework_jobs_validate.go — cross-attribute validation of the `jobs`
// block of betterado_build_definition: rules the schema validators of single attributes cannot
// express, mirroring what the service (and the SDKv2 resource) rejects.

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/model"
)

// bdFwValidateJobs checks the jobs list; ymlPath is repository.yml_path. Unknown and null
// values are skipped: they are decided at apply time.
func bdFwValidateJobs(ctx context.Context, jobs types.List, ymlPath types.String) diag.Diagnostics {
	var diags diag.Diagnostics
	if !bdFwKnown(jobs) || len(jobs.Elements()) == 0 {
		return diags
	}
	if bdFwKnown(ymlPath) && ymlPath.ValueString() != "" {
		diags.AddAttributeError(path.Root("jobs"), "Conflicting build definition process",
			"jobs defines a classic designer pipeline, which has no YAML file: leave repository.yml_path empty.")
	}
	var models []buildDefinitionJobModel
	if d := jobs.ElementsAs(ctx, &models, false); d.HasError() {
		diags.Append(d...)
		return diags
	}
	refNames := map[string]int{}
	for i, j := range models {
		base := path.Root("jobs").AtListIndex(i)
		if bdFwKnown(j.RefName) {
			if first, dup := refNames[j.RefName.ValueString()]; dup {
				diags.AddAttributeError(base.AtName("ref_name"), "Duplicate job ref_name",
					fmt.Sprintf("ref_name %q is already used by jobs[%d]; job reference names must be unique.", j.RefName.ValueString(), first))
			}
			refNames[j.RefName.ValueString()] = i
		}
		diags.Append(bdFwValidateJobTarget(ctx, base.AtName("target"), j.Target)...)
	}
	return diags
}

func bdFwValidateJobTarget(ctx context.Context, base path.Path, list types.List) diag.Diagnostics {
	var diags diag.Diagnostics
	if !bdFwKnown(list) {
		return diags
	}
	var targets []buildDefinitionJobTargetModel
	if d := list.ElementsAs(ctx, &targets, false); d.HasError() {
		diags.Append(d...)
		return diags
	}
	if len(targets) != 1 || !bdFwKnown(targets[0].Type) {
		return diags
	}
	t := targets[0]
	at := base.AtListIndex(0)
	agentJob := t.Type.ValueString() == string(model.PipelineJobTypeValues.AgentJob)

	// Settings that exist only on one kind of job.
	if agentJob {
		if bdFwKnown(t.ServerExecutionOptionsType) {
			diags.AddAttributeError(at.AtName("server_execution_options_type"), "Not valid for an AgentJob",
				"server_execution_options_type applies to an AgentlessJob; use execution_options for an AgentJob.")
		}
	} else {
		for _, f := range []struct {
			name  string
			value attrKnown
		}{
			{"agent_specification", t.AgentSpecification},
			{"allow_scripts_auth_access_option", t.AllowScriptsAuthAccessOption},
			{"demands", t.Demands},
		} {
			if f.value.IsNull() || f.value.IsUnknown() {
				continue
			}
			diags.AddAttributeError(at.AtName(f.name), "Not valid for an AgentlessJob",
				fmt.Sprintf("%s applies to an AgentJob only.", f.name))
		}
		if bdFwKnown(t.Queue) && len(t.Queue.Elements()) > 0 {
			diags.AddAttributeError(at.AtName("queue"), "Not valid for an AgentlessJob", "queue applies to an AgentJob only.")
		}
	}

	var blocks []buildDefinitionJobExecutionOptionsModel
	if bdFwKnown(t.ExecutionOptions) {
		if d := t.ExecutionOptions.ElementsAs(ctx, &blocks, false); d.HasError() {
			diags.Append(d...)
			return diags
		}
	}
	if len(blocks) == 0 {
		if bdFwKnown(t.ServerExecutionOptionsType) &&
			t.ServerExecutionOptionsType.ValueString() != string(model.JobExecutionOptionsTypeValues.None) {
			diags.AddAttributeError(at.AtName("server_execution_options_type"), "Missing execution_options",
				fmt.Sprintf("server_execution_options_type %q needs an execution_options block of the same type.", t.ServerExecutionOptionsType.ValueString()))
		}
		return diags
	}
	diags.Append(bdFwValidateExecutionOptions(at, t, blocks[0], agentJob)...)
	return diags
}

// attrKnown is the part of attr.Value the target checks need.
type attrKnown interface {
	IsNull() bool
	IsUnknown() bool
}

func bdFwValidateExecutionOptions(at path.Path, t buildDefinitionJobTargetModel, b buildDefinitionJobExecutionOptionsModel, agentJob bool) diag.Diagnostics {
	var diags diag.Diagnostics
	eo := at.AtName("execution_options").AtListIndex(0)
	if !bdFwKnown(b.Type) {
		return diags
	}
	optType := model.JobExecutionOptionsType(b.Type.ValueString())

	if !agentJob && bdFwKnown(t.ServerExecutionOptionsType) && t.ServerExecutionOptionsType.ValueString() != b.Type.ValueString() {
		diags.AddAttributeError(at.AtName("server_execution_options_type"), "Conflicting execution options type",
			fmt.Sprintf("server_execution_options_type %q differs from execution_options.type %q.", t.ServerExecutionOptionsType.ValueString(), b.Type.ValueString()))
	}
	switch optType {
	case model.JobExecutionOptionsTypeValues.MultiConfiguration:
		if !bdFwKnown(b.Multipliers) {
			diags.AddAttributeError(eo.AtName("multipliers"), "Missing multipliers",
				"multipliers must be set when execution_options.type is Multi-Configuration.")
		}
		if agentJob && !bdFwKnown(b.MaxConcurrency) {
			diags.AddAttributeError(eo.AtName("max_concurrency"), "Missing max_concurrency",
				"max_concurrency must be set for an AgentJob with Multi-Configuration.")
		}
	case model.JobExecutionOptionsTypeValues.MultiAgent:
		if !agentJob {
			diags.AddAttributeError(eo.AtName("type"), "Multi-Agent not supported",
				"Multi-Agent is only available for an AgentJob.")
		}
		if bdFwKnown(b.Multipliers) {
			diags.AddAttributeError(eo.AtName("multipliers"), "Multipliers not valid here",
				"multipliers must not be set when execution_options.type is Multi-Agent.")
		}
		if agentJob && !bdFwKnown(b.MaxConcurrency) {
			diags.AddAttributeError(eo.AtName("max_concurrency"), "Missing max_concurrency",
				"max_concurrency must be set for an AgentJob with Multi-Agent.")
		}
	case model.JobExecutionOptionsTypeValues.None:
		if bdFwKnown(b.Multipliers) {
			diags.AddAttributeError(eo.AtName("multipliers"), "Multipliers not valid here",
				"multipliers must not be set when execution_options.type is None.")
		}
	}
	return diags
}
