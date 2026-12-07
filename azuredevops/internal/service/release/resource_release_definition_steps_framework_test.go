//go:build all || resource_release_definition

package release

import (
	"context"
	"testing"

	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestReleaseDefinitionSteps_schema: the notification flag is written, the step ids and the generated flag are only read.
func TestReleaseDefinitionSteps_schema(t *testing.T) {
	for _, stage := range []string{"pre_deploy_approval", "post_deploy_approval"} {
		flag := releaseDefinitionStageParitySchemaAttribute(t, "stages", stage, "approver", "is_notification_on")
		assert.True(t, flag.IsOptional(), stage)
		assert.True(t, flag.IsComputed(), stage)
		stepID := releaseDefinitionStageParitySchemaAttribute(t, "stages", stage, "approver", "step_id")
		assert.True(t, stepID.IsComputed(), stage)
		assert.False(t, stepID.IsOptional(), stage)
		assert.False(t, stepID.IsRequired(), stage)
	}
	for _, stage := range []string{"pre_deployment_gates", "post_deployment_gates"} {
		id := releaseDefinitionStageParitySchemaAttribute(t, "stages", stage, "id")
		assert.True(t, id.IsComputed(), stage)
		assert.False(t, id.IsOptional(), stage)
		generated := releaseDefinitionStageParitySchemaAttribute(t, "stages", stage, "gate", "is_generated")
		assert.True(t, generated.IsComputed(), stage)
		assert.False(t, generated.IsOptional(), stage)
	}
}

// TestReleaseDefinitionSteps_approvalStepRoundTrip: the notification flag and the step id are read from the service and
// the flag, never the step id, is written back.
func TestReleaseDefinitionSteps_approvalStepRoundTrip(t *testing.T) {
	ctx := context.Background()
	flat, diags := flattenApprovalsFramework(&releaseapi.ReleaseDefinitionApprovals{
		Approvals: &[]releaseapi.ReleaseDefinitionApprovalStep{
			{
				Id: converter.Int(61), Rank: converter.Int(1), IsAutomated: converter.Bool(false), IsNotificationOn: converter.Bool(true),
				Approver: &webapi.IdentityRef{Id: converter.String("2f4a1c9e-1d1c-4b53-9d4a-0a5b8f4f1a11")},
			},
			{Rank: converter.Int(2), IsAutomated: converter.Bool(true)},
		},
	})
	require.False(t, diags.HasError(), "%s", diags)
	var approvals []approvalModel
	require.False(t, flat.ElementsAs(ctx, &approvals, false).HasError())
	var approvers []approverModel
	require.False(t, approvals[0].Approver.ElementsAs(ctx, &approvers, false).HasError())
	require.Len(t, approvers, 2)
	assert.True(t, approvers[0].IsNotificationOn.ValueBool())
	assert.Equal(t, int64(61), approvers[0].StepID.ValueInt64())
	assert.False(t, approvers[1].IsNotificationOn.ValueBool(), "a step the service sends no flag for reads false")
	assert.True(t, approvers[1].StepID.IsNull())

	expanded, err := expandApprovalsFramework(ctx, flat)
	require.NoError(t, err)
	require.Len(t, *expanded.Approvals, 2)
	first := (*expanded.Approvals)[0]
	require.NotNil(t, first.IsNotificationOn)
	assert.True(t, *first.IsNotificationOn)
	assert.Nil(t, first.Id, "the step id is the service's to assign")
	assert.False(t, *(*expanded.Approvals)[1].IsNotificationOn)
}

// TestReleaseDefinitionSteps_gatesStepRoundTrip: the gates step id and the generated flag of a gate are read from the
// service and never written.
func TestReleaseDefinitionSteps_gatesStepRoundTrip(t *testing.T) {
	ctx := context.Background()
	flat, diags := flattenDeploymentGatesFramework(&releaseapi.ReleaseDefinitionGatesStep{
		Id: converter.Int(64),
		Gates: &[]releaseapi.ReleaseDefinitionGate{
			{IsGenerated: converter.Bool(true), Tasks: &[]releaseapi.WorkflowTask{{TaskId: nil, Name: converter.String("Query")}}},
			{Tasks: &[]releaseapi.WorkflowTask{}},
		},
	})
	require.False(t, diags.HasError(), "%s", diags)
	var steps []deploymentGatesModel
	require.False(t, flat.ElementsAs(ctx, &steps, false).HasError())
	require.Len(t, steps, 1)
	assert.Equal(t, int64(64), steps[0].ID.ValueInt64())
	var gates []gateModel
	require.False(t, steps[0].Gate.ElementsAs(ctx, &gates, false).HasError())
	require.Len(t, gates, 2)
	assert.True(t, gates[0].IsGenerated.ValueBool())
	assert.False(t, gates[1].IsGenerated.ValueBool(), "a gate the service sends no flag for reads false")

	expanded, err := expandDeploymentGatesFramework(ctx, flat)
	require.NoError(t, err)
	assert.Nil(t, expanded.Id, "the step id is the service's to assign")
	for _, gate := range *expanded.Gates {
		assert.Nil(t, gate.IsGenerated, "the generated flag is read-only")
	}

	empty, diags := flattenDeploymentGatesFramework(&releaseapi.ReleaseDefinitionGatesStep{})
	require.False(t, diags.HasError(), "%s", diags)
	require.NoError(t, func() error {
		var m []deploymentGatesModel
		if d := empty.ElementsAs(ctx, &m, false); d.HasError() {
			return assert.AnError
		}
		assert.True(t, m[0].ID.IsNull())
		return nil
	}())
}
