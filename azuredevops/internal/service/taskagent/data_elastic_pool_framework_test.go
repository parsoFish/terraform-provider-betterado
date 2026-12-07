//go:build all || elastic_pool

package taskagent

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/elastic"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

type elasticPoolDataHarness struct {
	elastc *azdosdkmocks.MockElasticClient
	agents *azdosdkmocks.MockTaskagentClient
}

func newElasticPoolDataHarness(t *testing.T) elasticPoolDataHarness {
	t.Helper()
	ctrl := gomock.NewController(t)
	return elasticPoolDataHarness{
		elastc: azdosdkmocks.NewMockElasticClient(ctrl),
		agents: azdosdkmocks.NewMockTaskagentClient(ctrl),
	}
}

func (h elasticPoolDataHarness) read(t *testing.T, name types.String, poolID types.Int64) (*datasource.ReadResponse, elasticPoolDataModel) {
	t.Helper()
	d := &ElasticPoolDataSource{client: &client.AggregatedClient{ElasticClient: h.elastc, TaskAgentClient: h.agents, Ctx: context.Background()}}
	var sch datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError(), "%v", sch.Diagnostics)

	cfg := elasticPoolDataModel{
		ID: types.StringNull(), Name: name, PoolID: poolID,
		AzureResourceID: types.StringNull(), ServiceEndpointID: types.StringNull(), ServiceEndpointScope: types.StringNull(),
		DesiredIdle: types.Int64Null(), MaxCapacity: types.Int64Null(), RecycleAfterEachUse: types.BoolNull(),
		AgentInteractiveUI: types.BoolNull(), TimeToLiveMinutes: types.Int64Null(), AutoProvision: types.BoolNull(),
		AutoUpdate: types.BoolNull(), OsType: types.StringNull(), MaxSavedNodeCount: types.Int64Null(),
		OrchestrationType: types.StringNull(), AutoSize: types.BoolNull(), DesiredSize: types.Int64Null(),
		OfflineSince: types.StringNull(), SizingAttempts: types.Int64Null(), State: types.StringNull(),
		Options: types.StringNull(), Size: types.Int64Null(), TargetSize: types.Int64Null(), CreatedOn: types.StringNull(),
		CreatedBy: elasticPoolNullIdentity(), Owner: elasticPoolNullIdentity(), IsHosted: types.BoolNull(),
		IsLegacy: types.BoolNull(), Scope: types.StringNull(), Properties: types.MapNull(types.StringType),
	}
	st := tfsdk.State{Schema: sch.Schema}
	require.False(t, st.Set(context.Background(), cfg).HasError())

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: sch.Schema, Raw: st.Raw}}, resp)
	var got elasticPoolDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func (h elasticPoolDataHarness) expectPool(ep *elastic.ElasticPool, pool *taskagent.TaskAgentPool) {
	single := *pool
	single.AutoSize = nil
	h.elastc.EXPECT().GetElasticPool(gomock.Any(), gomock.Any()).Return(ep, nil)
	h.agents.EXPECT().GetAgentPool(gomock.Any(), gomock.Any()).Return(&single, nil)
	h.agents.EXPECT().GetAgentPools(gomock.Any(), gomock.Any()).Return(&[]taskagent.TaskAgentPool{*pool}, nil).AnyTimes()
}

func TestUnitElasticPoolDataSource_ReadByPoolID(t *testing.T) {
	h := newElasticPoolDataHarness(t)
	h.expectPool(elasticPoolAPI(42), elasticPoolAgentPoolAPI(42, "by-id"))

	resp, got := h.read(t, types.StringNull(), types.Int64Value(42))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "42", got.ID.ValueString())
	assert.Equal(t, int64(42), got.PoolID.ValueInt64())
	assert.Equal(t, "by-id", got.Name.ValueString())
	assert.Equal(t, elasticPoolTestVMSS, got.AzureResourceID.ValueString())
	assert.Equal(t, elasticPoolTestEndpointID, got.ServiceEndpointID.ValueString())
	assert.Equal(t, int64(3), got.MaxCapacity.ValueInt64())
	assert.Equal(t, "linux", got.OsType.ValueString())
	assert.Equal(t, "uniform", got.OrchestrationType.ValueString())
	assert.Equal(t, int64(2), got.MaxSavedNodeCount.ValueInt64())
	assert.Equal(t, int64(1), got.DesiredSize.ValueInt64())
	assert.Equal(t, int64(4), got.SizingAttempts.ValueInt64())
	assert.Equal(t, "online", got.State.ValueString())
	assert.Equal(t, "2026-08-01T10:00:00Z", got.OfflineSince.ValueString())
	assert.Equal(t, "elasticPool", got.Options.ValueString())
	assert.True(t, got.AutoSize.ValueBool(), "auto_size comes from the pool list")
	assert.Equal(t, int64(3), got.TargetSize.ValueInt64())
	assert.False(t, got.Owner.IsNull())
	assert.False(t, got.IsHosted.ValueBool())
}

func TestUnitElasticPoolDataSource_ReadByName(t *testing.T) {
	h := newElasticPoolDataHarness(t)
	pool := elasticPoolAgentPoolAPI(42, "by-name")
	other := elasticPoolAgentPoolAPI(43, "by-name-2") // a name filter is a prefix match on the service
	h.elastc.EXPECT().GetElasticPool(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a elastic.GetElasticPoolArgs) (*elastic.ElasticPool, error) {
			assert.Equal(t, 42, *a.PoolId, "only the exact name is resolved")
			return elasticPoolAPI(42), nil
		},
	)
	h.agents.EXPECT().GetAgentPools(gomock.Any(), gomock.Any()).Return(&[]taskagent.TaskAgentPool{*other, *pool}, nil).AnyTimes()
	h.agents.EXPECT().GetAgentPool(gomock.Any(), gomock.Any()).Return(pool, nil)

	resp, got := h.read(t, types.StringValue("by-name"), types.Int64Null())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "42", got.ID.ValueString())
	assert.Equal(t, "by-name", got.Name.ValueString())
}

func TestUnitElasticPoolDataSource_Failures(t *testing.T) {
	t.Run("name matches no pool", func(t *testing.T) {
		h := newElasticPoolDataHarness(t)
		h.agents.EXPECT().GetAgentPools(gomock.Any(), gomock.Any()).Return(&[]taskagent.TaskAgentPool{}, nil)
		resp, _ := h.read(t, types.StringValue("missing"), types.Int64Null())
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "missing")
	})
	t.Run("name matches several pools", func(t *testing.T) {
		h := newElasticPoolDataHarness(t)
		h.agents.EXPECT().GetAgentPools(gomock.Any(), gomock.Any()).Return(&[]taskagent.TaskAgentPool{
			{Id: converter.Int(1), Name: converter.String("dup")},
			{Id: converter.Int(2), Name: converter.String("dup")},
		}, nil)
		resp, _ := h.read(t, types.StringValue("dup"), types.Int64Null())
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "pool_id")
	})
	t.Run("a pool that is not an elastic pool", func(t *testing.T) {
		h := newElasticPoolDataHarness(t)
		h.elastc.EXPECT().GetElasticPool(gomock.Any(), gomock.Any()).Return(nil, elasticPoolNotFound())
		resp, _ := h.read(t, types.StringNull(), types.Int64Value(9))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "not an elastic pool")
	})
	t.Run("another service error is returned", func(t *testing.T) {
		h := newElasticPoolDataHarness(t)
		h.elastc.EXPECT().GetElasticPool(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		resp, _ := h.read(t, types.StringNull(), types.Int64Value(9))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
	})
}
