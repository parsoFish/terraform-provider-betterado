//go:build all || data_resource_usage

package taskagent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func resourceUsageDataSourceFixture(fake *taskagent23FakeUsageClient) *ResourceUsageDataSource {
	return &ResourceUsageDataSource{client: &client.AggregatedClient{TaskAgentUsageClient: fake, Ctx: context.Background()}}
}

func resourceUsageConfig() resourceUsageDataModel {
	return resourceUsageDataModel{
		ID: types.StringNull(), ParallelismTag: types.StringNull(), PoolIsHosted: types.BoolNull(), IncludeRunningRequests: types.BoolNull(),
		UsedCount: types.Int64Null(), UsedMinutes: types.Int64Null(),
	}
}

func TestUnitResourceUsageDataSource_Read_WithoutALimitTheLimitIsNull(t *testing.T) {
	fake := &taskagent23FakeUsageClient{usage: &taskagent.ResourceUsage{UsedCount: converter.Int(0)}}

	resp := taskagent23ReadDataSource(t, resourceUsageDataSourceFixture(fake), resourceUsageConfig())
	var got resourceUsageDataModel
	taskagent23State(t, resp, &got)

	assert.Equal(t, "resource-usage", got.ID.ValueString())
	assert.Equal(t, int64(0), got.UsedCount.ValueInt64())
	assert.True(t, got.UsedMinutes.IsNull())
	assert.Nil(t, got.ResourceLimit)
	assert.NotNil(t, got.RunningRequests)
	assert.Empty(t, got.RunningRequests)
	assert.Nil(t, fake.usageArgs.ParallelismTag)
	assert.Nil(t, fake.usageArgs.PoolIsHosted)
}

func TestUnitResourceUsageDataSource_Read_PassesTheArgumentsAndFlattensTheLimit(t *testing.T) {
	host := uuid.New()
	limitsData := map[string]string{"FreeCount": "1", "PurchasedCount": "0"}
	fake := &taskagent23FakeUsageClient{usage: &taskagent.ResourceUsage{
		UsedCount: converter.Int(2), UsedMinutes: converter.Int(30),
		ResourceLimit: &taskagent.ResourceLimit{
			HostId: &host, ParallelismTag: converter.String("Private"), IsHosted: converter.Bool(false), IsPremium: converter.Bool(false),
			TotalCount: converter.Int(1), TotalMinutes: converter.Int(100), FailedToReachAllProviders: converter.Bool(false),
			ResourceLimitsData: &limitsData,
		},
	}}
	cfg := resourceUsageConfig()
	cfg.ParallelismTag = types.StringValue("Private")
	cfg.PoolIsHosted = types.BoolValue(false)
	cfg.IncludeRunningRequests = types.BoolValue(true)

	resp := taskagent23ReadDataSource(t, resourceUsageDataSourceFixture(fake), cfg)
	var got resourceUsageDataModel
	taskagent23State(t, resp, &got)

	require.NotNil(t, fake.usageArgs.ParallelismTag)
	assert.Equal(t, "Private", *fake.usageArgs.ParallelismTag)
	require.NotNil(t, fake.usageArgs.PoolIsHosted)
	assert.False(t, *fake.usageArgs.PoolIsHosted)
	require.NotNil(t, fake.usageArgs.IncludeRunningRequests)
	assert.True(t, *fake.usageArgs.IncludeRunningRequests)

	assert.Equal(t, "resource-usage/Private/hosted=false", got.ID.ValueString())
	assert.Equal(t, int64(2), got.UsedCount.ValueInt64())
	assert.Equal(t, int64(30), got.UsedMinutes.ValueInt64())
	require.NotNil(t, got.ResourceLimit)
	assert.Equal(t, host.String(), got.ResourceLimit.HostID.ValueString())
	assert.Equal(t, "Private", got.ResourceLimit.ParallelismTag.ValueString())
	assert.Equal(t, int64(1), got.ResourceLimit.TotalCount.ValueInt64())
	assert.Equal(t, int64(100), got.ResourceLimit.TotalMinutes.ValueInt64())
	asMap := map[string]string{}
	require.False(t, got.ResourceLimit.ResourceLimitsData.ElementsAs(context.Background(), &asMap, false).HasError())
	assert.Equal(t, limitsData, asMap)
}

func TestUnitResourceUsageDataSource_Read_FlattensTheRunningRequestsOrderedByRequestID(t *testing.T) {
	jobID, planID, scope := uuid.New(), uuid.New(), uuid.New()
	queued := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	result := taskagent.TaskResultValues.Succeeded
	fake := &taskagent23FakeUsageClient{usage: &taskagent.ResourceUsage{
		UsedCount: converter.Int(2),
		RunningRequests: &[]taskagent.TaskAgentJobRequest{
			{RequestId: converter.UInt64(20)},
			{
				RequestId: converter.UInt64(10), JobId: &jobID, JobName: converter.String("build"), PlanId: &planID, PlanType: converter.String("Build"),
				ScopeId: &scope, PoolId: converter.Int(4), QueueId: converter.Int(5), Priority: converter.Int(1),
				Definition:    &taskagent.TaskOrchestrationOwner{Id: converter.Int(77), Name: converter.String("ci")},
				Owner:         &taskagent.TaskOrchestrationOwner{Id: converter.Int(88), Name: converter.String("run 88")},
				ReservedAgent: &taskagent.TaskAgentReference{Id: converter.Int(9), Name: converter.String("agent-9")},
				QueueTime:     &azuredevops.Time{Time: queued}, Result: &result, UserDelayed: converter.Bool(false),
			},
		},
	}}

	resp := taskagent23ReadDataSource(t, resourceUsageDataSourceFixture(fake), resourceUsageConfig())
	var got resourceUsageDataModel
	taskagent23State(t, resp, &got)

	require.Len(t, got.RunningRequests, 2)
	first, second := got.RunningRequests[0], got.RunningRequests[1]
	assert.Equal(t, int64(10), first.RequestID.ValueInt64())
	assert.Equal(t, jobID.String(), first.JobID.ValueString())
	assert.Equal(t, "build", first.JobName.ValueString())
	assert.Equal(t, planID.String(), first.PlanID.ValueString())
	assert.Equal(t, scope.String(), first.ScopeID.ValueString())
	assert.Equal(t, int64(4), first.PoolID.ValueInt64())
	assert.Equal(t, int64(77), first.DefinitionID.ValueInt64())
	assert.Equal(t, "ci", first.DefinitionName.ValueString())
	assert.Equal(t, int64(88), first.OwnerID.ValueInt64())
	assert.Equal(t, "agent-9", first.ReservedAgentName.ValueString())
	assert.Equal(t, "2026-12-04T08:00:00Z", first.QueueTime.ValueString())
	assert.Equal(t, "succeeded", first.Result.ValueString())
	assert.True(t, first.FinishTime.IsNull())
	assert.Equal(t, int64(20), second.RequestID.ValueInt64())
	assert.True(t, second.DefinitionID.IsNull(), "a nested object the service omits leaves its fields null")
}

func TestUnitResourceUsageDataSource_Read_ReturnsTheApiError(t *testing.T) {
	fake := &taskagent23FakeUsageClient{err: errors.New("preview version required")}
	resp := taskagent23ReadDataSource(t, resourceUsageDataSourceFixture(fake), resourceUsageConfig())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "preview version required")
}
