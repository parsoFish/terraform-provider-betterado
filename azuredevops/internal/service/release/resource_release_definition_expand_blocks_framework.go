package release

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func expandConditionsFramework(ctx context.Context, list types.List) ([]releaseapi.Condition, error) {
	var condModels []conditionModel
	if d := list.ElementsAs(ctx, &condModels, false); d.HasError() {
		return nil, fmt.Errorf("decoding conditions: %s", d)
	}
	conditions := make([]releaseapi.Condition, 0, len(condModels))
	for _, c := range condModels {
		ct := releaseapi.ConditionType(c.ConditionType.ValueString())
		conditions = append(conditions, releaseapi.Condition{
			ConditionType: &ct,
			Name:          converter.String(c.Name.ValueString()),
			Value:         converter.String(c.Value.ValueString()),
		})
	}
	return conditions, nil
}

func expandEnvironmentOptionsFramework(ctx context.Context, list types.List) (*releaseapi.EnvironmentOptions, error) {
	var models []environmentOptionsModel
	if d := list.ElementsAs(ctx, &models, false); d.HasError() {
		return nil, fmt.Errorf("decoding environment_options: %s", d)
	}
	if len(models) == 0 {
		return nil, nil
	}
	m := models[0]
	//nolint:staticcheck // deprecated ADO fields preserved, as in provider 2.0.2
	opts := &releaseapi.EnvironmentOptions{
		EmailNotificationType:        converter.String(m.EmailNotificationType.ValueString()),
		SkipArtifactsDownload:        converter.Bool(m.SkipArtifactsDownload.ValueBool()),
		EnableAccessToken:            converter.Bool(m.EnableAccessToken.ValueBool()),
		PublishDeploymentStatus:      converter.Bool(m.PublishDeploymentStatus.ValueBool()),
		BadgeEnabled:                 converter.Bool(m.BadgeEnabled.ValueBool()),
		AutoLinkWorkItems:            converter.Bool(m.AutoLinkWorkItems.ValueBool()),
		PullRequestDeploymentEnabled: converter.Bool(m.PullRequestDeploymentEnabled.ValueBool()),
	}
	if !m.TimeoutInMinutes.IsNull() && !m.TimeoutInMinutes.IsUnknown() {
		v := int(m.TimeoutInMinutes.ValueInt64())
		opts.TimeoutInMinutes = &v //nolint:staticcheck
	}
	// API rejects empty string EmailRecipients; omit blank so ADO uses its default.
	if !m.EmailRecipients.IsNull() && !m.EmailRecipients.IsUnknown() && m.EmailRecipients.ValueString() != "" {
		opts.EmailRecipients = converter.String(m.EmailRecipients.ValueString()) //nolint:staticcheck
	}
	return opts, nil
}

func expandRetentionPolicyFramework(ctx context.Context, list types.List) (*releaseapi.EnvironmentRetentionPolicy, error) {
	var models []retentionPolicyModel
	if d := list.ElementsAs(ctx, &models, false); d.HasError() {
		return nil, fmt.Errorf("decoding retention_policy: %s", d)
	}
	if len(models) == 0 {
		return nil, nil
	}
	m := models[0]
	dtk := int(m.DaysToKeep.ValueInt64())
	rtk := int(m.ReleasesToKeep.ValueInt64())
	return &releaseapi.EnvironmentRetentionPolicy{
		DaysToKeep:     &dtk,
		ReleasesToKeep: &rtk,
		RetainBuild:    converter.Bool(m.RetainBuild.ValueBool()),
	}, nil
}

func expandApprovalsFramework(ctx context.Context, list types.List) (*releaseapi.ReleaseDefinitionApprovals, error) {
	var models []approvalModel
	if d := list.ElementsAs(ctx, &models, false); d.HasError() {
		return nil, fmt.Errorf("decoding approvals: %s", d)
	}
	if len(models) == 0 {
		return nil, nil
	}
	m := models[0]
	approvals := &releaseapi.ReleaseDefinitionApprovals{}

	// Approvers
	if !m.Approver.IsNull() && !m.Approver.IsUnknown() {
		var approverModels []approverModel
		if d := m.Approver.ElementsAs(ctx, &approverModels, false); d.HasError() {
			return nil, fmt.Errorf("decoding approvers: %s", d)
		}
		steps := make([]releaseapi.ReleaseDefinitionApprovalStep, 0, len(approverModels))
		for _, a := range approverModels {
			rank := int(a.Rank.ValueInt64())
			step := releaseapi.ReleaseDefinitionApprovalStep{
				IsAutomated:      converter.Bool(a.IsAutomated.ValueBool()),
				IsNotificationOn: converter.Bool(a.IsNotificationOn.ValueBool()),
				Rank:             &rank,
			}
			if !a.ID.IsNull() && !a.ID.IsUnknown() && a.ID.ValueString() != "" {
				id := a.ID.ValueString()
				step.Approver = &webapi.IdentityRef{Id: &id}
			}
			steps = append(steps, step)
		}
		approvals.Approvals = &steps
	}

	// ApprovalOptions
	if !m.ApprovalOptions.IsNull() && !m.ApprovalOptions.IsUnknown() {
		var optModels []approvalOptionsModel
		if d := m.ApprovalOptions.ElementsAs(ctx, &optModels, false); d.HasError() {
			return nil, fmt.Errorf("decoding approval_options: %s", d)
		}
		if len(optModels) > 0 {
			o := optModels[0]
			reqCount := int(o.RequiredApproverCount.ValueInt64())
			timeoutMin := int(o.TimeoutInMinutes.ValueInt64())
			execOrder := releaseapi.ApprovalExecutionOrder(o.ExecutionOrder.ValueString())
			approvals.ApprovalOptions = &releaseapi.ApprovalOptions{
				RequiredApproverCount:       &reqCount,
				ReleaseCreatorCanBeApprover: converter.Bool(o.ReleaseCreatorCanBeApprover.ValueBool()),
				EnforceIdentityRevalidation: converter.Bool(o.EnforceIdentityRevalidation.ValueBool()),
				TimeoutInMinutes:            &timeoutMin,
				ExecutionOrder:              &execOrder,
				AutoTriggeredAndPreviousEnvironmentApprovedCanBeSkipped: converter.Bool(o.AutoTriggeredAndPreviousEnvironmentApprovedCanBeSkipped.ValueBool()),
			}
		}
	}

	return approvals, nil
}

func expandDeploymentGatesFramework(ctx context.Context, list types.List) (*releaseapi.ReleaseDefinitionGatesStep, error) {
	var models []deploymentGatesModel
	if d := list.ElementsAs(ctx, &models, false); d.HasError() {
		return nil, fmt.Errorf("decoding deployment gates: %s", d)
	}
	if len(models) == 0 {
		return nil, nil
	}
	m := models[0]
	step := &releaseapi.ReleaseDefinitionGatesStep{}

	if !m.GatesOptions.IsNull() && !m.GatesOptions.IsUnknown() {
		var optModels []gatesOptionsModel
		if d := m.GatesOptions.ElementsAs(ctx, &optModels, false); d.HasError() {
			return nil, fmt.Errorf("decoding gates_options: %s", d)
		}
		if len(optModels) > 0 {
			o := optModels[0]
			timeout := int(o.Timeout.ValueInt64())
			sampling := int(o.SamplingInterval.ValueInt64())
			stabilization := int(o.StabilizationTime.ValueInt64())
			minSuccess := int(o.MinimumSuccessDuration.ValueInt64())
			step.GatesOptions = &releaseapi.ReleaseDefinitionGatesOptions{
				IsEnabled:              converter.Bool(o.IsEnabled.ValueBool()),
				Timeout:                &timeout,
				SamplingInterval:       &sampling,
				StabilizationTime:      &stabilization,
				MinimumSuccessDuration: &minSuccess,
			}
		}
	}

	// Gates
	if !m.Gate.IsNull() && !m.Gate.IsUnknown() {
		var gateModels []gateModel
		if d := m.Gate.ElementsAs(ctx, &gateModels, false); d.HasError() {
			return nil, fmt.Errorf("decoding gate: %s", d)
		}
		gates := make([]releaseapi.ReleaseDefinitionGate, 0, len(gateModels))
		for _, g := range gateModels {
			gate := releaseapi.ReleaseDefinitionGate{}
			if !g.Task.IsNull() && !g.Task.IsUnknown() {
				var taskModels []gateTaskModel
				if d := g.Task.ElementsAs(ctx, &taskModels, false); !d.HasError() && len(taskModels) > 0 {
					wfTasks, err := expandWorkflowTasksFramework(ctx, taskModels)
					if err != nil {
						return nil, fmt.Errorf("gate task: %w", err)
					}
					gate.Tasks = &wfTasks
				}
			}
			gates = append(gates, gate)
		}
		step.Gates = &gates
	} else {
		step.Gates = &[]releaseapi.ReleaseDefinitionGate{}
	}

	return step, nil
}
