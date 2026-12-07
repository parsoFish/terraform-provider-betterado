//go:build all || data_agents

package taskagent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func agentsNullConfig(poolID int64) agentsDataModel {
	return agentsDataModel{
		ID:                          types.StringNull(),
		PoolID:                      types.Int64Value(poolID),
		AgentName:                   types.StringNull(),
		IncludeCapabilities:         types.BoolNull(),
		IncludeAssignedRequest:      types.BoolNull(),
		IncludeLastCompletedRequest: types.BoolNull(),
		PropertyFilters:             types.ListNull(types.StringType),
		Demands:                     types.ListNull(types.StringType),
		Agents:                      types.ListNull(agentsItemObjectType()),
	}
}

func agentsReadWith(t *testing.T, mock *azdosdkmocks.MockTaskagentClient, cfg agentsDataModel) (*datasource.ReadResponse, agentsDataModel) {
	t.Helper()
	d := &AgentsDataSource{client: &client.AggregatedClient{TaskAgentClient: mock, Ctx: context.Background()}}
	schemaResp := datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)

	st := tfsdk.State{Schema: schemaResp.Schema}
	require.False(t, st.Set(context.Background(), cfg).HasError())
	config := tfsdk.Config{Schema: schemaResp.Schema, Raw: st.Raw}

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	d.Read(context.Background(), datasource.ReadRequest{Config: config}, resp)
	var got agentsDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func agentsAPIRequest() *taskagent.TaskAgentJobRequest {
	planID := uuid.MustParse("11111111-2222-3333-4444-555555555555")
	jobID := uuid.MustParse("66666666-7777-8888-9999-000000000000")
	queued := azuredevops.Time{Time: time.Date(2026, 7, 3, 1, 2, 3, 0, time.UTC)}
	result := taskagent.TaskResultValues.Succeeded
	reqID := uint64(77)
	return &taskagent.TaskAgentJobRequest{
		RequestId:  &reqID,
		JobName:    converter.String("build"),
		JobId:      &jobID,
		PlanId:     &planID,
		PlanType:   converter.String("Build"),
		Result:     &result,
		QueueTime:  &queued,
		Definition: &taskagent.TaskOrchestrationOwner{Id: converter.Int(5), Name: converter.String("Contoso Web CI")},
		Owner:      &taskagent.TaskOrchestrationOwner{Id: converter.Int(9), Name: converter.String("20260703.1")},
	}
}

func agentsAPIAgent() taskagent.TaskAgent {
	created := azuredevops.Time{Time: time.Date(2026, 1, 30, 6, 25, 58, 0, time.UTC)}
	status := taskagent.TaskAgentStatusValues.Offline
	sys := map[string]string{"Agent.Name": "Hosted Agent 1", "git": ""}
	usr := map[string]string{"team": "blue"}
	return taskagent.TaskAgent{
		Id:                 converter.Int(9),
		Name:               converter.String("Hosted Agent 1"),
		Version:            converter.String("5.282.0"),
		OsDescription:      converter.String("Linux"),
		Enabled:            converter.Bool(true),
		Status:             &status,
		ProvisioningState:  converter.String("Deallocated"),
		AccessPoint:        converter.String("https://example.invalid/agent"),
		MaxParallelism:     converter.Int(1),
		CreatedOn:          &created,
		SystemCapabilities: &sys,
		UserCapabilities:   &usr,
		Properties: map[string]interface{}{
			"$type":  "System.Collections.Hashtable",
			"Region": map[string]interface{}{"$type": "System.String", "$value": "westeurope"},
		},
		AssignedRequest:      agentsAPIRequest(),
		LastCompletedRequest: agentsAPIRequest(),
	}
}

func TestUnitAgentsDataSource_Read_AllArguments(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	list := []taskagent.TaskAgent{agentsAPIAgent()}
	mock.EXPECT().GetAgents(gomock.Any(), taskagent.GetAgentsArgs{
		PoolId:                      converter.Int(2),
		AgentName:                   converter.String("Hosted Agent 1"),
		IncludeCapabilities:         converter.Bool(true),
		IncludeAssignedRequest:      converter.Bool(true),
		IncludeLastCompletedRequest: converter.Bool(true),
		PropertyFilters:             &[]string{"Region"},
		Demands:                     &[]string{"git", "Agent.Name -equals Hosted Agent 1"},
	}).Return(&list, nil)

	cfg := agentsNullConfig(2)
	cfg.AgentName = types.StringValue("Hosted Agent 1")
	cfg.IncludeCapabilities = types.BoolValue(true)
	cfg.IncludeAssignedRequest = types.BoolValue(true)
	cfg.IncludeLastCompletedRequest = types.BoolValue(true)
	cfg.PropertyFilters = types.ListValueMust(types.StringType, []attr.Value{types.StringValue("Region")})
	cfg.Demands = types.ListValueMust(types.StringType, []attr.Value{types.StringValue("git"), types.StringValue("Agent.Name -equals Hosted Agent 1")})

	resp, got := agentsReadWith(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "2", got.ID.ValueString())
	require.Len(t, got.Agents.Elements(), 1)

	agent := got.Agents.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, int64(9), agent["id"].(types.Int64).ValueInt64())
	assert.Equal(t, "Hosted Agent 1", agent["name"].(types.String).ValueString())
	assert.Equal(t, "5.282.0", agent["version"].(types.String).ValueString())
	assert.Equal(t, "Linux", agent["os_description"].(types.String).ValueString())
	assert.True(t, agent["enabled"].(types.Bool).ValueBool())
	assert.Equal(t, "offline", agent["status"].(types.String).ValueString())
	assert.Equal(t, "Deallocated", agent["provisioning_state"].(types.String).ValueString())
	assert.Equal(t, int64(1), agent["max_parallelism"].(types.Int64).ValueInt64())
	assert.Equal(t, "2026-01-30T06:25:58Z", agent["created_on"].(types.String).ValueString())

	sys := agent["system_capabilities"].(types.Map).Elements()
	assert.Equal(t, types.StringValue("Hosted Agent 1"), sys["Agent.Name"])
	assert.Equal(t, types.StringValue("blue"), agent["user_capabilities"].(types.Map).Elements()["team"])
	assert.Equal(t, types.StringValue("westeurope"), agent["properties"].(types.Map).Elements()["Region"])
	assert.NotContains(t, agent["properties"].(types.Map).Elements(), "$type")

	for _, key := range []string{"assigned_request", "last_completed_request"} {
		req := agent[key].(types.Object).Attributes()
		assert.Equal(t, int64(77), req["request_id"].(types.Int64).ValueInt64(), key)
		assert.Equal(t, "build", req["job_name"].(types.String).ValueString(), key)
		assert.Equal(t, "11111111-2222-3333-4444-555555555555", req["plan_id"].(types.String).ValueString(), key)
		assert.Equal(t, "succeeded", req["result"].(types.String).ValueString(), key)
		assert.Equal(t, "2026-07-03T01:02:03Z", req["queue_time"].(types.String).ValueString(), key)
		assert.Equal(t, "Contoso Web CI", req["definition_name"].(types.String).ValueString(), key)
		assert.Equal(t, "20260703.1", req["owner_name"].(types.String).ValueString(), key)
		assert.True(t, req["finish_time"].(types.String).IsNull(), key)
	}
}

func TestUnitAgentsDataSource_Read_OnlyPoolIDSendsNoFilters(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	bare := taskagent.TaskAgent{Id: converter.Int(3), Name: converter.String("bare")}
	list := []taskagent.TaskAgent{bare}
	mock.EXPECT().GetAgents(gomock.Any(), taskagent.GetAgentsArgs{PoolId: converter.Int(7)}).Return(&list, nil)

	resp, got := agentsReadWith(t, mock, agentsNullConfig(7))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, got.Agents.Elements(), 1)
	agent := got.Agents.Elements()[0].(types.Object).Attributes()
	// Optional blocks the server did not return stay null rather than empty.
	assert.True(t, agent["system_capabilities"].(types.Map).IsNull())
	assert.True(t, agent["user_capabilities"].(types.Map).IsNull())
	assert.True(t, agent["assigned_request"].(types.Object).IsNull())
	assert.True(t, agent["last_completed_request"].(types.Object).IsNull())
	assert.True(t, agent["status"].(types.String).IsNull())
}

func TestUnitAgentsDataSource_Read_NoAgentsIsEmptyList(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	mock.EXPECT().GetAgents(gomock.Any(), gomock.Any()).Return(&[]taskagent.TaskAgent{}, nil)

	resp, got := agentsReadWith(t, mock, agentsNullConfig(7))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, got.Agents.IsNull())
	assert.Empty(t, got.Agents.Elements())
}

func TestUnitAgentsDataSource_Read_ErrorIsSurfaced(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	mock.EXPECT().GetAgents(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp, _ := agentsReadWith(t, mock, agentsNullConfig(7))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestUnitAgentsDataSource_Read_BadPropertyBagIsAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	agent := taskagent.TaskAgent{Id: converter.Int(3), Name: converter.String("bad"), Properties: "not-an-object"}
	mock.EXPECT().GetAgents(gomock.Any(), gomock.Any()).Return(&[]taskagent.TaskAgent{agent}, nil)

	resp, _ := agentsReadWith(t, mock, agentsNullConfig(7))
	require.True(t, resp.Diagnostics.HasError())
}

func TestUnitAgentsDataSource_Schema(t *testing.T) {
	d := &AgentsDataSource{}
	schemaResp := datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())
	attrs := schemaResp.Schema.Attributes
	assert.True(t, attrs["pool_id"].IsRequired())
	for _, name := range []string{"agent_name", "include_capabilities", "include_assigned_request", "include_last_completed_request", "property_filters", "demands"} {
		assert.True(t, attrs[name].IsOptional(), name)
		assert.False(t, attrs[name].IsComputed(), name)
	}
	assert.True(t, attrs["agents"].IsComputed())
	assert.True(t, attrs["id"].IsComputed())
}
