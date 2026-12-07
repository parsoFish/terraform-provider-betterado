//go:build all || resource_agent || data_agent

package taskagent

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func poolAgentDataConfig(poolID int64, agentID types.Int64, name types.String) poolAgentDataModel {
	return poolAgentDataModel{
		ID: types.StringNull(), PoolID: types.Int64Value(poolID), AgentID: agentID, Name: name,
		Enabled: types.BoolNull(), MaxParallelism: types.Int64Null(),
		UserCapabilities: types.MapNull(types.StringType), SystemCapabilities: types.MapNull(types.StringType),
		Version: types.StringNull(), OsDescription: types.StringNull(),
		AuthorizationClientID: types.StringNull(), AuthorizationURL: types.StringNull(), AccessPoint: types.StringNull(),
		ProvisioningState: types.StringNull(), Status: types.StringNull(), StatusChangedOn: types.StringNull(),
		CreatedOn: types.StringNull(), PendingUpdate: types.ObjectNull(poolAgentPendingUpdateAttrTypes),
		Properties: types.MapNull(types.StringType),
	}
}

func readPoolAgentDataSource(t *testing.T, mock *azdosdkmocks.MockTaskagentClient, cfg poolAgentDataModel) (*datasource.ReadResponse, poolAgentDataModel) {
	t.Helper()
	d := &AgentDataSource{client: &client.AggregatedClient{TaskAgentClient: mock, Ctx: context.Background()}}
	schemaResp := datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
	require.False(t, schemaResp.Schema.ValidateImplementation(context.Background()).HasError())

	st := tfsdk.State{Schema: schemaResp.Schema}
	require.False(t, st.Set(context.Background(), cfg).HasError())
	config := tfsdk.Config{Schema: schemaResp.Schema, Raw: st.Raw}

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	d.Read(context.Background(), datasource.ReadRequest{Config: config}, resp)
	var got poolAgentDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestUnitAgentDataSource_ReadByID(t *testing.T) {
	mock := azdosdkmocks.NewMockTaskagentClient(gomock.NewController(t))
	agent := poolAgentAPI(9, "Hosted Agent 1")
	agent.UserCapabilities = &map[string]string{"team": "blue"}
	mock.EXPECT().GetAgent(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.GetAgentArgs) (*taskagent.TaskAgent, error) {
			assert.Equal(t, 2, *a.PoolId)
			assert.Equal(t, 9, *a.AgentId)
			assert.True(t, *a.IncludeCapabilities)
			return agent, nil
		},
	)

	resp, got := readPoolAgentDataSource(t, mock, poolAgentDataConfig(2, types.Int64Value(9), types.StringNull()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "2/9", got.ID.ValueString())
	assert.Equal(t, int64(9), got.AgentID.ValueInt64())
	assert.Equal(t, "Hosted Agent 1", got.Name.ValueString())
	assert.Equal(t, "blue", got.UserCapabilities.Elements()["team"].(types.String).ValueString())
	assert.Equal(t, "Hosted Agent 1", got.SystemCapabilities.Elements()["Agent.Name"].(types.String).ValueString(),
		"the data source reports every system capability, derived ones included")
	assert.Equal(t, "offline", got.Status.ValueString())
	assert.Equal(t, "2028e787-a9e8-4f7b-916e-99ec18dc93f2", got.AuthorizationClientID.ValueString())
	assert.True(t, got.PendingUpdate.IsNull())
}

func TestUnitAgentDataSource_ReadByName_MatchesTheExactNameOnly(t *testing.T) {
	mock := azdosdkmocks.NewMockTaskagentClient(gomock.NewController(t))
	// the service filters on a name prefix: only the exact name is the agent
	list := []taskagent.TaskAgent{*poolAgentAPI(1, "build-10"), *poolAgentAPI(2, "Build-1"), *poolAgentAPI(3, "build-1-extra")}
	mock.EXPECT().GetAgents(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.GetAgentsArgs) (*[]taskagent.TaskAgent, error) {
			assert.Equal(t, 7, *a.PoolId)
			assert.Equal(t, "build-1", *a.AgentName)
			assert.True(t, *a.IncludeCapabilities)
			return &list, nil
		},
	)

	resp, got := readPoolAgentDataSource(t, mock, poolAgentDataConfig(7, types.Int64Null(), types.StringValue("build-1")))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, int64(2), got.AgentID.ValueInt64())
	assert.Equal(t, "7/2", got.ID.ValueString())
}

func TestUnitAgentDataSource_Errors(t *testing.T) {
	two := []taskagent.TaskAgent{*poolAgentAPI(1, "dup"), *poolAgentAPI(2, "dup")}
	none := []taskagent.TaskAgent{*poolAgentAPI(1, "other")}
	cases := map[string]struct {
		setup   func(*azdosdkmocks.MockTaskagentClient)
		cfg     poolAgentDataModel
		summary string
	}{
		"id not found": {
			setup: func(m *azdosdkmocks.MockTaskagentClient) {
				m.EXPECT().GetAgent(gomock.Any(), gomock.Any()).Return(nil, poolAgentNotFound())
			},
			cfg:     poolAgentDataConfig(2, types.Int64Value(99), types.StringNull()),
			summary: "Agent not found",
		},
		"id read error": {
			setup: func(m *azdosdkmocks.MockTaskagentClient) {
				m.EXPECT().GetAgent(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
			},
			cfg:     poolAgentDataConfig(2, types.Int64Value(99), types.StringNull()),
			summary: "Error reading agent",
		},
		"id empty answer": {
			setup: func(m *azdosdkmocks.MockTaskagentClient) {
				m.EXPECT().GetAgent(gomock.Any(), gomock.Any()).Return(&taskagent.TaskAgent{}, nil)
			},
			cfg:     poolAgentDataConfig(2, types.Int64Value(99), types.StringNull()),
			summary: "Agent not found",
		},
		"name not found": {
			setup: func(m *azdosdkmocks.MockTaskagentClient) {
				m.EXPECT().GetAgents(gomock.Any(), gomock.Any()).Return(&none, nil)
			},
			cfg:     poolAgentDataConfig(2, types.Int64Null(), types.StringValue("missing")),
			summary: "Agent not found",
		},
		"name nil list": {
			setup: func(m *azdosdkmocks.MockTaskagentClient) {
				m.EXPECT().GetAgents(gomock.Any(), gomock.Any()).Return(nil, nil)
			},
			cfg:     poolAgentDataConfig(2, types.Int64Null(), types.StringValue("missing")),
			summary: "Agent not found",
		},
		"name ambiguous": {
			setup: func(m *azdosdkmocks.MockTaskagentClient) {
				m.EXPECT().GetAgents(gomock.Any(), gomock.Any()).Return(&two, nil)
			},
			cfg:     poolAgentDataConfig(2, types.Int64Null(), types.StringValue("dup")),
			summary: "Multiple agents found",
		},
		"name list error": {
			setup: func(m *azdosdkmocks.MockTaskagentClient) {
				m.EXPECT().GetAgents(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
			},
			cfg:     poolAgentDataConfig(2, types.Int64Null(), types.StringValue("x")),
			summary: "Error reading agents",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			mock := azdosdkmocks.NewMockTaskagentClient(gomock.NewController(t))
			tc.setup(mock)
			resp, _ := readPoolAgentDataSource(t, mock, tc.cfg)
			require.True(t, resp.Diagnostics.HasError())
			assert.Equal(t, tc.summary, resp.Diagnostics.Errors()[0].Summary())
		})
	}
}
