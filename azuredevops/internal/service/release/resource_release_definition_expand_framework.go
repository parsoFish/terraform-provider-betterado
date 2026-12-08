package release

import (
	"context"
	"fmt"
	"strconv"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	distributedtaskcommon "github.com/microsoft/azure-devops-go-api/azuredevops/v7/distributedtaskcommon"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// -------------------------------------------------------------------------
// Expand: Terraform model → API objects
// -------------------------------------------------------------------------

// expandReleaseDefinitionFramework converts the top-level model + stages into
// a releaseapi.ReleaseDefinition ready to POST/PUT.
func expandReleaseDefinitionFramework(ctx context.Context, model *releaseDefinitionModel) (*releaseapi.ReleaseDefinition, string, error) {
	projectID := model.ProjectID.ValueString()

	def := &releaseapi.ReleaseDefinition{
		Name:              converter.String(model.Name.ValueString()),
		Path:              converter.String(model.Path.ValueString()),
		Description:       converter.String(model.Description.ValueString()),
		ReleaseNameFormat: converter.String(model.ReleaseNameFormat.ValueString()),
	}

	if !model.Stages.IsNull() && !model.Stages.IsUnknown() {
		stages, err := expandStagesFramework(ctx, model.Stages)
		if err != nil {
			return nil, projectID, fmt.Errorf("expanding stages: %w", err)
		}
		def.Environments = &stages
	}

	// Definition-level variables
	if !model.Variables.IsNull() && !model.Variables.IsUnknown() {
		vars, err := expandVariablesFramework(ctx, model.Variables)
		if err != nil {
			return nil, projectID, fmt.Errorf("expanding variables: %w", err)
		}
		def.Variables = vars
	}

	// Definition-level variable_groups
	if !model.VariableGroups.IsNull() && !model.VariableGroups.IsUnknown() {
		groups, err := expandVariableGroupsFramework(ctx, model.VariableGroups)
		if err != nil {
			return nil, projectID, fmt.Errorf("expanding variable_groups: %w", err)
		}
		def.VariableGroups = &groups
	}

	// Artifacts
	if !model.Artifact.IsNull() && !model.Artifact.IsUnknown() {
		artifacts, err := expandArtifactsFramework(ctx, model.Artifact)
		if err != nil {
			return nil, projectID, fmt.Errorf("expanding artifact: %w", err)
		}
		def.Artifacts = &artifacts
	}

	// Triggers
	if !model.Triggers.IsNull() && !model.Triggers.IsUnknown() {
		triggers, err := expandTriggersFramework(ctx, model.Triggers)
		if err != nil {
			return nil, projectID, fmt.Errorf("expanding triggers: %w", err)
		}
		def.Triggers = &triggers
	}

	if err := releaseDefinitionApplyMeta(ctx, model, def); err != nil {
		return nil, projectID, err
	}

	// Definition-level tags
	if !model.Tags.IsNull() && !model.Tags.IsUnknown() {
		var tags []string
		if d := model.Tags.ElementsAs(ctx, &tags, false); d.HasError() {
			return nil, projectID, fmt.Errorf("expanding tags: %s", d)
		}
		def.Tags = &tags
	}

	return def, projectID, nil
}

// expandStagesFramework converts the stages list into []releaseapi.ReleaseDefinitionEnvironment.
func expandStagesFramework(ctx context.Context, stagesList types.List) ([]releaseapi.ReleaseDefinitionEnvironment, error) {
	var stageModels []stageModel
	if d := stagesList.ElementsAs(ctx, &stageModels, false); d.HasError() {
		return nil, fmt.Errorf("decoding stages: %s", d)
	}

	envs := make([]releaseapi.ReleaseDefinitionEnvironment, 0, len(stageModels))
	for _, s := range stageModels {
		env := releaseapi.ReleaseDefinitionEnvironment{
			Name: converter.String(s.Name.ValueString()),
		}
		if !s.Rank.IsNull() && !s.Rank.IsUnknown() {
			rank := int(s.Rank.ValueInt64())
			env.Rank = &rank
		}

		// Conditions
		if !s.Condition.IsNull() && !s.Condition.IsUnknown() {
			conditions, err := expandConditionsFramework(ctx, s.Condition)
			if err != nil {
				return nil, err
			}
			env.Conditions = &conditions
		}

		// EnvironmentOptions
		if !s.EnvironmentOptions.IsNull() && !s.EnvironmentOptions.IsUnknown() {
			opts, err := expandEnvironmentOptionsFramework(ctx, s.EnvironmentOptions)
			if err != nil {
				return nil, err
			}
			env.EnvironmentOptions = opts
		}

		// RetentionPolicy
		if !s.RetentionPolicy.IsNull() && !s.RetentionPolicy.IsUnknown() {
			rp, err := expandRetentionPolicyFramework(ctx, s.RetentionPolicy)
			if err != nil {
				return nil, err
			}
			env.RetentionPolicy = rp
		}

		// Pre/Post deploy approvals
		if !s.PreDeployApproval.IsNull() && !s.PreDeployApproval.IsUnknown() {
			approvals, err := expandApprovalsFramework(ctx, s.PreDeployApproval)
			if err != nil {
				return nil, fmt.Errorf("pre_deploy_approval: %w", err)
			}
			env.PreDeployApprovals = approvals
		}
		if !s.PostDeployApproval.IsNull() && !s.PostDeployApproval.IsUnknown() {
			approvals, err := expandApprovalsFramework(ctx, s.PostDeployApproval)
			if err != nil {
				return nil, fmt.Errorf("post_deploy_approval: %w", err)
			}
			env.PostDeployApprovals = approvals
		}

		// Pre/Post deployment gates
		if !s.PreDeploymentGates.IsNull() && !s.PreDeploymentGates.IsUnknown() {
			gates, err := expandDeploymentGatesFramework(ctx, s.PreDeploymentGates)
			if err != nil {
				return nil, fmt.Errorf("pre_deployment_gates: %w", err)
			}
			env.PreDeploymentGates = gates
		}
		if !s.PostDeploymentGates.IsNull() && !s.PostDeploymentGates.IsUnknown() {
			gates, err := expandDeploymentGatesFramework(ctx, s.PostDeploymentGates)
			if err != nil {
				return nil, fmt.Errorf("post_deployment_gates: %w", err)
			}
			env.PostDeploymentGates = gates
		}

		// Deploy phases
		if !s.DeployPhase.IsNull() && !s.DeployPhase.IsUnknown() {
			phases, err := expandDeployPhasesFramework(ctx, s.DeployPhase)
			if err != nil {
				return nil, fmt.Errorf("deploy_phase: %w", err)
			}
			env.DeployPhases = &phases
		}

		// Stage-level variables
		if !s.Variables.IsNull() && !s.Variables.IsUnknown() {
			vars, err := expandVariablesFramework(ctx, s.Variables)
			if err != nil {
				return nil, fmt.Errorf("stage variables: %w", err)
			}
			env.Variables = vars
		}

		// Stage-level variable_groups
		if !s.VariableGroups.IsNull() && !s.VariableGroups.IsUnknown() {
			groups, err := expandVariableGroupsFramework(ctx, s.VariableGroups)
			if err != nil {
				return nil, fmt.Errorf("stage variable_groups: %w", err)
			}
			env.VariableGroups = &groups
		}

		// Execution policy
		if !s.ExecutionPolicy.IsNull() && !s.ExecutionPolicy.IsUnknown() {
			var epModels []executionPolicyModel
			if d := s.ExecutionPolicy.ElementsAs(ctx, &epModels, false); !d.HasError() && len(epModels) > 0 {
				ep := epModels[0]
				cc := int(ep.ConcurrencyCount.ValueInt64())
				qd := int(ep.QueueDepthCount.ValueInt64())
				env.ExecutionPolicy = &releaseapi.EnvironmentExecutionPolicy{
					ConcurrencyCount: &cc,
					QueueDepthCount:  &qd,
				}
			}
		}

		// Environment triggers
		if !s.EnvironmentTrigger.IsNull() && !s.EnvironmentTrigger.IsUnknown() {
			var trigModels []environmentTriggerModel
			if d := s.EnvironmentTrigger.ElementsAs(ctx, &trigModels, false); !d.HasError() && len(trigModels) > 0 {
				triggers := make([]releaseapi.EnvironmentTrigger, 0, len(trigModels))
				for _, tm := range trigModels {
					t := releaseapi.EnvironmentTrigger{}
					if !tm.DefinitionEnvironmentID.IsNull() && !tm.DefinitionEnvironmentID.IsUnknown() {
						id := int(tm.DefinitionEnvironmentID.ValueInt64())
						t.DefinitionEnvironmentId = &id
					}
					if !tm.TriggerType.IsNull() && !tm.TriggerType.IsUnknown() && tm.TriggerType.ValueString() != "" {
						ttVal := releaseapi.EnvironmentTriggerType(tm.TriggerType.ValueString())
						t.TriggerType = &ttVal
					}
					if !tm.TriggerContent.IsNull() && !tm.TriggerContent.IsUnknown() && tm.TriggerContent.ValueString() != "" {
						tc := tm.TriggerContent.ValueString()
						t.TriggerContent = &tc
					}
					triggers = append(triggers, t)
				}
				env.EnvironmentTriggers = &triggers
			}
		}

		// Stage-level schedules
		if !s.Schedule.IsNull() && !s.Schedule.IsUnknown() {
			var schedModels []stageScheduleModel
			if d := s.Schedule.ElementsAs(ctx, &schedModels, false); !d.HasError() && len(schedModels) > 0 {
				scheds := make([]releaseapi.ReleaseSchedule, 0, len(schedModels))
				for _, sm := range schedModels {
					rs := releaseapi.ReleaseSchedule{}
					if !sm.DaysToRelease.IsNull() && !sm.DaysToRelease.IsUnknown() {
						sd := releaseapi.ScheduleDays(strconv.Itoa(int(sm.DaysToRelease.ValueInt64())))
						rs.DaysToRelease = &sd
					}
					if !sm.StartHours.IsNull() && !sm.StartHours.IsUnknown() {
						h := int(sm.StartHours.ValueInt64())
						rs.StartHours = &h
					}
					if !sm.StartMinutes.IsNull() && !sm.StartMinutes.IsUnknown() {
						m := int(sm.StartMinutes.ValueInt64())
						rs.StartMinutes = &m
					}
					if !sm.TimeZoneID.IsNull() && !sm.TimeZoneID.IsUnknown() && sm.TimeZoneID.ValueString() != "" {
						tz := sm.TimeZoneID.ValueString()
						rs.TimeZoneId = &tz
					}
					if !sm.JobID.IsNull() && !sm.JobID.IsUnknown() && sm.JobID.ValueString() != "" {
						if parsed, err := uuid.Parse(sm.JobID.ValueString()); err == nil {
							rs.JobId = &parsed
						}
					}
					scheds = append(scheds, rs)
				}
				env.Schedules = &scheds
			}
		}

		// Process parameters
		if !s.ProcessParameters.IsNull() && !s.ProcessParameters.IsUnknown() {
			var ppModels []processParametersModel
			if d := s.ProcessParameters.ElementsAs(ctx, &ppModels, false); !d.HasError() && len(ppModels) > 0 {
				pm := ppModels[0]
				pp := &distributedtaskcommon.ProcessParameters{}
				if !pm.Input.IsNull() && !pm.Input.IsUnknown() {
					var inputModels []processParameterInputModel
					if d2 := pm.Input.ElementsAs(ctx, &inputModels, false); !d2.HasError() && len(inputModels) > 0 {
						inputs := make([]distributedtaskcommon.TaskInputDefinitionBase, 0, len(inputModels))
						for _, im := range inputModels {
							inp := distributedtaskcommon.TaskInputDefinitionBase{}
							if !im.Name.IsNull() && !im.Name.IsUnknown() {
								inp.Name = converter.String(im.Name.ValueString())
							}
							if !im.DefaultValue.IsNull() && !im.DefaultValue.IsUnknown() {
								inp.DefaultValue = converter.String(im.DefaultValue.ValueString())
							}
							if !im.ParameterType.IsNull() && !im.ParameterType.IsUnknown() {
								inp.Type = converter.String(im.ParameterType.ValueString())
							}
							if err := releaseDefinitionExpandProcessInput(ctx, releaseDefinitionProcessInputExtraOf(im), &inp); err != nil {
								return nil, fmt.Errorf("process_parameters input %q: %w", im.Name.ValueString(), err)
							}
							inputs = append(inputs, inp)
						}
						pp.Inputs = &inputs
					}
				}
				bindings, err := releaseDefinitionExpandDataSourceBindings(ctx, pm.DataSourceBinding)
				if err != nil {
					return nil, fmt.Errorf("process_parameters: %w", err)
				}
				pp.DataSourceBindings = bindings
				sources, err := releaseDefinitionExpandSourceDefinitions(ctx, pm.SourceDefinition)
				if err != nil {
					return nil, fmt.Errorf("process_parameters: %w", err)
				}
				pp.SourceDefinitions = sources
				env.ProcessParameters = pp
			}
		}

		// Properties — wrap each value as {"$type":"System.String","$value":"..."}
		if !s.Properties.IsNull() && !s.Properties.IsUnknown() {
			var propsMap map[string]string
			if d := s.Properties.ElementsAs(ctx, &propsMap, false); !d.HasError() && len(propsMap) > 0 {
				wrapped := make(map[string]interface{}, len(propsMap))
				for k, v := range propsMap {
					wrapped[k] = map[string]interface{}{
						"$type":  "System.String",
						"$value": v,
					}
				}
				env.Properties = wrapped
			}
		}

		// Owner
		if !s.Owner.IsNull() && !s.Owner.IsUnknown() && s.Owner.ValueString() != "" {
			ownerID := s.Owner.ValueString()
			env.Owner = &webapi.IdentityRef{Id: &ownerID}
		}

		envs = append(envs, env)
	}
	return envs, nil
}
