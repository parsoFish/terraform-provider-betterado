//go:build all || agent_queue

package taskagent

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func agentQueuesTestSchema(t *testing.T) datasource.SchemaResponse {
	t.Helper()
	var resp datasource.SchemaResponse
	NewAgentQueuesDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func agentQueuesTestModel() agentQueuesDataModel {
	return agentQueuesDataModel{
		ID:           types.StringNull(),
		ProjectID:    types.StringValue(testQueueProjectID.String()),
		QueueIDs:     types.SetNull(types.Int64Type),
		QueueNames:   types.SetNull(types.StringType),
		PoolIDs:      types.SetNull(types.Int64Type),
		ActionFilter: types.StringNull(),
	}
}

func agentQueuesTestInt64Set(vals ...int64) types.Set {
	elems := make([]types.Int64, 0, len(vals))
	for _, v := range vals {
		elems = append(elems, types.Int64Value(v))
	}
	s, _ := types.SetValueFrom(context.Background(), types.Int64Type, elems)
	return s
}

func agentQueuesTestStringSet(vals ...string) types.Set {
	elems := make([]string, 0, len(vals))
	elems = append(elems, vals...)
	s, _ := types.SetValueFrom(context.Background(), types.StringType, elems)
	return s
}

func agentQueuesTestConfig(t *testing.T, m agentQueuesDataModel) tfsdk.Config {
	t.Helper()
	s := agentQueuesTestSchema(t).Schema
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return tfsdk.Config{Schema: s, Raw: st.Raw}
}

func agentQueuesTestRead(t *testing.T, agent *azdosdkmocks.MockTaskagentClient, cfg agentQueuesDataModel) (*datasource.ReadResponse, agentQueuesDataModel) {
	t.Helper()
	d := &AgentQueuesDataSource{client: &client.AggregatedClient{TaskAgentClient: agent, Ctx: context.Background()}}
	s := agentQueuesTestSchema(t).Schema
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: agentQueuesTestConfig(t, cfg)}, resp)
	var state agentQueuesDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &state).HasError())
	}
	return resp, state
}

func agentQueuesTestQueue(id int, name string) taskagent.TaskAgentQueue {
	q := *queueAPI(name, id%2 == 0)
	q.Id = &id
	return q
}

func TestAgentQueuesDataSource_Schema(t *testing.T) {
	s := agentQueuesTestSchema(t).Schema
	assert.True(t, s.Attributes["project_id"].IsRequired())
	for _, name := range []string{"queue_ids", "queue_names", "pool_ids", "action_filter"} {
		a := s.Attributes[name]
		assert.True(t, a.IsOptional() && !a.IsComputed(), "%q must be Optional only", name)
	}
	assert.True(t, s.Attributes["queues"].IsComputed())
	assert.Zero(t, len(s.ValidateImplementation(context.Background())))
}

func TestAgentQueuesDataSource_Read_Unfiltered_ListsEveryQueueOrderedByID(t *testing.T) {
	ctrl := gomock.NewController(t)
	agent := azdosdkmocks.NewMockTaskagentClient(ctrl)
	agent.EXPECT().GetAgentQueues(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args taskagent.GetAgentQueuesArgs) (*[]taskagent.TaskAgentQueue, error) {
			assert.Equal(t, testQueueProjectID.String(), *args.Project)
			assert.Nil(t, args.QueueName)
			assert.Nil(t, args.ActionFilter)
			return &[]taskagent.TaskAgentQueue{agentQueuesTestQueue(30, "c"), agentQueuesTestQueue(10, "a")}, nil
		},
	)

	resp, state := agentQueuesTestRead(t, agent, agentQueuesTestModel())

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, testQueueProjectID.String(), state.ID.ValueString())
	require.Len(t, state.Queues, 2)
	first := state.Queues[0]
	assert.Equal(t, int64(10), first.ID.ValueInt64())
	assert.Equal(t, "a", first.Name.ValueString())
	assert.Equal(t, testQueueProjectID.String(), first.ProjectID.ValueString())
	assert.Equal(t, int64(12), first.AgentPoolID.ValueInt64())
	assert.Equal(t, "pool-a", first.PoolName.ValueString())
	assert.True(t, first.PoolIsHosted.ValueBool())
	assert.False(t, first.PoolIsLegacy.ValueBool())
	assert.Equal(t, "automation", first.PoolType.ValueString())
	assert.Equal(t, "none", first.PoolOptions.ValueString())
	assert.Equal(t, testQueuePoolScope.String(), first.PoolScope.ValueString())
	assert.Equal(t, int64(3), first.PoolSize.ValueInt64())
	assert.Equal(t, int64(30), state.Queues[1].ID.ValueInt64())
}

func TestAgentQueuesDataSource_Read_ByQueueIDs(t *testing.T) {
	ctrl := gomock.NewController(t)
	agent := azdosdkmocks.NewMockTaskagentClient(ctrl)
	agent.EXPECT().GetAgentQueuesByIds(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args taskagent.GetAgentQueuesByIdsArgs) (*[]taskagent.TaskAgentQueue, error) {
			assert.Equal(t, []int{5, 9}, *args.QueueIds)
			assert.Equal(t, testQueueProjectID.String(), *args.Project)
			assert.Nil(t, args.ActionFilter)
			return &[]taskagent.TaskAgentQueue{agentQueuesTestQueue(5, "five"), agentQueuesTestQueue(9, "nine")}, nil
		},
	)

	cfg := agentQueuesTestModel()
	cfg.QueueIDs = agentQueuesTestInt64Set(9, 5)
	resp, state := agentQueuesTestRead(t, agent, cfg)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, state.Queues, 2)
	assert.Equal(t, "five", state.Queues[0].Name.ValueString())
}

func TestAgentQueuesDataSource_Read_ByQueueNames(t *testing.T) {
	ctrl := gomock.NewController(t)
	agent := azdosdkmocks.NewMockTaskagentClient(ctrl)
	agent.EXPECT().GetAgentQueuesByNames(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args taskagent.GetAgentQueuesByNamesArgs) (*[]taskagent.TaskAgentQueue, error) {
			assert.Equal(t, []string{"alpha", "beta"}, *args.QueueNames)
			return &[]taskagent.TaskAgentQueue{agentQueuesTestQueue(1, "alpha")}, nil
		},
	)

	cfg := agentQueuesTestModel()
	cfg.QueueNames = agentQueuesTestStringSet("beta", "alpha")
	resp, state := agentQueuesTestRead(t, agent, cfg)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, state.Queues, 1)
}

func TestAgentQueuesDataSource_Read_ByPoolIDs(t *testing.T) {
	ctrl := gomock.NewController(t)
	agent := azdosdkmocks.NewMockTaskagentClient(ctrl)
	agent.EXPECT().GetAgentQueuesForPools(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args taskagent.GetAgentQueuesForPoolsArgs) (*[]taskagent.TaskAgentQueue, error) {
			assert.Equal(t, []int{1, 9}, *args.PoolIds)
			return &[]taskagent.TaskAgentQueue{agentQueuesTestQueue(2, "two")}, nil
		},
	)

	cfg := agentQueuesTestModel()
	cfg.PoolIDs = agentQueuesTestInt64Set(9, 1)
	resp, state := agentQueuesTestRead(t, agent, cfg)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, state.Queues, 1)
}

func TestAgentQueuesDataSource_Read_ActionFilterIsForwardedToEveryRoute(t *testing.T) {
	use := taskagent.TaskAgentQueueActionFilterValues.Use
	isUse := func(f *taskagent.TaskAgentQueueActionFilter) {
		require.NotNil(t, f)
		assert.Equal(t, use, *f)
	}
	empty := &[]taskagent.TaskAgentQueue{}

	cases := map[string]struct {
		configure func(*agentQueuesDataModel)
		expect    func(*azdosdkmocks.MockTaskagentClient)
	}{
		"list": {
			func(*agentQueuesDataModel) {},
			func(a *azdosdkmocks.MockTaskagentClient) {
				a.EXPECT().GetAgentQueues(gomock.Any(), gomock.Any()).DoAndReturn(
					func(_ context.Context, args taskagent.GetAgentQueuesArgs) (*[]taskagent.TaskAgentQueue, error) {
						isUse(args.ActionFilter)
						return empty, nil
					},
				)
			},
		},
		"ids": {
			func(m *agentQueuesDataModel) { m.QueueIDs = agentQueuesTestInt64Set(1) },
			func(a *azdosdkmocks.MockTaskagentClient) {
				a.EXPECT().GetAgentQueuesByIds(gomock.Any(), gomock.Any()).DoAndReturn(
					func(_ context.Context, args taskagent.GetAgentQueuesByIdsArgs) (*[]taskagent.TaskAgentQueue, error) {
						isUse(args.ActionFilter)
						return empty, nil
					},
				)
			},
		},
		"names": {
			func(m *agentQueuesDataModel) { m.QueueNames = agentQueuesTestStringSet("a") },
			func(a *azdosdkmocks.MockTaskagentClient) {
				a.EXPECT().GetAgentQueuesByNames(gomock.Any(), gomock.Any()).DoAndReturn(
					func(_ context.Context, args taskagent.GetAgentQueuesByNamesArgs) (*[]taskagent.TaskAgentQueue, error) {
						isUse(args.ActionFilter)
						return empty, nil
					},
				)
			},
		},
		"pools": {
			func(m *agentQueuesDataModel) { m.PoolIDs = agentQueuesTestInt64Set(1) },
			func(a *azdosdkmocks.MockTaskagentClient) {
				a.EXPECT().GetAgentQueuesForPools(gomock.Any(), gomock.Any()).DoAndReturn(
					func(_ context.Context, args taskagent.GetAgentQueuesForPoolsArgs) (*[]taskagent.TaskAgentQueue, error) {
						isUse(args.ActionFilter)
						return empty, nil
					},
				)
			},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			agent := azdosdkmocks.NewMockTaskagentClient(ctrl)
			tc.expect(agent)
			cfg := agentQueuesTestModel()
			cfg.ActionFilter = types.StringValue("use")
			tc.configure(&cfg)
			resp, state := agentQueuesTestRead(t, agent, cfg)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.NotNil(t, state.Queues)
			assert.Empty(t, state.Queues)
		})
	}
}

func TestAgentQueuesDataSource_Read_QueueWithoutPoolHasNullPoolAttributes(t *testing.T) {
	ctrl := gomock.NewController(t)
	agent := azdosdkmocks.NewMockTaskagentClient(ctrl)
	id := 4
	agent.EXPECT().GetAgentQueues(gomock.Any(), gomock.Any()).Return(
		&[]taskagent.TaskAgentQueue{{Id: &id, Name: converter.String("bare"), ProjectId: (*uuid.UUID)(nil)}}, nil,
	)

	resp, state := agentQueuesTestRead(t, agent, agentQueuesTestModel())

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, state.Queues, 1)
	q := state.Queues[0]
	assert.Equal(t, "bare", q.Name.ValueString())
	assert.True(t, q.ProjectID.IsNull())
	assert.True(t, q.AgentPoolID.IsNull())
	assert.True(t, q.PoolSize.IsNull())
}

func TestAgentQueuesDataSource_Read_ServiceErrorIsReturned(t *testing.T) {
	ctrl := gomock.NewController(t)
	agent := azdosdkmocks.NewMockTaskagentClient(ctrl)
	agent.EXPECT().GetAgentQueues(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp, _ := agentQueuesTestRead(t, agent, agentQueuesTestModel())

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestAgentQueuesDataSource_ConfigValidators_AtMostOneFilter(t *testing.T) {
	d := NewAgentQueuesDataSource().(*AgentQueuesDataSource)
	errorsFor := func(m agentQueuesDataModel) int {
		n := 0
		for _, v := range d.ConfigValidators(context.Background()) {
			resp := &datasource.ValidateConfigResponse{}
			v.ValidateDataSource(context.Background(), datasource.ValidateConfigRequest{Config: agentQueuesTestConfig(t, m)}, resp)
			n += len(resp.Diagnostics.Errors())
		}
		return n
	}

	none := agentQueuesTestModel()
	assert.Zero(t, errorsFor(none))

	ids := agentQueuesTestModel()
	ids.QueueIDs = agentQueuesTestInt64Set(1)
	assert.Zero(t, errorsFor(ids))

	idsAndAction := ids
	idsAndAction.ActionFilter = types.StringValue("manage")
	assert.Zero(t, errorsFor(idsAndAction), "action_filter combines with any one list filter")

	idsAndNames := ids
	idsAndNames.QueueNames = agentQueuesTestStringSet("a")
	assert.NotZero(t, errorsFor(idsAndNames))

	idsAndPools := ids
	idsAndPools.PoolIDs = agentQueuesTestInt64Set(2)
	assert.NotZero(t, errorsFor(idsAndPools))

	namesAndPools := agentQueuesTestModel()
	namesAndPools.QueueNames = agentQueuesTestStringSet("a")
	namesAndPools.PoolIDs = agentQueuesTestInt64Set(2)
	assert.NotZero(t, errorsFor(namesAndPools))
}

func TestAgentQueuesDataSource_AttributeValidators(t *testing.T) {
	s := agentQueuesTestSchema(t).Schema
	ctx := context.Background()

	validateString := func(attr string, value string) bool {
		a := s.Attributes[attr]
		for _, v := range a.(interface{ StringValidators() []validator.String }).StringValidators() {
			resp := &validator.StringResponse{}
			v.ValidateString(ctx, validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
			if resp.Diagnostics.HasError() {
				return false
			}
		}
		return true
	}
	for _, ok := range []string{"none", "manage", "use"} {
		assert.True(t, validateString("action_filter", ok), ok)
	}
	for _, bad := range []string{"", "Use", "admin", "use,manage"} {
		assert.False(t, validateString("action_filter", bad), bad)
	}

	validateSet := func(attr string, v types.Set) bool {
		resp := &validator.SetResponse{}
		for _, sv := range s.Attributes[attr].(interface{ SetValidators() []validator.Set }).SetValidators() {
			sv.ValidateSet(ctx, validator.SetRequest{ConfigValue: v}, resp)
		}
		return !resp.Diagnostics.HasError()
	}
	assert.True(t, validateSet("queue_ids", agentQueuesTestInt64Set(1, 2)))
	assert.False(t, validateSet("queue_ids", agentQueuesTestInt64Set()), "an empty id list is refused by the service")
	assert.True(t, validateSet("pool_ids", agentQueuesTestInt64Set(1)))
	assert.False(t, validateSet("pool_ids", agentQueuesTestInt64Set()))
	assert.True(t, validateSet("queue_names", agentQueuesTestStringSet("Contoso Web", "AdventureWorks")))
	assert.False(t, validateSet("queue_names", agentQueuesTestStringSet()))
	assert.False(t, validateSet("queue_names", agentQueuesTestStringSet("a,b")), "a comma would split the name")
	assert.False(t, validateSet("queue_names", agentQueuesTestStringSet("")))
}
