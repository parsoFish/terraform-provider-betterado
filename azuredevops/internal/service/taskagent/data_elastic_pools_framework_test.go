//go:build all || data_elastic_pools

package taskagent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/elastic"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func elasticPoolsDataSourceFixture(t *testing.T) (*ElasticPoolsDataSource, *azdosdkmocks.MockElasticClient) {
	t.Helper()
	m := azdosdkmocks.NewMockElasticClient(gomock.NewController(t))
	return &ElasticPoolsDataSource{client: &client.AggregatedClient{ElasticClient: m, Ctx: context.Background()}}, m
}

func TestUnitElasticPoolsDataSource_Read_FlattensEveryPoolOrderedByPoolID(t *testing.T) {
	d, m := elasticPoolsDataSourceFixture(t)
	endpoint, scope := uuid.New(), uuid.New()
	offline := time.Date(2026, 12, 4, 1, 2, 3, 0, time.UTC)
	state, osType, orchestration := elastic.ElasticPoolStateValues.Offline, elastic.OperatingSystemTypeValues.Linux, elastic.OrchestrationTypeValues.Uniform
	m.EXPECT().GetElasticPools(gomock.Any(), elastic.GetElasticPoolsArgs{}).Return(&[]elastic.ElasticPool{
		{PoolId: converter.Int(9)},
		{
			PoolId: converter.Int(3), AzureId: converter.String("/subscriptions/s/vmss"), ServiceEndpointId: &endpoint,
			ServiceEndpointScope: &scope, DesiredIdle: converter.Int(2), DesiredSize: converter.Int(4), MaxCapacity: converter.Int(10),
			MaxSavedNodeCount: converter.Int(1), OrchestrationType: &orchestration, OsType: &osType,
			RecycleAfterEachUse: converter.Bool(true), AgentInteractiveUI: converter.Bool(false), TimeToLiveMinutes: converter.Int(45),
			SizingAttempts: converter.Int(7), State: &state, OfflineSince: &azuredevops.Time{Time: offline},
		},
	}, nil)

	resp := taskagent23ReadDataSource(t, d, elasticPoolsDataModel{ID: types.StringNull()})
	var got elasticPoolsDataModel
	taskagent23State(t, resp, &got)

	assert.Equal(t, elasticPoolsDataSourceID, got.ID.ValueString())
	require.Len(t, got.ElasticPools, 2)
	first, second := got.ElasticPools[0], got.ElasticPools[1]
	assert.Equal(t, int64(3), first.PoolID.ValueInt64())
	assert.Equal(t, "/subscriptions/s/vmss", first.AzureResourceID.ValueString())
	assert.Equal(t, endpoint.String(), first.ServiceEndpointID.ValueString())
	assert.Equal(t, scope.String(), first.ServiceEndpointScope.ValueString())
	assert.Equal(t, int64(2), first.DesiredIdle.ValueInt64())
	assert.Equal(t, int64(4), first.DesiredSize.ValueInt64())
	assert.Equal(t, int64(10), first.MaxCapacity.ValueInt64())
	assert.Equal(t, int64(1), first.MaxSavedNodeCount.ValueInt64())
	assert.Equal(t, "uniform", first.OrchestrationType.ValueString())
	assert.Equal(t, "linux", first.OsType.ValueString())
	assert.True(t, first.RecycleAfterEachUse.ValueBool())
	assert.False(t, first.AgentInteractiveUI.ValueBool())
	assert.Equal(t, int64(45), first.TimeToLiveMinutes.ValueInt64())
	assert.Equal(t, int64(7), first.SizingAttempts.ValueInt64())
	assert.Equal(t, "offline", first.State.ValueString())
	assert.Equal(t, "2026-12-04T01:02:03Z", first.OfflineSince.ValueString())

	assert.Equal(t, int64(9), second.PoolID.ValueInt64())
	assert.True(t, second.AzureResourceID.IsNull(), "a field the service omits is null")
	assert.True(t, second.OfflineSince.IsNull())
}

func TestUnitElasticPoolsDataSource_Read_NoPoolsIsAnEmptyList(t *testing.T) {
	d, m := elasticPoolsDataSourceFixture(t)
	m.EXPECT().GetElasticPools(gomock.Any(), gomock.Any()).Return(&[]elastic.ElasticPool{}, nil)

	resp := taskagent23ReadDataSource(t, d, elasticPoolsDataModel{ID: types.StringNull()})
	var got elasticPoolsDataModel
	taskagent23State(t, resp, &got)
	assert.NotNil(t, got.ElasticPools)
	assert.Empty(t, got.ElasticPools)
}

func TestUnitElasticPoolsDataSource_Read_ReturnsTheApiError(t *testing.T) {
	d, m := elasticPoolsDataSourceFixture(t)
	m.EXPECT().GetElasticPools(gomock.Any(), gomock.Any()).Return(nil, errors.New("service unavailable"))

	resp := taskagent23ReadDataSource(t, d, elasticPoolsDataModel{ID: types.StringNull()})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "service unavailable")
}
