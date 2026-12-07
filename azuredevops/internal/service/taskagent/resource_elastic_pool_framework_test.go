//go:build all || elastic_pool

package taskagent

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/elastic"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	elasticPoolTestEndpointID = "11111111-1111-1111-1111-111111111111"
	elasticPoolTestScopeID    = "22222222-2222-2222-2222-222222222222"
	elasticPoolTestProjectID  = "33333333-3333-3333-3333-333333333333"
	elasticPoolTestVMSS       = "/subscriptions/s/resourceGroups/rg/providers/Microsoft.Compute/virtualMachineScaleSets/vmss"
)

type elasticPoolHarness struct {
	r      *ElasticPoolResource
	elastc *azdosdkmocks.MockElasticClient
	agents *azdosdkmocks.MockTaskagentClient
	schema resource.SchemaResponse
}

func newElasticPoolHarness(t *testing.T) elasticPoolHarness {
	t.Helper()
	ctrl := gomock.NewController(t)
	ec := azdosdkmocks.NewMockElasticClient(ctrl)
	ta := azdosdkmocks.NewMockTaskagentClient(ctrl)
	var sch resource.SchemaResponse
	NewElasticPoolResource().Schema(context.Background(), resource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError(), "%v", sch.Diagnostics)
	r := &ElasticPoolResource{
		client:         &client.AggregatedClient{ElasticClient: ec, TaskAgentClient: ta, Ctx: context.Background()},
		settleInterval: time.Millisecond,
		settleTimeout:  2 * time.Second,
	}
	return elasticPoolHarness{r: r, elastc: ec, agents: ta, schema: sch}
}

func (h elasticPoolHarness) raw(t *testing.T, m elasticPoolModel) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: h.schema.Schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return st
}

func (h elasticPoolHarness) plan(t *testing.T, m elasticPoolModel) tfsdk.Plan {
	return tfsdk.Plan{Schema: h.schema.Schema, Raw: h.raw(t, m).Raw}
}

func (h elasticPoolHarness) config(t *testing.T, m elasticPoolModel) tfsdk.Config {
	return tfsdk.Config{Schema: h.schema.Schema, Raw: h.raw(t, m).Raw}
}

func (h elasticPoolHarness) create(t *testing.T, plan, cfg elasticPoolModel) (*resource.CreateResponse, elasticPoolModel) {
	t.Helper()
	// Terraform hands Create a null state of the schema's type.
	resp := &resource.CreateResponse{State: tfsdk.State{
		Schema: h.schema.Schema,
		Raw:    tftypes.NewValue(h.schema.Schema.Type().TerraformType(context.Background()), nil),
	}}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: h.plan(t, plan), Config: h.config(t, cfg)}, resp)
	var out elasticPoolModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func (h elasticPoolHarness) update(t *testing.T, state, plan, cfg elasticPoolModel) (*resource.UpdateResponse, elasticPoolModel) {
	t.Helper()
	resp := &resource.UpdateResponse{State: h.raw(t, state)}
	h.r.Update(context.Background(), resource.UpdateRequest{
		Plan: h.plan(t, plan), State: h.raw(t, state), Config: h.config(t, cfg),
	}, resp)
	var out elasticPoolModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func elasticPoolNullIdentity() types.Object { return types.ObjectNull(agentPoolIdentityAttrTypes) }

// elasticPoolPlanModel is a model as the framework hands it over for a create
// plan: every attribute the service computes is unknown.
func elasticPoolPlanModel(name string) elasticPoolModel {
	return elasticPoolModel{
		ID:                    types.StringUnknown(),
		Name:                  types.StringValue(name),
		AzureResourceID:       types.StringValue(elasticPoolTestVMSS),
		ServiceEndpointID:     types.StringValue(elasticPoolTestEndpointID),
		ServiceEndpointScope:  types.StringValue(elasticPoolTestScopeID),
		DesiredIdle:           types.Int64Value(1),
		MaxCapacity:           types.Int64Value(3),
		RecycleAfterEachUse:   types.BoolValue(false),
		AgentInteractiveUI:    types.BoolValue(false),
		TimeToLiveMinutes:     types.Int64Value(30),
		AutoProvision:         types.BoolValue(false),
		AutoUpdate:            types.BoolValue(true),
		ProjectID:             types.StringValue(""),
		AuthorizeAllPipelines: types.BoolValue(false),
		OsType:                types.StringUnknown(),
		MaxSavedNodeCount:     types.Int64Unknown(),
		OrchestrationType:     types.StringUnknown(),
		AutoSize:              types.BoolUnknown(),
		DesiredSize:           types.Int64Unknown(),
		OfflineSince:          types.StringUnknown(),
		SizingAttempts:        types.Int64Unknown(),
		State:                 types.StringUnknown(),
		AgentQueueID:          types.Int64Unknown(),
		Options:               types.StringUnknown(),
		Size:                  types.Int64Unknown(),
		TargetSize:            types.Int64Unknown(),
		CreatedOn:             types.StringUnknown(),
		CreatedBy:             types.ObjectUnknown(agentPoolIdentityAttrTypes),
		Owner:                 types.ObjectUnknown(agentPoolIdentityAttrTypes),
		IsHosted:              types.BoolUnknown(),
		IsLegacy:              types.BoolUnknown(),
		Scope:                 types.StringUnknown(),
		Properties:            types.MapUnknown(types.StringType),
	}
}

// elasticPoolConfigModel is the configuration behind elasticPoolPlanModel: what
// the user did not write is null.
func elasticPoolConfigModel(name string) elasticPoolModel {
	m := elasticPoolPlanModel(name)
	m.ID = types.StringNull()
	m.OsType = types.StringNull()
	m.MaxSavedNodeCount = types.Int64Null()
	m.OrchestrationType = types.StringNull()
	m.AutoSize = types.BoolNull()
	m.DesiredSize = types.Int64Null()
	m.OfflineSince = types.StringNull()
	m.SizingAttempts = types.Int64Null()
	m.State = types.StringNull()
	m.AgentQueueID = types.Int64Null()
	m.Options = types.StringNull()
	m.Size = types.Int64Null()
	m.TargetSize = types.Int64Null()
	m.CreatedOn = types.StringNull()
	m.CreatedBy = elasticPoolNullIdentity()
	m.Owner = elasticPoolNullIdentity()
	m.IsHosted = types.BoolNull()
	m.IsLegacy = types.BoolNull()
	m.Scope = types.StringNull()
	m.Properties = types.MapNull(types.StringType)
	return m
}

func elasticPoolAPI(id int) *elastic.ElasticPool {
	seID, scope := uuid.MustParse(elasticPoolTestEndpointID), uuid.MustParse(elasticPoolTestScopeID)
	offline := azuredevops.Time{Time: time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC)}
	return &elastic.ElasticPool{
		PoolId:               &id,
		AzureId:              converter.String(elasticPoolTestVMSS),
		ServiceEndpointId:    &seID,
		ServiceEndpointScope: &scope,
		DesiredIdle:          converter.Int(1),
		MaxCapacity:          converter.Int(3),
		RecycleAfterEachUse:  converter.Bool(false),
		AgentInteractiveUI:   converter.Bool(false),
		TimeToLiveMinutes:    converter.Int(30),
		OsType:               converter.ToPtr(elastic.OperatingSystemTypeValues.Linux),
		OrchestrationType:    converter.ToPtr(elastic.OrchestrationTypeValues.Uniform),
		MaxSavedNodeCount:    converter.Int(2),
		DesiredSize:          converter.Int(1),
		SizingAttempts:       converter.Int(4),
		State:                converter.ToPtr(elastic.ElasticPoolStateValues.Online),
		OfflineSince:         &offline,
	}
}

func elasticPoolAgentPoolAPI(id int, name string) *taskagent.TaskAgentPool {
	created := azuredevops.Time{Time: time.Date(2026, 7, 2, 12, 41, 8, 0, time.UTC)}
	scope := uuid.MustParse("c7331e41-8ebd-4afb-a765-7929e93c660f")
	ident := &webapi.IdentityRef{
		Id: converter.String("49e26c2f-ec33-6e72-b494-dedb0aee09e1"), DisplayName: converter.String("Pool Owner"),
		UniqueName: converter.String("owner@example.invalid"), Descriptor: converter.String("msa.abc"),
	}
	return &taskagent.TaskAgentPool{
		Id: &id, Name: &name,
		PoolType:      converter.ToPtr(taskagent.TaskAgentPoolTypeValues.Automation),
		AutoProvision: converter.Bool(false), AutoUpdate: converter.Bool(true), AutoSize: converter.Bool(true),
		Options:   converter.ToPtr(taskagent.TaskAgentPoolOptions("elasticPool")),
		CreatedOn: &created, CreatedBy: ident, Owner: ident,
		IsHosted: converter.Bool(false), IsLegacy: converter.Bool(false),
		Size: converter.Int(2), TargetSize: converter.Int(3), Scope: &scope,
	}
}

// expectService serves the elastic pool and its agent pool the way the service
// does: the single-pool GET leaves autoSize null, only the pool list reports it.
func (h elasticPoolHarness) expectService(ep *elastic.ElasticPool, pool *taskagent.TaskAgentPool) {
	single := *pool
	single.AutoSize = nil
	list := []taskagent.TaskAgentPool{*pool}
	h.elastc.EXPECT().GetElasticPool(gomock.Any(), gomock.Any()).Return(ep, nil).AnyTimes()
	h.agents.EXPECT().GetAgentPool(gomock.Any(), gomock.Any()).Return(&single, nil).AnyTimes()
	h.agents.EXPECT().GetAgentPools(gomock.Any(), gomock.Any()).Return(&list, nil).AnyTimes()
}

func elasticPoolNotFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}
}

func TestUnitElasticPool_Create_SendsTheNewFieldsAndReadsTheBackingPool(t *testing.T) {
	h := newElasticPoolHarness(t)
	plan, cfg := elasticPoolPlanModel("pool-a"), elasticPoolConfigModel("pool-a")
	for _, m := range []*elasticPoolModel{&plan, &cfg} {
		m.OsType = types.StringValue("linux")
		m.OrchestrationType = types.StringValue("uniform")
		m.MaxSavedNodeCount = types.Int64Value(2)
		m.AutoSize = types.BoolValue(true)
		m.ProjectID = types.StringValue(elasticPoolTestProjectID)
		m.AuthorizeAllPipelines = types.BoolValue(true)
		m.AutoProvision = types.BoolValue(true)
	}
	apiPool := elasticPoolAgentPoolAPI(9, "pool-a")
	apiPool.AutoProvision = converter.Bool(true)

	var sent elastic.CreateElasticPoolArgs
	h.elastc.EXPECT().CreateElasticPool(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a elastic.CreateElasticPoolArgs) (*elastic.ElasticPoolCreationResult, error) {
			sent = a
			return &elastic.ElasticPoolCreationResult{
				ElasticPool: elasticPoolAPI(9),
				AgentQueue:  &elastic.TaskAgentQueue{Id: converter.Int(55)},
			}, nil
		},
	)
	var updated *taskagent.TaskAgentPool
	h.agents.EXPECT().UpdateAgentPool(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.UpdateAgentPoolArgs) (*taskagent.TaskAgentPool, error) {
			updated = a.Pool
			return apiPool, nil
		},
	)
	h.expectService(elasticPoolAPI(9), apiPool)

	resp, got := h.create(t, plan, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, elastic.OperatingSystemType("linux"), *sent.ElasticPool.OsType)
	assert.Equal(t, elastic.OrchestrationType("uniform"), *sent.ElasticPool.OrchestrationType)
	assert.Equal(t, 2, *sent.ElasticPool.MaxSavedNodeCount)
	assert.True(t, *sent.AuthorizeAllPipelines, "the create-time flag is sent")
	assert.True(t, *sent.AutoProvisionProjectPools, "auto_provision is sent as the create-time provisioning flag")
	assert.Equal(t, elasticPoolTestProjectID, sent.ProjectId.String())
	assert.True(t, *updated.AutoSize, "a configured auto_size is written to the backing pool")

	assert.Equal(t, "9", got.ID.ValueString())
	assert.Equal(t, int64(55), got.AgentQueueID.ValueInt64(), "the created queue is read from the creation result")
	assert.Equal(t, "linux", got.OsType.ValueString())
	assert.Equal(t, "uniform", got.OrchestrationType.ValueString())
	assert.Equal(t, int64(2), got.MaxSavedNodeCount.ValueInt64())
	assert.Equal(t, int64(1), got.DesiredSize.ValueInt64())
	assert.Equal(t, int64(4), got.SizingAttempts.ValueInt64())
	assert.Equal(t, "online", got.State.ValueString())
	assert.Equal(t, "2026-08-01T10:00:00Z", got.OfflineSince.ValueString())
	assert.Equal(t, "elasticPool", got.Options.ValueString())
	assert.True(t, got.AutoSize.ValueBool())
	assert.Equal(t, int64(2), got.Size.ValueInt64())
	assert.Equal(t, int64(3), got.TargetSize.ValueInt64())
	assert.Equal(t, "2026-07-02T12:41:08Z", got.CreatedOn.ValueString())
	assert.False(t, got.IsHosted.ValueBool())
	assert.False(t, got.IsLegacy.ValueBool())
	assert.Equal(t, "c7331e41-8ebd-4afb-a765-7929e93c660f", got.Scope.ValueString())
	assert.False(t, got.CreatedBy.IsNull())
	assert.False(t, got.Owner.IsNull())
	assert.False(t, got.Properties.IsUnknown())
	assert.Equal(t, elasticPoolTestProjectID, got.ProjectID.ValueString())
	assert.True(t, got.AuthorizeAllPipelines.ValueBool())
}

func TestUnitElasticPool_Create_LeavesUnsetOptionalsToTheService(t *testing.T) {
	h := newElasticPoolHarness(t)
	var sent elastic.CreateElasticPoolArgs
	h.elastc.EXPECT().CreateElasticPool(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a elastic.CreateElasticPoolArgs) (*elastic.ElasticPoolCreationResult, error) {
			sent = a
			return &elastic.ElasticPoolCreationResult{ElasticPool: elasticPoolAPI(4)}, nil
		},
	)
	var updated *taskagent.TaskAgentPool
	h.agents.EXPECT().UpdateAgentPool(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.UpdateAgentPoolArgs) (*taskagent.TaskAgentPool, error) {
			updated = a.Pool
			return nil, nil
		},
	)
	h.expectService(elasticPoolAPI(4), elasticPoolAgentPoolAPI(4, "pool-b"))

	resp, got := h.create(t, elasticPoolPlanModel("pool-b"), elasticPoolConfigModel("pool-b"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Nil(t, sent.ElasticPool.OsType)
	assert.Nil(t, sent.ElasticPool.OrchestrationType)
	assert.Nil(t, sent.ElasticPool.MaxSavedNodeCount)
	assert.Nil(t, sent.ProjectId)
	assert.False(t, *sent.AuthorizeAllPipelines)
	assert.False(t, *sent.AutoProvisionProjectPools)
	assert.Nil(t, updated.AutoSize, "an auto_size nobody set is not written")
	assert.True(t, got.AgentQueueID.IsNull(), "no project, no queue")
	assert.Equal(t, "linux", got.OsType.ValueString(), "the service's choice is read back")
	assert.Equal(t, "", got.ProjectID.ValueString())
}

func TestUnitElasticPool_Create_RejectsBadCapacityBeforeCalling(t *testing.T) {
	h := newElasticPoolHarness(t)
	plan, cfg := elasticPoolPlanModel("pool-c"), elasticPoolConfigModel("pool-c")
	plan.DesiredIdle, cfg.DesiredIdle = types.Int64Value(5), types.Int64Value(5)
	resp, _ := h.create(t, plan, cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "desired_idle")
}

func TestUnitElasticPool_Create_WaitsForAStaleReadToCatchUp(t *testing.T) {
	cases := map[string]struct{ elastic, pool, list int }{
		"elastic pool GET serves the old pool": {elastic: 2},
		"agent pool GET serves the old name":   {pool: 2},
		"pool list serves the old auto_size":   {list: 2},
		"every read is stale":                  {elastic: 2, pool: 2, list: 2},
	}
	for name, stale := range cases {
		t.Run(name, func(t *testing.T) {
			h := newElasticPoolHarness(t)
			plan, cfg := elasticPoolPlanModel("fresh"), elasticPoolConfigModel("fresh")
			for _, m := range []*elasticPoolModel{&plan, &cfg} {
				m.DesiredIdle, m.MaxSavedNodeCount, m.AutoSize = types.Int64Value(2), types.Int64Value(2), types.BoolValue(false)
			}
			freshEP := elasticPoolAPI(7)
			freshEP.DesiredIdle = converter.Int(2)
			oldEP := elasticPoolAPI(7)
			oldEP.DesiredIdle = converter.Int(1)
			oldEP.MaxSavedNodeCount = converter.Int(0)
			freshPool := elasticPoolAgentPoolAPI(7, "fresh")
			freshPool.AutoSize = converter.Bool(false)
			oldPool := elasticPoolAgentPoolAPI(7, "old")

			var eps, pools, lists int
			h.elastc.EXPECT().CreateElasticPool(gomock.Any(), gomock.Any()).Return(&elastic.ElasticPoolCreationResult{ElasticPool: oldEP}, nil)
			h.agents.EXPECT().UpdateAgentPool(gomock.Any(), gomock.Any()).Return(nil, nil)
			h.elastc.EXPECT().GetElasticPool(gomock.Any(), gomock.Any()).DoAndReturn(
				func(context.Context, elastic.GetElasticPoolArgs) (*elastic.ElasticPool, error) {
					eps++
					if eps <= stale.elastic {
						return oldEP, nil
					}
					return freshEP, nil
				},
			).AnyTimes()
			h.agents.EXPECT().GetAgentPool(gomock.Any(), gomock.Any()).DoAndReturn(
				func(context.Context, taskagent.GetAgentPoolArgs) (*taskagent.TaskAgentPool, error) {
					pools++
					p := *freshPool
					if pools <= stale.pool {
						p = *oldPool
					}
					p.AutoSize = nil
					return &p, nil
				},
			).AnyTimes()
			h.agents.EXPECT().GetAgentPools(gomock.Any(), gomock.Any()).DoAndReturn(
				func(context.Context, taskagent.GetAgentPoolsArgs) (*[]taskagent.TaskAgentPool, error) {
					lists++
					if lists <= stale.list {
						return &[]taskagent.TaskAgentPool{*oldPool}, nil
					}
					return &[]taskagent.TaskAgentPool{*freshPool}, nil
				},
			).AnyTimes()

			resp, got := h.create(t, plan, cfg)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, "fresh", got.Name.ValueString())
			assert.Equal(t, int64(2), got.DesiredIdle.ValueInt64(), "state carries the written value, not the stale one")
			assert.False(t, got.AutoSize.ValueBool())
			assert.Greater(t, eps+pools, 2, "the read was repeated until it reflected the write")
		})
	}
}

func TestUnitElasticPool_Create_TimeoutKeepsThePoolInState(t *testing.T) {
	h := newElasticPoolHarness(t)
	h.r.settleTimeout = 30 * time.Millisecond
	plan, cfg := elasticPoolPlanModel("never"), elasticPoolConfigModel("never")
	h.elastc.EXPECT().CreateElasticPool(gomock.Any(), gomock.Any()).Return(&elastic.ElasticPoolCreationResult{ElasticPool: elasticPoolAPI(8)}, nil)
	h.agents.EXPECT().UpdateAgentPool(gomock.Any(), gomock.Any()).Return(nil, nil)
	h.expectService(elasticPoolAPI(8), elasticPoolAgentPoolAPI(8, "other"))

	resp, _ := h.create(t, plan, cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "name is")
	assert.Len(t, resp.Diagnostics.Errors(), 1, "keeping the id in state raises no second error")
	var id types.String
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	assert.Equal(t, "8", id.ValueString(), "the pool exists, so the state keeps its id")
}

func TestUnitElasticPool_Update_SendsNewFieldsAndKeepsTheCreateOnlyOnes(t *testing.T) {
	h := newElasticPoolHarness(t)
	state := elasticPoolPlanModel("pool-u")
	state.ID = types.StringValue("12")
	state.ProjectID = types.StringValue(elasticPoolTestProjectID)
	state.AuthorizeAllPipelines = types.BoolValue(true)
	state.AgentQueueID = types.Int64Value(55)

	plan, cfg := state, elasticPoolConfigModel("pool-u")
	plan.OsType = types.StringValue("windows")
	plan.MaxCapacity = types.Int64Value(6)
	cfg.OsType, cfg.MaxCapacity = types.StringValue("windows"), types.Int64Value(6)
	plan.AgentQueueID = types.Int64Unknown()
	plan.ProjectID = types.StringValue(elasticPoolTestProjectID)

	fresh := elasticPoolAPI(12)
	fresh.OsType = converter.ToPtr(elastic.OperatingSystemTypeValues.Windows)
	fresh.MaxCapacity = converter.Int(6)
	var sent *elastic.ElasticPoolSettings
	h.elastc.EXPECT().UpdateElasticPool(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a elastic.UpdateElasticPoolArgs) (*elastic.ElasticPool, error) {
			sent = a.ElasticPoolSettings
			return fresh, nil
		},
	)
	h.agents.EXPECT().UpdateAgentPool(gomock.Any(), gomock.Any()).Return(nil, nil)
	h.expectService(fresh, elasticPoolAgentPoolAPI(12, "pool-u"))

	resp, got := h.update(t, state, plan, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, elastic.OperatingSystemType("windows"), *sent.OsType)
	assert.Nil(t, sent.OrchestrationType, "an attribute the configuration leaves out is not rewritten")
	assert.Equal(t, int64(55), got.AgentQueueID.ValueInt64(), "the queue belongs to the pool as created")
	assert.Equal(t, elasticPoolTestProjectID, got.ProjectID.ValueString())
	assert.True(t, got.AuthorizeAllPipelines.ValueBool())
	assert.Equal(t, int64(6), got.MaxCapacity.ValueInt64())
}

func TestUnitElasticPool_Update_WaitsForAStaleReadToCatchUp(t *testing.T) {
	h := newElasticPoolHarness(t)
	state := elasticPoolPlanModel("before")
	state.ID = types.StringValue("3")
	plan, cfg := state, elasticPoolConfigModel("after")
	plan.Name = types.StringValue("after")

	oldPool := elasticPoolAgentPoolAPI(3, "before")
	freshPool := elasticPoolAgentPoolAPI(3, "after")
	h.elastc.EXPECT().UpdateElasticPool(gomock.Any(), gomock.Any()).Return(elasticPoolAPI(3), nil)
	h.agents.EXPECT().UpdateAgentPool(gomock.Any(), gomock.Any()).Return(freshPool, nil)
	h.elastc.EXPECT().GetElasticPool(gomock.Any(), gomock.Any()).Return(elasticPoolAPI(3), nil).AnyTimes()
	var reads int
	h.agents.EXPECT().GetAgentPool(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, taskagent.GetAgentPoolArgs) (*taskagent.TaskAgentPool, error) {
			reads++
			p := *freshPool
			if reads <= 3 {
				p = *oldPool
			}
			return &p, nil
		},
	).AnyTimes()
	h.agents.EXPECT().GetAgentPools(gomock.Any(), gomock.Any()).Return(&[]taskagent.TaskAgentPool{*freshPool}, nil).AnyTimes()

	resp, got := h.update(t, state, plan, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "after", got.Name.ValueString())
	assert.Greater(t, reads, 3)
}

func TestUnitElasticPool_Update_TimesOutWhenTheReadNeverCatchesUp(t *testing.T) {
	h := newElasticPoolHarness(t)
	h.r.settleTimeout = 30 * time.Millisecond
	state := elasticPoolPlanModel("before")
	state.ID = types.StringValue("3")
	plan, cfg := state, elasticPoolConfigModel("after")
	plan.Name = types.StringValue("after")
	h.elastc.EXPECT().UpdateElasticPool(gomock.Any(), gomock.Any()).Return(elasticPoolAPI(3), nil)
	h.agents.EXPECT().UpdateAgentPool(gomock.Any(), gomock.Any()).Return(nil, nil)
	h.expectService(elasticPoolAPI(3), elasticPoolAgentPoolAPI(3, "before"))

	resp, _ := h.update(t, state, plan, cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), `name is "before"`)
}

func TestUnitElasticPool_Settle_StopsWithTheContext(t *testing.T) {
	h := newElasticPoolHarness(t)
	h.r.settleInterval, h.r.settleTimeout = time.Hour, time.Hour
	h.expectService(elasticPoolAPI(3), elasticPoolAgentPoolAPI(3, "before"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	m := elasticPoolPlanModel("after")
	m.ID = types.StringValue("3")
	err := h.r.settle(ctx, &m, newElasticPoolExpectation(m, elasticPoolConfigModel("after")))
	require.Error(t, err)
	assert.ErrorIs(t, err, context.Canceled)
}

func TestUnitElasticPool_Settle_ReadErrorIsNotRetried(t *testing.T) {
	h := newElasticPoolHarness(t)
	h.elastc.EXPECT().GetElasticPool(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom")).Times(1)
	m := elasticPoolPlanModel("x")
	m.ID = types.StringValue("3")
	err := h.r.settle(context.Background(), &m, newElasticPoolExpectation(m, elasticPoolConfigModel("x")))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "boom")
}

func TestUnitElasticPool_Read_GoneIsRemovedAndOtherErrorsAreReturned(t *testing.T) {
	state := elasticPoolPlanModel("p")
	state.ID = types.StringValue("5")

	t.Run("elastic pool 404 removes the resource", func(t *testing.T) {
		h := newElasticPoolHarness(t)
		h.elastc.EXPECT().GetElasticPool(gomock.Any(), gomock.Any()).Return(nil, elasticPoolNotFound())
		resp := &resource.ReadResponse{State: h.raw(t, state)}
		h.r.Read(context.Background(), resource.ReadRequest{State: h.raw(t, state)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull(), "the resource is removed from state")
	})
	t.Run("agent pool 404 removes the resource", func(t *testing.T) {
		h := newElasticPoolHarness(t)
		h.elastc.EXPECT().GetElasticPool(gomock.Any(), gomock.Any()).Return(elasticPoolAPI(5), nil)
		h.agents.EXPECT().GetAgentPool(gomock.Any(), gomock.Any()).Return(nil, elasticPoolNotFound())
		resp := &resource.ReadResponse{State: h.raw(t, state)}
		h.r.Read(context.Background(), resource.ReadRequest{State: h.raw(t, state)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("another error is a diagnostic, not a removal", func(t *testing.T) {
		h := newElasticPoolHarness(t)
		h.elastc.EXPECT().GetElasticPool(gomock.Any(), gomock.Any()).Return(nil, errors.New("service unavailable"))
		resp := &resource.ReadResponse{State: h.raw(t, state)}
		h.r.Read(context.Background(), resource.ReadRequest{State: h.raw(t, state)}, resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
}

func TestUnitElasticPool_Read_AStateWithoutCreateOnlyValuesGetsTheirDefaults(t *testing.T) {
	h := newElasticPoolHarness(t)
	state := elasticPoolPlanModel("legacy")
	state.ID = types.StringValue("5")
	state.ProjectID = types.StringNull() // a pool imported before project_id was read back
	state.AuthorizeAllPipelines = types.BoolNull()
	h.expectService(elasticPoolAPI(5), elasticPoolAgentPoolAPI(5, "legacy"))

	resp := &resource.ReadResponse{State: h.raw(t, state)}
	h.r.Read(context.Background(), resource.ReadRequest{State: h.raw(t, state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got elasticPoolModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "", got.ProjectID.ValueString(), "a null project_id would plan a replacement against the default")
	assert.False(t, got.AuthorizeAllPipelines.IsNull())
}

func TestUnitElasticPool_Import_Forms(t *testing.T) {
	importState := func(t *testing.T, h elasticPoolHarness, id string) (*resource.ImportStateResponse, elasticPoolModel) {
		t.Helper()
		resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: h.schema.Schema, Raw: h.raw(t, elasticPoolConfigModel("")).Raw}}
		h.r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
		var got elasticPoolModel
		if !resp.Diagnostics.HasError() {
			require.False(t, resp.State.Get(context.Background(), &got).HasError())
		}
		return resp, got
	}

	t.Run("pool id leaves project_id empty", func(t *testing.T) {
		h := newElasticPoolHarness(t)
		h.expectService(elasticPoolAPI(6), elasticPoolAgentPoolAPI(6, "imp"))
		resp, got := importState(t, h, "6")
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, "imp", got.Name.ValueString())
		assert.Equal(t, "", got.ProjectID.ValueString())
		assert.True(t, got.AgentQueueID.IsNull())
	})
	t.Run("project id and pool id record the project and its queue", func(t *testing.T) {
		h := newElasticPoolHarness(t)
		h.expectService(elasticPoolAPI(6), elasticPoolAgentPoolAPI(6, "imp"))
		h.agents.EXPECT().GetAgentQueues(gomock.Any(), gomock.Any()).Return(&[]taskagent.TaskAgentQueue{
			{Id: converter.Int(70), Pool: &taskagent.TaskAgentPoolReference{Id: converter.Int(99)}},
			{Id: converter.Int(71), Pool: &taskagent.TaskAgentPoolReference{Id: converter.Int(6)}},
		}, nil)
		resp, got := importState(t, h, elasticPoolTestProjectID+"/6")
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, elasticPoolTestProjectID, got.ProjectID.ValueString())
		assert.Equal(t, int64(71), got.AgentQueueID.ValueInt64())
	})
	t.Run("a malformed id is refused", func(t *testing.T) {
		h := newElasticPoolHarness(t)
		for _, id := range []string{"not-a-uuid/6", "a/b/c", "/6", ""} {
			resp, _ := importState(t, h, id)
			assert.True(t, resp.Diagnostics.HasError(), "id %q", id)
		}
	})
	t.Run("an unknown pool is an error", func(t *testing.T) {
		h := newElasticPoolHarness(t)
		h.elastc.EXPECT().GetElasticPool(gomock.Any(), gomock.Any()).Return(nil, elasticPoolNotFound())
		resp, _ := importState(t, h, "6")
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestUnitElasticPool_CreateOnlyAttributesForceReplacement(t *testing.T) {
	h := newElasticPoolHarness(t)
	ctx := context.Background()

	project := h.schema.Schema.Attributes["project_id"]
	var stringMods []planmodifier.String
	stringMods = append(stringMods, project.(interface {
		StringPlanModifiers() []planmodifier.String
	}).StringPlanModifiers()...)
	var resp planmodifier.StringResponse
	for _, mod := range stringMods {
		mod.PlanModifyString(ctx, planmodifier.StringRequest{
			ConfigValue: types.StringValue(elasticPoolTestProjectID),
			PlanValue:   types.StringValue(elasticPoolTestProjectID),
			StateValue:  types.StringValue(""),
			State:       h.raw(t, elasticPoolPlanModel("p")),
			Plan:        h.plan(t, elasticPoolPlanModel("p")),
		}, &resp)
	}
	assert.True(t, resp.RequiresReplace, "changing project_id would otherwise be a silent no-op")

	authorize := h.schema.Schema.Attributes["authorize_all_pipelines"]
	var boolResp planmodifier.BoolResponse
	for _, mod := range authorize.(interface {
		BoolPlanModifiers() []planmodifier.Bool
	}).BoolPlanModifiers() {
		mod.PlanModifyBool(ctx, planmodifier.BoolRequest{
			ConfigValue: types.BoolValue(true),
			PlanValue:   types.BoolValue(true),
			StateValue:  types.BoolValue(false),
			State:       h.raw(t, elasticPoolPlanModel("p")),
			Plan:        h.plan(t, elasticPoolPlanModel("p")),
		}, &boolResp)
	}
	assert.True(t, boolResp.RequiresReplace)
}

func TestUnitElasticPool_Validators(t *testing.T) {
	attrs := elasticPoolResourceAttributes()
	validateString := func(attrName, value string) bool {
		a := attrs[attrName]
		var vs []validator.String
		switch s := a.(type) {
		case interface{ StringValidators() []validator.String }:
			vs = s.StringValidators()
		}
		require.NotEmpty(t, vs, "%s has no validator", attrName)
		failed := false
		for _, v := range vs {
			var resp validator.StringResponse
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, &resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return failed
	}
	validateInt := func(attrName string, value int64) bool {
		a := attrs[attrName]
		vs := a.(interface{ Int64Validators() []validator.Int64 }).Int64Validators()
		require.NotEmpty(t, vs, "%s has no validator", attrName)
		failed := false
		for _, v := range vs {
			var resp validator.Int64Response
			v.ValidateInt64(context.Background(), validator.Int64Request{ConfigValue: types.Int64Value(value)}, &resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return failed
	}

	t.Run("name", func(t *testing.T) {
		assert.False(t, validateString("name", "pool"))
		assert.True(t, validateString("name", ""))
		assert.True(t, validateString("name", "   \t"))
	})
	for _, attrName := range []string{"service_endpoint_id", "service_endpoint_scope"} {
		t.Run(attrName, func(t *testing.T) {
			assert.False(t, validateString(attrName, elasticPoolTestEndpointID))
			assert.True(t, validateString(attrName, "not-a-uuid"))
			assert.True(t, validateString(attrName, ""))
		})
	}
	for _, attrName := range []string{"desired_idle", "max_capacity", "time_to_live_minutes", "max_saved_node_count"} {
		t.Run(attrName, func(t *testing.T) {
			assert.False(t, validateInt(attrName, 0))
			assert.False(t, validateInt(attrName, 12))
			assert.True(t, validateInt(attrName, -1))
		})
	}
	t.Run("os_type", func(t *testing.T) {
		assert.False(t, validateString("os_type", "windows"))
		assert.False(t, validateString("os_type", "linux"))
		assert.True(t, validateString("os_type", "macos"))
		assert.True(t, validateString("os_type", "Linux"))
	})
	t.Run("orchestration_type", func(t *testing.T) {
		assert.False(t, validateString("orchestration_type", "uniform"))
		assert.False(t, validateString("orchestration_type", "flexible"))
		assert.True(t, validateString("orchestration_type", "scaleset"))
	})
}

func TestUnitElasticPool_ValidatorsSkipUnknownAndNull(t *testing.T) {
	for _, val := range []types.String{types.StringUnknown(), types.StringNull()} {
		var resp validator.StringResponse
		elasticPoolUUID().ValidateString(context.Background(), validator.StringRequest{ConfigValue: val}, &resp)
		assert.False(t, resp.Diagnostics.HasError())
	}
}

func TestUnitElasticPool_ExpectationOnlyChecksWhatWasWritten(t *testing.T) {
	plan, cfg := elasticPoolPlanModel("n"), elasticPoolConfigModel("n")
	got := elasticPoolPlanModel("n")
	got.OsType = types.StringValue("windows")
	got.ServiceEndpointID = types.StringValue(elasticPoolTestEndpointID)

	assert.Empty(t, newElasticPoolExpectation(plan, cfg).mismatches(got), "an unset os_type is not expected back")

	cfg.OsType = types.StringValue("linux")
	assert.Equal(t, []string{`os_type is "windows", want "linux"`}, newElasticPoolExpectation(plan, cfg).mismatches(got))

	upper := plan
	upper.ServiceEndpointID = types.StringValue("AAAAAAAA-1111-1111-1111-111111111111")
	got.OsType = types.StringValue("linux")
	got.ServiceEndpointID = types.StringValue("aaaaaaaa-1111-1111-1111-111111111111")
	assert.Empty(t, newElasticPoolExpectation(upper, cfg).mismatches(got), "the service reports UUIDs in lower case")
}
