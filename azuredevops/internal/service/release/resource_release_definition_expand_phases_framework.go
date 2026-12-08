package release

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// expandDeployPhasesFramework converts the deploy_phase list into []interface{} for the ADO API.
// The ADO API expects deploy phases as raw maps (not typed structs).
func expandDeployPhasesFramework(ctx context.Context, list types.List) ([]interface{}, error) {
	var phaseModels []deployPhaseModel
	if d := list.ElementsAs(ctx, &phaseModels, false); d.HasError() {
		return nil, fmt.Errorf("decoding deploy_phase: %s", d)
	}

	phases := make([]interface{}, 0, len(phaseModels))
	for _, p := range phaseModels {
		// ADO rejects empty deploy-phase names (VS402859). Default to a
		// conventional name so that omitting the optional `name` attribute in
		// HCL still produces a valid API payload.
		phaseName := p.Name.ValueString()
		if phaseName == "" {
			switch p.PhaseType.ValueString() {
			case "runOnServer":
				phaseName = "Agentless job"
			default:
				phaseName = "Agent job"
			}
		}
		phaseRaw := map[string]interface{}{
			"name":      phaseName,
			"rank":      int(p.Rank.ValueInt64()),
			"phaseType": p.PhaseType.ValueString(),
		}
		if !p.RefName.IsNull() && !p.RefName.IsUnknown() && p.RefName.ValueString() != "" {
			phaseRaw["refName"] = p.RefName.ValueString()
		}

		// deployment_input
		if !p.DeploymentInput.IsNull() && !p.DeploymentInput.IsUnknown() {
			var diModels []deploymentInputModel
			if d := p.DeploymentInput.ElementsAs(ctx, &diModels, false); d.HasError() {
				return nil, fmt.Errorf("decoding deployment_input: %s", d)
			}
			if len(diModels) > 0 {
				di := expandDeploymentInputFramework(ctx, diModels[0], p.PhaseType.ValueString())
				if err := releaseDefinitionApplyDeploymentInputExtras(ctx, diModels[0], p.PhaseType.ValueString(), di); err != nil {
					return nil, fmt.Errorf("deploy_phase %q: %w", phaseName, err)
				}
				phaseRaw["deploymentInput"] = di
			}
		}

		// workflow_task
		if !p.WorkflowTask.IsNull() && !p.WorkflowTask.IsUnknown() {
			var taskModels []workflowTaskModel
			if d := p.WorkflowTask.ElementsAs(ctx, &taskModels, false); d.HasError() {
				return nil, fmt.Errorf("decoding workflow_task: %s", d)
			}
			if len(taskModels) > 0 {
				tasks, err := expandWorkflowTasksFramework(ctx, taskModels)
				if err != nil {
					return nil, fmt.Errorf("deploy_phase %q: %w", phaseName, err)
				}
				phaseRaw["workflowTasks"] = tasks
			}
		}

		phases = append(phases, phaseRaw)
	}
	return phases, nil
}

// expandDeploymentInputFramework converts a deploymentInputModel to the ADO API map shape.
func expandDeploymentInputFramework(ctx context.Context, m deploymentInputModel, phaseType string) map[string]interface{} {
	di := map[string]interface{}{
		"timeoutInMinutes":          int(m.TimeoutInMinutes.ValueInt64()),
		"jobCancelTimeoutInMinutes": int(m.JobCancelTimeoutInMinutes.ValueInt64()),
		"condition":                 m.Condition.ValueString(),
		"skipArtifactsDownload":     m.SkipArtifactsDownload.ValueBool(),
		"enableAccessToken":         m.EnableAccessToken.ValueBool(),
	}

	// Only include queueId for agent-based phases.
	queueID := int(m.QueueID.ValueInt64())
	if phaseType != "runOnServer" && queueID != 0 {
		di["queueId"] = queueID
	}

	// Agent specification
	agentSpec := m.AgentSpecification.ValueString()
	if agentSpec != "" {
		di["agentSpecification"] = map[string]interface{}{"identifier": agentSpec}
	}

	// Override inputs
	if !m.OverrideInputs.IsNull() && !m.OverrideInputs.IsUnknown() {
		var oiMap map[string]string
		if d := m.OverrideInputs.ElementsAs(ctx, &oiMap, false); !d.HasError() && len(oiMap) > 0 {
			di["overrideInputs"] = oiMap
		}
	}

	// Demands
	if !m.Demands.IsNull() && !m.Demands.IsUnknown() {
		var demandStrs []string
		if d := m.Demands.ElementsAs(ctx, &demandStrs, false); !d.HasError() && len(demandStrs) > 0 {
			di["demands"] = demandStrs
		}
	}

	// Parallel execution
	if !m.ParallelExecution.IsNull() && !m.ParallelExecution.IsUnknown() {
		var peModels []parallelExecutionModel
		if d := m.ParallelExecution.ElementsAs(ctx, &peModels, false); !d.HasError() && len(peModels) > 0 {
			di["parallelExecution"] = expandParallelExecutionFramework(ctx, peModels[0])
		}
	}

	return di
}

// expandParallelExecutionFramework converts a parallelExecutionModel to the ADO API map.
func expandParallelExecutionFramework(ctx context.Context, m parallelExecutionModel) map[string]interface{} {
	peType := m.Type.ValueString()
	if peType == "" {
		peType = "none"
	}
	result := map[string]interface{}{
		"parallelExecutionType": peType,
		"continueOnError":       m.ContinueOnError.ValueBool(),
	}
	maxAgents := int(m.MaxNumberOfAgents.ValueInt64())
	if maxAgents > 0 {
		result["maxNumberOfAgents"] = maxAgents
	}
	if !m.Multipliers.IsNull() && !m.Multipliers.IsUnknown() {
		var multipliers []string
		if d := m.Multipliers.ElementsAs(ctx, &multipliers, false); !d.HasError() && len(multipliers) > 0 {
			// ADO stores multipliers as comma-joined string.
			joined := ""
			for i, mult := range multipliers {
				if i > 0 {
					joined += ","
				}
				joined += mult
			}
			result["multipliers"] = joined
		}
	}
	return result
}

// expandWorkflowTasksFramework converts []workflowTaskModel to []releaseapi.WorkflowTask.
func expandWorkflowTasksFramework(ctx context.Context, models []workflowTaskModel) ([]releaseapi.WorkflowTask, error) {
	tasks := make([]releaseapi.WorkflowTask, 0, len(models))
	for _, m := range models {
		timeout := int(m.TimeoutInMinutes.ValueInt64())
		retryCount := int(m.RetryCountOnTaskFailure.ValueInt64())
		task := releaseapi.WorkflowTask{
			Name:                    converter.String(m.DisplayName.ValueString()),
			Version:                 converter.String(m.VersionSpec.ValueString()),
			Enabled:                 converter.Bool(m.Enabled.ValueBool()),
			AlwaysRun:               converter.Bool(m.AlwaysRun.ValueBool()),
			ContinueOnError:         converter.Bool(m.ContinueOnError.ValueBool()),
			Condition:               converter.String(m.Condition.ValueString()),
			TimeoutInMinutes:        &timeout,
			RetryCountOnTaskFailure: &retryCount,
		}

		if taskIDStr := m.TaskID.ValueString(); taskIDStr != "" {
			if parsed, err := uuid.Parse(taskIDStr); err == nil {
				task.TaskId = &parsed
			}
		}

		if !m.DefinitionType.IsNull() && !m.DefinitionType.IsUnknown() && m.DefinitionType.ValueString() != "" {
			task.DefinitionType = converter.String(m.DefinitionType.ValueString())
		}

		if !m.Inputs.IsNull() && !m.Inputs.IsUnknown() {
			var inputMap map[string]string
			if d := m.Inputs.ElementsAs(ctx, &inputMap, false); !d.HasError() && len(inputMap) > 0 {
				task.Inputs = &inputMap
			}
		}
		if err := releaseDefinitionApplyTaskExtras(ctx, &task, m.RefName, m.Environment, m.OverrideInputs); err != nil {
			return nil, err
		}

		tasks = append(tasks, task)
	}
	return tasks, nil
}

// expandGateTasksFramework converts []gateTaskModel to []releaseapi.WorkflowTask for a gate.
func expandGateTasksFramework(ctx context.Context, models []gateTaskModel) ([]releaseapi.WorkflowTask, error) {
	tasks := make([]releaseapi.WorkflowTask, 0, len(models))
	for _, m := range models {
		timeout := int(m.TimeoutInMinutes.ValueInt64())
		retryCount := int(m.RetryCountOnTaskFailure.ValueInt64())
		task := releaseapi.WorkflowTask{
			Name:                    converter.String(m.DisplayName.ValueString()),
			Version:                 converter.String(m.VersionSpec.ValueString()),
			Enabled:                 converter.Bool(m.Enabled.ValueBool()),
			AlwaysRun:               converter.Bool(m.AlwaysRun.ValueBool()),
			ContinueOnError:         converter.Bool(m.ContinueOnError.ValueBool()),
			Condition:               converter.String(m.Condition.ValueString()),
			TimeoutInMinutes:        &timeout,
			RetryCountOnTaskFailure: &retryCount,
		}
		if taskIDStr := m.TaskID.ValueString(); taskIDStr != "" {
			if parsed, err := uuid.Parse(taskIDStr); err == nil {
				task.TaskId = &parsed
			}
		}
		if !m.DefinitionType.IsNull() && !m.DefinitionType.IsUnknown() && m.DefinitionType.ValueString() != "" {
			task.DefinitionType = converter.String(m.DefinitionType.ValueString())
		}
		if !m.Inputs.IsNull() && !m.Inputs.IsUnknown() {
			var inputMap map[string]string
			if d := m.Inputs.ElementsAs(ctx, &inputMap, false); !d.HasError() && len(inputMap) > 0 {
				task.Inputs = &inputMap
			}
		}
		if err := releaseDefinitionApplyTaskExtras(ctx, &task, m.RefName, m.Environment, m.OverrideInputs); err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}
	return tasks, nil
}
