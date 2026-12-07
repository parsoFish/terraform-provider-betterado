//go:build all || data_elastic_nodes

package taskagent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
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

func elasticNodesDataSourceFixture(t *testing.T) (*ElasticNodesDataSource, *azdosdkmocks.MockElasticClient) {
	t.Helper()
	m := azdosdkmocks.NewMockElasticClient(gomock.NewController(t))
	return &ElasticNodesDataSource{client: &client.AggregatedClient{ElasticClient: m, Ctx: context.Background()}}, m
}

func elasticNodesConfig(poolID int64, state types.String) elasticNodesDataModel {
	return elasticNodesDataModel{ID: types.StringNull(), PoolID: types.Int64Value(poolID), State: state}
}

func TestUnitElasticNodesDataSource_Read_FlattensEveryNodeOrderedByID(t *testing.T) {
	d, m := elasticNodesDataSourceFixture(t)
	agentState, computeState := elastic.ElasticAgentStateValues.Online, elastic.ElasticComputeStateValues.Healthy
	desired, nodeState := elastic.ElasticNodeStateValues.PendingDelete, elastic.ElasticNodeStateValues.Idle
	changed := time.Date(2026, 12, 4, 5, 6, 7, 0, time.UTC)
	m.EXPECT().GetElasticNodes(gomock.Any(), elastic.GetElasticNodesArgs{PoolId: converter.Int(12)}).Return(&[]elastic.ElasticNode{
		{Id: converter.Int(8), Name: converter.String("vm-b")},
		{
			Id: converter.Int(2), Name: converter.String("vm-a"), PoolId: converter.Int(12), AgentId: converter.Int(55),
			AgentState: &agentState, ComputeId: converter.String("3"), ComputeState: &computeState,
			DesiredState: &desired, RequestId: converter.UInt64(901), State: &nodeState,
			StateChangedOn: &azuredevops.Time{Time: changed},
		},
	}, nil)

	resp := taskagent23ReadDataSource(t, d, elasticNodesConfig(12, types.StringNull()))
	var got elasticNodesDataModel
	taskagent23State(t, resp, &got)

	assert.Equal(t, "12", got.ID.ValueString())
	require.Len(t, got.Nodes, 2)
	first, second := got.Nodes[0], got.Nodes[1]
	assert.Equal(t, int64(2), first.ID.ValueInt64())
	assert.Equal(t, "vm-a", first.Name.ValueString())
	assert.Equal(t, int64(12), first.PoolID.ValueInt64())
	assert.Equal(t, int64(55), first.AgentID.ValueInt64())
	assert.Equal(t, "online", first.AgentState.ValueString())
	assert.Equal(t, "3", first.ComputeID.ValueString())
	assert.Equal(t, "healthy", first.ComputeState.ValueString())
	assert.Equal(t, "pendingDelete", first.DesiredState.ValueString())
	assert.Equal(t, int64(901), first.RequestID.ValueInt64())
	assert.Equal(t, "idle", first.State.ValueString())
	assert.Equal(t, "2026-12-04T05:06:07Z", first.StateChangedOn.ValueString())

	assert.Equal(t, int64(8), second.ID.ValueInt64())
	assert.True(t, second.AgentState.IsNull(), "a field the service omits is null")
	assert.True(t, second.RequestID.IsNull())
}

func TestUnitElasticNodesDataSource_Read_PassesTheStateFilter(t *testing.T) {
	d, m := elasticNodesDataSourceFixture(t)
	idle := elastic.ElasticNodeStateValues.Idle
	m.EXPECT().GetElasticNodes(gomock.Any(), elastic.GetElasticNodesArgs{PoolId: converter.Int(5), State: &idle}).Return(&[]elastic.ElasticNode{}, nil)

	resp := taskagent23ReadDataSource(t, d, elasticNodesConfig(5, types.StringValue("idle")))
	var got elasticNodesDataModel
	taskagent23State(t, resp, &got)
	assert.Equal(t, "5/idle", got.ID.ValueString())
	assert.Empty(t, got.Nodes)
}

func TestUnitElasticNodesDataSource_Read_APoolWithoutNodesIsAnEmptyList(t *testing.T) {
	d, m := elasticNodesDataSourceFixture(t)
	m.EXPECT().GetElasticNodes(gomock.Any(), gomock.Any()).Return(&[]elastic.ElasticNode{}, nil)

	resp := taskagent23ReadDataSource(t, d, elasticNodesConfig(5, types.StringNull()))
	var got elasticNodesDataModel
	taskagent23State(t, resp, &got)
	assert.NotNil(t, got.Nodes)
	assert.Empty(t, got.Nodes)
}

func TestUnitElasticNodesDataSource_Read_ReturnsTheApiError(t *testing.T) {
	d, m := elasticNodesDataSourceFixture(t)
	m.EXPECT().GetElasticNodes(gomock.Any(), gomock.Any()).Return(nil, errors.New("pool not found"))

	resp := taskagent23ReadDataSource(t, d, elasticNodesConfig(5, types.StringNull()))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "pool not found")
}

func TestUnitElasticNodesDataSource_SchemaRejectsABadPoolOrState(t *testing.T) {
	schemaResp := datasource.SchemaResponse{}
	(&ElasticNodesDataSource{}).Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)

	assert.True(t, taskagent23StringValid(t, schemaResp.Schema, "state", "idle"))
	assert.True(t, taskagent23StringValid(t, schemaResp.Schema, "state", "pendingDelete"))
	assert.False(t, taskagent23StringValid(t, schemaResp.Schema, "state", "sleeping"))
	assert.False(t, taskagent23StringValid(t, schemaResp.Schema, "state", ""))
	assert.True(t, taskagent23Int64Valid(t, schemaResp.Schema, "pool_id", 1))
	assert.False(t, taskagent23Int64Valid(t, schemaResp.Schema, "pool_id", 0))
}
