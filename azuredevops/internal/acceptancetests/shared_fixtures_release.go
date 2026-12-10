package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// gatesStep builds a deployment-gates step (a "Query Work Items" gate) with
// non-default gate options. Used for both pre- and post-deployment gates.
func gatesStep(queryID string) *releaseapi.ReleaseDefinitionGatesStep {
	queryTaskID := uuid.MustParse("f1e4b0e6-017e-4819-8a48-ef19ae96e289") // built-in "Query Work Items" gate
	return &releaseapi.ReleaseDefinitionGatesStep{
		GatesOptions: &releaseapi.ReleaseDefinitionGatesOptions{
			IsEnabled:              converter.Bool(true),
			Timeout:                converter.Int(60),
			SamplingInterval:       converter.Int(5),
			StabilizationTime:      converter.Int(0),
			MinimumSuccessDuration: converter.Int(0),
		},
		Gates: &[]releaseapi.ReleaseDefinitionGate{
			{
				Tasks: &[]releaseapi.WorkflowTask{
					{
						Name:           converter.String("Query Work Items"),
						TaskId:         &queryTaskID,
						Version:        converter.String("0.*"),
						Enabled:        converter.Bool(true),
						DefinitionType: converter.String("task"),
						Inputs:         &map[string]string{"queryId": queryID},
					},
				},
			},
		},
	}
}

// ── canonical release-definition building blocks ─────────────────────────────
//
// Each helper sets DELIBERATELY NON-DEFAULT values so a read-back can prove the
// option was actually configured. Where ADO requires an approval to satisfy
// VS402877, we use a REAL manual approver (a genuine identity, IsAutomated=false)
// — not the zero-UUID automated placeholder — so the definition demonstrates a
// real approval gate.

// realManualApproval builds an approval step with a real approver identity
// (IsAutomated=false → a genuine manual gate) plus the supplied approval options.
func realManualApproval(approverID string, rank int, opts *releaseapi.ApprovalOptions) *releaseapi.ReleaseDefinitionApprovals {
	return &releaseapi.ReleaseDefinitionApprovals{
		Approvals: &[]releaseapi.ReleaseDefinitionApprovalStep{
			{
				Approver:    &webapi.IdentityRef{Id: converter.String(approverID)},
				IsAutomated: converter.Bool(false),
				Rank:        converter.Int(rank),
			},
		},
		ApprovalOptions: opts,
	}
}

func approvalOptions(order string, timeoutMin int, requiredCount int, creatorCanApprove, enforceRevalidation bool) *releaseapi.ApprovalOptions {
	eo := releaseapi.ApprovalExecutionOrder(order)
	return &releaseapi.ApprovalOptions{
		ExecutionOrder:              &eo,
		TimeoutInMinutes:            converter.Int(timeoutMin),
		RequiredApproverCount:       converter.Int(requiredCount),
		ReleaseCreatorCanBeApprover: converter.Bool(creatorCanApprove),
		EnforceIdentityRevalidation: converter.Bool(enforceRevalidation),
		AutoTriggeredAndPreviousEnvironmentApprovedCanBeSkipped: converter.Bool(false),
	}
}

func retention(days, releases int, retainBuild bool) *releaseapi.EnvironmentRetentionPolicy {
	return &releaseapi.EnvironmentRetentionPolicy{
		DaysToKeep:     converter.Int(days),
		ReleasesToKeep: converter.Int(releases),
		RetainBuild:    converter.Bool(retainBuild),
	}
}

func environmentOptions(emailType string, badge, autoLink, publishStatus bool) *releaseapi.EnvironmentOptions {
	return &releaseapi.EnvironmentOptions{
		EmailNotificationType:        converter.String(emailType),
		SkipArtifactsDownload:        converter.Bool(false),
		TimeoutInMinutes:             converter.Int(0),
		EnableAccessToken:            converter.Bool(true),
		PublishDeploymentStatus:      converter.Bool(publishStatus),
		BadgeEnabled:                 converter.Bool(badge),
		AutoLinkWorkItems:            converter.Bool(autoLink),
		PullRequestDeploymentEnabled: converter.Bool(false),
	}
}

func executionPolicy(concurrency, queueDepth int) *releaseapi.EnvironmentExecutionPolicy {
	return &releaseapi.EnvironmentExecutionPolicy{
		ConcurrencyCount: converter.Int(concurrency),
		QueueDepthCount:  converter.Int(queueDepth),
	}
}

func stageCondition(name, conditionType, value string) releaseapi.Condition {
	ct := releaseapi.ConditionType(conditionType)
	return releaseapi.Condition{
		Name:          converter.String(name),
		ConditionType: &ct,
		Value:         converter.String(value),
	}
}

func releaseVariable(value string, isSecret, allowOverride bool) releaseapi.ConfigurationVariableValue {
	return releaseapi.ConfigurationVariableValue{
		Value:         converter.String(value),
		IsSecret:      converter.Bool(isSecret),
		AllowOverride: converter.Bool(allowOverride),
	}
}

// agentPhase builds an agentBasedDeployment phase exercising the rich
// deployment_input surface: a real agent POOL/queue, an agent specification (only
// meaningful on the Microsoft-hosted pool the queue points at), demands, timeouts,
// the skip/enable flags, multiConfiguration parallel execution, AND a real
// workflow task (Command Line) so the job is not empty.
func agentPhase(queueID int) map[string]interface{} {
	cmdLineTaskID := uuid.MustParse("d9bafed4-0b18-4f58-968d-86655b4d2ce9") // built-in "Command Line" (CmdLine@2)
	return map[string]interface{}{
		"name":      "Agent job",
		"rank":      1,
		"phaseType": "agentBasedDeployment",
		"deploymentInput": map[string]interface{}{
			"queueId":                   queueID,
			"timeoutInMinutes":          60,
			"jobCancelTimeoutInMinutes": 5,
			"condition":                 "succeeded()",
			"skipArtifactsDownload":     true,
			"enableAccessToken":         true,
			"demands":                   []string{"Agent.Version -gtVersion 2.0"},
			"agentSpecification":        map[string]interface{}{"identifier": "ubuntu-22.04"},
			"parallelExecution": map[string]interface{}{
				"parallelExecutionType": "multiConfiguration",
				"maxNumberOfAgents":     2,
				"multipliers":           "Configuration",
				"continueOnError":       false,
			},
		},
		"workflowTasks": []releaseapi.WorkflowTask{
			{
				Name:            converter.String("Command Line"),
				TaskId:          &cmdLineTaskID,
				Version:         converter.String("2.*"),
				Enabled:         converter.Bool(true),
				AlwaysRun:       converter.Bool(false),
				ContinueOnError: converter.Bool(false),
				Condition:       converter.String("succeeded()"),
				DefinitionType:  converter.String("task"),
				Inputs:          &map[string]string{"script": `echo "Hello from the canonical fixture"`},
			},
		},
	}
}

// agentlessPhase builds a runOnServer (agentless) phase carrying a server-side
// Delay workflow task — showcasing a different kind of job. queueId is omitted
// (agentless jobs have no agent queue).
func agentlessPhase() map[string]interface{} {
	delayTaskID := uuid.MustParse("28782b92-5e8e-4458-9751-a71cd1492bae") // built-in "Delay" task
	return map[string]interface{}{
		"name":      "Agentless job",
		"rank":      1,
		"phaseType": "runOnServer",
		"deploymentInput": map[string]interface{}{
			"timeoutInMinutes":          0,
			"jobCancelTimeoutInMinutes": 1,
			"condition":                 "succeeded()",
		},
		"workflowTasks": []releaseapi.WorkflowTask{
			{
				Name:            converter.String("Delay"),
				TaskId:          &delayTaskID,
				Version:         converter.String("1.*"),
				Enabled:         converter.Bool(true),
				AlwaysRun:       converter.Bool(false),
				ContinueOnError: converter.Bool(false),
				Condition:       converter.String("succeeded()"),
				DefinitionType:  converter.String("task"),
				Inputs:          &map[string]string{"delayForMinutes": "1"},
			},
		},
	}
}

// createFixtureReleaseDefinition builds a MINIMAL-resource, MAXIMAL-option canonical
// release definition: three stages chained by environmentState conditions (Dev →
// QA → Prod), exercising agent + agentless jobs, parallel execution, demands, real
// manual approvals with varied approval options, per-stage non-default retention,
// environment options, execution policy, definition + environment variables, a
// linked variable group, an artifact, and CD + scheduled triggers.
func createFixtureReleaseDefinition(t *testing.T, clients *client.AggregatedClient, projectID string, buildDefID, vgID, vg2ID int, approverID, queryID, name string) *releaseapi.ReleaseDefinition {
	t.Helper()

	defName := name + "-release"
	buildDefIDStr := fmt.Sprintf("%d", buildDefID)

	// Resolve the hosted agent queue once — used as the agent job pool on Dev/Prod.
	queueID := resolveAgentQueueID(t, clients, projectID)

	// ── Stage 1: Dev — agent job (pool + spec + task, parallel multiConfig), event-triggered, rich env ──
	devVars := map[string]releaseapi.ConfigurationVariableValue{
		"STAGE_PLAIN":  releaseVariable("dev-value", false, true),
		"STAGE_SECRET": releaseVariable("s3cr3t", true, false),
	}
	devPhases := []interface{}{agentPhase(queueID)}
	devConds := []releaseapi.Condition{stageCondition("ReleaseStarted", "event", "")}
	// NOTE: the variable group is linked at the DEFINITION level (below). ADO forbids
	// linking the same group at both pipeline and stage scope, so the stage-level
	// variable_groups option would need a SECOND variable group to showcase — left as
	// a minimal-resource trade-off (def-level link already proves the capability).
	dev := releaseapi.ReleaseDefinitionEnvironment{
		Name:                converter.String("Dev"),
		Rank:                converter.Int(1),
		Conditions:          &devConds,
		Variables:           &devVars,
		DeployPhases:        &devPhases,
		PreDeployApprovals:  realManualApproval(approverID, 1, approvalOptions("beforeGates", fixtureApproverTimeoutMin, 1, true, false)),
		PostDeployApprovals: realManualApproval(approverID, 1, approvalOptions("afterSuccessfulGates", 720, 1, false, false)),
		RetentionPolicy:     retention(7, 2, false),
		EnvironmentOptions:  environmentOptions("Always", true, true, true),
		ExecutionPolicy:     executionPolicy(2, 1),
	}

	// ── Stage 2: QA — agentless job, depends on Dev succeeding; pre-deploy GATE +
	//    a stage-scoped (env-level) variable group ──
	qaPhases := []interface{}{agentlessPhase()}
	qaConds := []releaseapi.Condition{stageCondition("Dev", "environmentState", "4")} // 4 = succeeded
	qaVGs := []int{vg2ID}
	qa := releaseapi.ReleaseDefinitionEnvironment{
		Name:                converter.String("QA"),
		Rank:                converter.Int(2),
		Conditions:          &qaConds,
		VariableGroups:      &qaVGs,
		DeployPhases:        &qaPhases,
		PreDeployApprovals:  realManualApproval(approverID, 1, approvalOptions("afterGatesAlways", 60, 1, false, true)),
		PostDeployApprovals: realManualApproval(approverID, 1, nil),
		PreDeploymentGates:  gatesStep(queryID),
		RetentionPolicy:     retention(14, 5, true),
		EnvironmentOptions:  environmentOptions("OnlyOnFailure", false, false, true),
		ExecutionPolicy:     executionPolicy(1, 0),
	}

	// ── Stage 3: Prod — agent job, depends on QA succeeding ──
	prodPhases := []interface{}{agentPhase(queueID)}
	prodConds := []releaseapi.Condition{stageCondition("QA", "environmentState", "4")}
	prod := releaseapi.ReleaseDefinitionEnvironment{
		Name:                converter.String("Prod"),
		Rank:                converter.Int(3),
		Conditions:          &prodConds,
		DeployPhases:        &prodPhases,
		PreDeployApprovals:  realManualApproval(approverID, 1, approvalOptions("beforeGates", 2880, 1, false, true)),
		PostDeployApprovals: realManualApproval(approverID, 1, nil),
		PostDeploymentGates: gatesStep(queryID),
		RetentionPolicy:     retention(90, 10, true),
		EnvironmentOptions:  environmentOptions("Never", false, true, false),
		ExecutionPolicy:     executionPolicy(1, 1),
	}

	envs := []releaseapi.ReleaseDefinitionEnvironment{dev, qa, prod}

	// Definition-level variables + linked variable group.
	defVars := map[string]releaseapi.ConfigurationVariableValue{
		"GLOBAL_PLAIN":  releaseVariable("global-value", false, true),
		"GLOBAL_SECRET": releaseVariable("global-s3cr3t", true, false),
	}
	defVGs := []int{vgID}

	// Build artifact ties the release definition to the build definition.
	artifact := releaseapi.Artifact{
		Alias:     converter.String("_build"),
		Type:      converter.String("Build"),
		IsPrimary: converter.Bool(true),
		DefinitionReference: &map[string]releaseapi.ArtifactSourceReference{
			"definition": {Id: converter.String(buildDefIDStr)},
			"project":    {Id: converter.String(projectID)},
		},
	}

	// CD artifact trigger (on new build of _build, main branch) + a scheduled trigger.
	triggers := []interface{}{
		map[string]interface{}{
			"triggerType":   "artifactSource",
			"artifactAlias": "_build",
			"triggerConditions": []map[string]interface{}{
				{"sourceBranch": "refs/heads/main"},
			},
		},
		map[string]interface{}{
			"triggerType": "schedule",
			"schedule": map[string]interface{}{
				"scheduleOnlyWithChanges": true,
				"startHours":              2,
				"startMinutes":            0,
				"timeZoneId":              "UTC",
				"daysToRelease":           62, // Mon-Fri bitmask
			},
		},
	}

	// Tags — set them to exercise the option. NOTE: ADO's release *definitions*
	// endpoint is known not to persist tags (they round-trip empty); the read-back
	// in the smoke test logs whether they survived rather than failing.
	tags := []string{"fixture", "canonical-release"}

	relDef := &releaseapi.ReleaseDefinition{
		Name:              converter.String(defName),
		Path:              converter.String(`\fixtures`), // non-default path
		Description:       converter.String("Canonical exhaustive fixture: 3 chained stages, agent + agentless jobs, real approvals, non-default options."),
		ReleaseNameFormat: converter.String("Release-$(rev:r)"),
		Variables:         &defVars,
		VariableGroups:    &defVGs,
		Environments:      &envs,
		Artifacts:         &[]releaseapi.Artifact{artifact},
		Triggers:          &triggers,
		Tags:              &tags,
	}

	created, err := clients.ReleaseClient.CreateReleaseDefinition(context.Background(), releaseapi.CreateReleaseDefinitionArgs{
		ReleaseDefinition: relDef,
		Project:           &projectID,
	})
	if err != nil {
		t.Fatalf("SharedReleaseFixture: CreateReleaseDefinition: %v", err)
	}
	return created
}
