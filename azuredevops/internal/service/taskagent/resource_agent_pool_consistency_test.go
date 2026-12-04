//go:build all || resource_agent_pool

package taskagent

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// staleSource says which of the three separately indexed reads serves the old
// value, and for how many reads.
type staleSource struct {
	get, list, metadata int
}

// staleServer serves old values on the pool GET, the pool list and the
// metadata route for the first N reads of each, then the new ones, the way the
// service does after a write.
type staleServer struct {
	gets, lists, metaReads int
}

func (s *staleServer) install(h poolHarness, id int, old, fresh *taskagent.TaskAgentPool, oldMeta, freshMeta string, stale staleSource) {
	single := func(p *taskagent.TaskAgentPool) *taskagent.TaskAgentPool {
		c := *p
		c.AutoSize = nil
		return &c
	}
	h.mock.EXPECT().GetAgentPool(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, taskagent.GetAgentPoolArgs) (*taskagent.TaskAgentPool, error) {
			s.gets++
			if s.gets <= stale.get {
				return single(old), nil
			}
			return single(fresh), nil
		},
	).AnyTimes()
	h.mock.EXPECT().GetAgentPools(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, taskagent.GetAgentPoolsArgs) (*[]taskagent.TaskAgentPool, error) {
			s.lists++
			if s.lists <= stale.list {
				return &[]taskagent.TaskAgentPool{*old}, nil
			}
			return &[]taskagent.TaskAgentPool{*fresh}, nil
		},
	).AnyTimes()
	h.metadata.getFn = func(int) string {
		s.metaReads++
		if s.metaReads <= stale.metadata {
			return oldMeta
		}
		return freshMeta
	}
}

func fastSettle(h poolHarness) poolHarness {
	h.r.settleInterval = time.Millisecond
	h.r.settleTimeout = 2 * time.Second
	return h
}

func writtenPool(id int, name string) *taskagent.TaskAgentPool {
	p := apiPool(id, name)
	p.AutoSize = converter.Bool(false)
	p.Options = converter.ToPtr(taskagent.TaskAgentPoolOptions("singleUseAgents"))
	return p
}

func TestUnitAgentPool_Create_WaitsForAStaleReadToCatchUp(t *testing.T) {
	cases := map[string]staleSource{
		"pool GET serves the old pool":    {get: 2},
		"pool list serves the old pool":   {list: 2},
		"metadata route serves old value": {metadata: 2},
		"every read is stale":             {get: 2, list: 2, metadata: 2},
	}
	for name, stale := range cases {
		t.Run(name, func(t *testing.T) {
			h := fastSettle(newPoolHarness(t))
			fresh := writtenPool(21, "p")
			old := apiPool(21, "p") // defaults: auto_size true, options none
			srv := &staleServer{}
			srv.install(h, 21, old, fresh, "", "notes", stale)
			h.mock.EXPECT().AddAgentPool(gomock.Any(), gomock.Any()).Return(old, nil)

			m := baseModel("p")
			m.AutoSize = types.BoolValue(false)
			m.Options = types.StringValue("singleUseAgents")
			m.Metadata = types.StringValue("notes")

			resp, got := h.create(t, m)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.False(t, got.AutoSize.ValueBool(), "state carries the written auto_size, not the stale one")
			assert.Equal(t, "singleUseAgents", got.Options.ValueString())
			assert.Equal(t, "notes", got.Metadata.ValueString())
			assert.Greater(t, srv.gets, 1, "the read was repeated until it reflected the write")
		})
	}
}

func TestUnitAgentPool_Update_WaitsForAStaleReadToCatchUp(t *testing.T) {
	cases := map[string]staleSource{
		"name served stale":      {get: 2},
		"auto_size served stale": {list: 2},
		"metadata served stale":  {metadata: 2},
		"every read is stale":    {get: 3, list: 3, metadata: 3},
	}
	for name, stale := range cases {
		t.Run(name, func(t *testing.T) {
			h := fastSettle(newPoolHarness(t))
			old := apiPool(9, "before")
			old.AutoSize = converter.Bool(true)
			fresh := writtenPool(9, "after")
			srv := &staleServer{}
			srv.install(h, 9, old, fresh, "old notes", "new notes", stale)
			h.mock.EXPECT().UpdateAgentPool(gomock.Any(), gomock.Any()).Return(fresh, nil)

			state := baseModel("before")
			state.ID = types.StringValue("9")
			state.Metadata = types.StringValue("old notes")
			plan := baseModel("after")
			plan.ID = types.StringValue("9")
			plan.AutoSize = types.BoolValue(false)
			plan.Options = types.StringValue("singleUseAgents")
			plan.Metadata = types.StringValue("new notes")

			resp := &resource.UpdateResponse{State: h.state(t, state)}
			h.r.Update(context.Background(), resource.UpdateRequest{Plan: h.plan(t, plan), State: h.state(t, state)}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

			var got agentPoolModel
			require.False(t, resp.State.Get(context.Background(), &got).HasError())
			assert.Equal(t, "after", got.Name.ValueString())
			assert.False(t, got.AutoSize.ValueBool())
			assert.Equal(t, "singleUseAgents", got.Options.ValueString())
			assert.Equal(t, "new notes", got.Metadata.ValueString())
		})
	}
}

func TestUnitAgentPool_Update_RemovedMetadataWaitsForTheRouteToEmpty(t *testing.T) {
	h := fastSettle(newPoolHarness(t))
	pool := apiPool(9, "x")
	srv := &staleServer{}
	srv.install(h, 9, pool, pool, "old notes", "", staleSource{metadata: 2})
	h.mock.EXPECT().UpdateAgentPool(gomock.Any(), gomock.Any()).Return(pool, nil)

	state := baseModel("x")
	state.ID = types.StringValue("9")
	state.Metadata = types.StringValue("old notes")
	plan := baseModel("x")
	plan.ID = types.StringValue("9")
	plan.AutoSize = types.BoolValue(true)
	plan.Options = types.StringValue("none")

	resp := &resource.UpdateResponse{State: h.state(t, state)}
	h.r.Update(context.Background(), resource.UpdateRequest{Plan: h.plan(t, plan), State: h.state(t, state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got agentPoolModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.Metadata.IsNull(), "metadata is null once the route reads empty")
	assert.Equal(t, 3, srv.metaReads)
}

func TestUnitAgentPool_Update_TimesOutWhenTheReadNeverCatchesUp(t *testing.T) {
	h := newPoolHarness(t)
	h.r.settleInterval = time.Millisecond
	h.r.settleTimeout = 40 * time.Millisecond
	old := apiPool(9, "before")
	fresh := writtenPool(9, "after")
	srv := &staleServer{}
	srv.install(h, 9, old, fresh, "", "", staleSource{get: 1 << 30})
	h.mock.EXPECT().UpdateAgentPool(gomock.Any(), gomock.Any()).Return(fresh, nil)

	state := baseModel("before")
	state.ID = types.StringValue("9")
	plan := baseModel("after")
	plan.ID = types.StringValue("9")
	plan.AutoSize = types.BoolValue(false)
	plan.Options = types.StringValue("singleUseAgents")

	resp := &resource.UpdateResponse{State: h.state(t, state)}
	h.r.Update(context.Background(), resource.UpdateRequest{Plan: h.plan(t, plan), State: h.state(t, state)}, resp)
	require.True(t, resp.Diagnostics.HasError())
	detail := resp.Diagnostics.Errors()[0].Detail()
	assert.Contains(t, detail, "timed out")
	assert.Contains(t, detail, `name is "before", want "after"`)
	assert.Contains(t, detail, "options is")
}

func TestUnitAgentPool_Create_TimeoutKeepsThePoolInState(t *testing.T) {
	h := newPoolHarness(t)
	h.r.settleInterval = time.Millisecond
	h.r.settleTimeout = 40 * time.Millisecond
	old := apiPool(21, "p")
	fresh := writtenPool(21, "p")
	srv := &staleServer{}
	srv.install(h, 21, old, fresh, "", "", staleSource{list: 1 << 30})
	h.mock.EXPECT().AddAgentPool(gomock.Any(), gomock.Any()).Return(old, nil)

	m := baseModel("p")
	m.AutoSize = types.BoolValue(false)
	// Terraform hands Create a null state of the schema's type.
	resp := &resource.CreateResponse{State: tfsdk.State{
		Schema: h.schema.Schema,
		Raw:    tftypes.NewValue(h.schema.Schema.Type().TerraformType(context.Background()), nil),
	}}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: h.plan(t, m)}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "auto_size is")
	assert.Len(t, resp.Diagnostics.Errors(), 1, "keeping the id in state raises no second error")

	var id types.String
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	assert.Equal(t, "21", id.ValueString(), "the created pool is kept so a retry does not duplicate it")
}

func TestUnitAgentPool_Settle_StopsWithTheContext(t *testing.T) {
	h := newPoolHarness(t)
	h.r.settleInterval = time.Hour
	h.r.settleTimeout = time.Hour
	srv := &staleServer{}
	srv.install(h, 9, apiPool(9, "before"), apiPool(9, "after"), "", "", staleSource{get: 1 << 30})

	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(30 * time.Millisecond); cancel() }()

	m := baseModel("after")
	m.ID = types.StringValue("9")
	err := h.r.settle(ctx, &m, expectationFromPlan(m))
	require.Error(t, err)
	assert.ErrorIs(t, err, context.Canceled)
}

func TestUnitAgentPool_Settle_ReadErrorIsNotRetried(t *testing.T) {
	h := fastSettle(newPoolHarness(t))
	h.mock.EXPECT().GetAgentPool(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom")).Times(1)

	m := baseModel("x")
	m.ID = types.StringValue("9")
	err := h.r.settle(context.Background(), &m, expectationFromPlan(m))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "boom")
}

func TestUnitAgentPool_Settle_PoolNotVisibleYetIsRetried(t *testing.T) {
	h := fastSettle(newPoolHarness(t))
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}
	gomock.InOrder(
		h.mock.EXPECT().GetAgentPool(gomock.Any(), gomock.Any()).Return(nil, notFound),
		h.mock.EXPECT().GetAgentPool(gomock.Any(), gomock.Any()).Return(apiPool(9, "x"), nil),
	)
	h.mock.EXPECT().GetAgentPools(gomock.Any(), gomock.Any()).Return(&[]taskagent.TaskAgentPool{*apiPool(9, "x")}, nil).AnyTimes()

	m := baseModel("x")
	m.ID = types.StringValue("9")
	require.NoError(t, h.r.settle(context.Background(), &m, expectationFromPlan(m)))
	assert.Equal(t, "9", m.ID.ValueString())
}

func TestUnitAgentPool_Expectation_OnlyKnownPlanValuesAreChecked(t *testing.T) {
	plan := baseModel("p") // auto_size, options unknown; metadata null
	got := baseModel("p")
	got.AutoSize = types.BoolValue(true)
	got.Options = types.StringValue("none")
	assert.Empty(t, expectationFromPlan(plan).mismatches(got))

	got.Metadata = types.StringValue("left over")
	assert.Len(t, expectationFromPlan(plan).mismatches(got), 1)

	plan.Metadata = types.StringValue("")
	got.Metadata = types.StringNull()
	assert.Empty(t, expectationFromPlan(plan).mismatches(got), "empty and null metadata are the same pool state")
}
