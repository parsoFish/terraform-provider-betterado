//go:build all || agent_queue

package taskagent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinepermissions"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var (
	testQueueProjectID = uuid.MustParse("22222222-2222-2222-2222-222222222222")
	testQueuePoolScope = uuid.MustParse("33333333-3333-3333-3333-333333333333")
)

const testQueueID = 77

// ── fixtures ──────────────────────────────────────────────────────────────────

func queueResourceSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewAgentQueueResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func nullQueueModel() agentQueueModel {
	return agentQueueModel{
		ID: types.StringNull(), ProjectID: types.StringNull(), Name: types.StringNull(),
		AgentPoolID: types.Int64Null(), AuthorizePipelines: types.BoolNull(),
		PoolName: types.StringNull(), PoolIsHosted: types.BoolNull(), PoolIsLegacy: types.BoolNull(),
		PoolType: types.StringNull(), PoolOptions: types.StringNull(), PoolScope: types.StringNull(),
		PoolSize: types.Int64Null(),
	}
}

func queueRaw(t *testing.T, m agentQueueModel) tftypes.Value {
	t.Helper()
	s := queueResourceSchema(t).Schema
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan.Raw
}

func queueNullRaw(t *testing.T) tftypes.Value {
	s := queueResourceSchema(t).Schema
	return tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)
}

func newQueueResource(t *testing.T) (*AgentQueueResource, *azdosdkmocks.MockTaskagentClient, *azdosdkmocks.MockPipelinepermissionsClient) {
	t.Helper()
	fast := queueAuthorizationPollInterval
	queueAuthorizationPollInterval = time.Millisecond
	t.Cleanup(func() { queueAuthorizationPollInterval = fast })
	ctrl := gomock.NewController(t)
	agent := azdosdkmocks.NewMockTaskagentClient(ctrl)
	perms := azdosdkmocks.NewMockPipelinepermissionsClient(ctrl)
	return &AgentQueueResource{client: &client.AggregatedClient{
		TaskAgentClient: agent, PipelinePermissionsClient: perms, Ctx: context.Background(),
	}}, agent, perms
}

func queueAPI(name string, hosted bool) *taskagent.TaskAgentQueue {
	id := testQueueID
	poolID := 12
	poolType := taskagent.TaskAgentPoolTypeValues.Automation
	options := taskagent.TaskAgentPoolOptionsValues.None
	return &taskagent.TaskAgentQueue{
		Id:        &id,
		Name:      converter.String(name),
		ProjectId: &testQueueProjectID,
		Pool: &taskagent.TaskAgentPoolReference{
			Id: &poolID, Name: converter.String("pool-" + name), IsHosted: converter.Bool(hosted),
			IsLegacy: converter.Bool(false), PoolType: &poolType, Options: &options,
			Scope: &testQueuePoolScope, Size: converter.Int(3),
		},
	}
}

func permsAPI(allPipelines *bool) *pipelinepermissions.ResourcePipelinePermissions {
	out := &pipelinepermissions.ResourcePipelinePermissions{}
	if allPipelines != nil {
		out.AllPipelines = &pipelinepermissions.Permission{Authorized: allPipelines}
	}
	return out
}

func queueNotFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(404), Message: converter.String("not found")}
}

func runQueueCreate(t *testing.T, r *AgentQueueResource, plan agentQueueModel) (*resource.CreateResponse, agentQueueModel) {
	t.Helper()
	s := queueResourceSchema(t).Schema
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: queueNullRaw(t)}}
	// The configuration holds exactly what the user wrote: the plan minus computed-only values.
	cfg := plan
	if cfg.Name.IsUnknown() {
		cfg.Name = types.StringNull()
	}
	if cfg.AgentPoolID.IsUnknown() {
		cfg.AgentPoolID = types.Int64Null()
	}
	r.Create(context.Background(), resource.CreateRequest{
		Config: tfsdk.Config{Schema: s, Raw: queueRaw(t, cfg)},
		Plan:   tfsdk.Plan{Schema: s, Raw: queueRaw(t, plan)},
	}, resp)
	var state agentQueueModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &state).HasError())
	}
	return resp, state
}

func unknownComputedQueuePlan() agentQueueModel {
	m := nullQueueModel()
	m.ID = types.StringUnknown()
	m.ProjectID = types.StringValue(testQueueProjectID.String())
	m.AuthorizePipelines = types.BoolUnknown()
	m.PoolName, m.PoolType = types.StringUnknown(), types.StringUnknown()
	m.PoolOptions, m.PoolScope = types.StringUnknown(), types.StringUnknown()
	m.PoolIsHosted, m.PoolIsLegacy = types.BoolUnknown(), types.BoolUnknown()
	m.PoolSize = types.Int64Unknown()
	return m
}

// ── pool reference flattening ─────────────────────────────────────────────────

func TestFlattenQueuePool(t *testing.T) {
	t.Run("nil pool is all null", func(t *testing.T) {
		v := flattenQueuePool(nil)
		assert.True(t, v.ID.IsNull() && v.Name.IsNull() && v.IsHosted.IsNull() && v.IsLegacy.IsNull())
		assert.True(t, v.PoolType.IsNull() && v.Options.IsNull() && v.Scope.IsNull() && v.Size.IsNull())
	})
	t.Run("every field is carried over", func(t *testing.T) {
		v := flattenQueuePool(queueAPI("q", true).Pool)
		assert.Equal(t, int64(12), v.ID.ValueInt64())
		assert.Equal(t, "pool-q", v.Name.ValueString())
		assert.True(t, v.IsHosted.ValueBool())
		assert.False(t, v.IsLegacy.IsNull())
		assert.False(t, v.IsLegacy.ValueBool())
		assert.Equal(t, "automation", v.PoolType.ValueString())
		assert.Equal(t, "none", v.Options.ValueString())
		assert.Equal(t, testQueuePoolScope.String(), v.Scope.ValueString())
		assert.Equal(t, int64(3), v.Size.ValueInt64())
	})
	t.Run("an empty pool reference is all null", func(t *testing.T) {
		v := flattenQueuePool(&taskagent.TaskAgentPoolReference{})
		assert.True(t, v.ID.IsNull() && v.Name.IsNull() && v.Size.IsNull())
	})
}

// ── resource schema and validators ────────────────────────────────────────────

func TestAgentQueueResource_Schema_NewAttributes(t *testing.T) {
	attrs := queueResourceSchema(t).Schema.Attributes
	a := attrs["authorize_pipelines"]
	require.NotNil(t, a)
	assert.True(t, a.IsOptional())
	assert.True(t, a.IsComputed())
	for _, name := range []string{"pool_name", "pool_is_hosted", "pool_is_legacy", "pool_type", "pool_options", "pool_scope", "pool_size"} {
		a, ok := attrs[name]
		require.True(t, ok, "attribute %q must exist", name)
		assert.True(t, a.IsComputed(), "%q must be Computed", name)
		assert.False(t, a.IsOptional(), "%q must not be Optional", name)
		assert.False(t, a.IsRequired(), "%q must not be Required", name)
	}
}

func queueConfigErrors(t *testing.T, m agentQueueModel) []string {
	t.Helper()
	s := queueResourceSchema(t).Schema
	req := resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: s, Raw: queueRaw(t, m)}}
	var summaries []string
	for _, v := range NewAgentQueueResource().(*AgentQueueResource).ConfigValidators(context.Background()) {
		resp := &resource.ValidateConfigResponse{}
		v.ValidateResource(context.Background(), req, resp)
		for _, d := range resp.Diagnostics.Errors() {
			summaries = append(summaries, d.Summary())
		}
	}
	return summaries
}

func TestAgentQueueResource_ConfigValidators_NameXorPool(t *testing.T) {
	base := nullQueueModel()
	base.ProjectID = types.StringValue(testQueueProjectID.String())

	t.Run("name alone is valid", func(t *testing.T) {
		m := base
		m.Name = types.StringValue("q")
		assert.Empty(t, queueConfigErrors(t, m))
	})
	t.Run("agent_pool_id alone is valid", func(t *testing.T) {
		m := base
		m.AgentPoolID = types.Int64Value(5)
		assert.Empty(t, queueConfigErrors(t, m))
	})
	t.Run("an unknown agent_pool_id is deferred to apply", func(t *testing.T) {
		m := base
		m.AgentPoolID = types.Int64Unknown()
		assert.Empty(t, queueConfigErrors(t, m))
	})
	t.Run("both set is rejected at plan time", func(t *testing.T) {
		m := base
		m.Name = types.StringValue("q")
		m.AgentPoolID = types.Int64Value(5)
		assert.NotEmpty(t, queueConfigErrors(t, m))
	})
	t.Run("neither set is rejected at plan time", func(t *testing.T) {
		assert.NotEmpty(t, queueConfigErrors(t, base))
	})
}

// ── Create ────────────────────────────────────────────────────────────────────

func TestAgentQueueResource_Create_ByName_DefaultsToUnauthorized(t *testing.T) {
	r, agent, perms := newQueueResource(t)
	var got taskagent.AddAgentQueueArgs
	agent.EXPECT().AddAgentQueue(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.AddAgentQueueArgs) (*taskagent.TaskAgentQueue, error) {
			got = a
			return queueAPI("q", false), nil
		},
	).Times(1)
	agent.EXPECT().GetAgentQueue(gomock.Any(), gomock.Any()).Return(queueAPI("q", false), nil)
	perms.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(permsAPI(nil), nil)

	plan := unknownComputedQueuePlan()
	plan.Name = types.StringValue("q")
	plan.AgentPoolID = types.Int64Unknown()
	resp, state := runQueueCreate(t, r, plan)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, *got.AuthorizePipelines)
	assert.Equal(t, "q", *got.Queue.Name)
	assert.Nil(t, got.Queue.Pool, "a queue created by name must not reference a pool")
	assert.False(t, state.AuthorizePipelines.ValueBool())
	assert.Equal(t, "pool-q", state.PoolName.ValueString())
	assert.False(t, state.PoolIsHosted.ValueBool())
	assert.False(t, state.PoolIsLegacy.ValueBool())
	assert.Equal(t, "automation", state.PoolType.ValueString())
	assert.Equal(t, "none", state.PoolOptions.ValueString())
	assert.Equal(t, testQueuePoolScope.String(), state.PoolScope.ValueString())
	assert.Equal(t, int64(3), state.PoolSize.ValueInt64())
	assert.Equal(t, int64(12), state.AgentPoolID.ValueInt64())
}

func TestAgentQueueResource_Create_AuthorizePipelines_IsSentAndWaitedFor(t *testing.T) {
	r, agent, perms := newQueueResource(t)
	var got taskagent.AddAgentQueueArgs
	agent.EXPECT().AddAgentQueue(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.AddAgentQueueArgs) (*taskagent.TaskAgentQueue, error) {
			got = a
			return queueAPI("q", false), nil
		},
	).Times(1)
	agent.EXPECT().GetAgentQueue(gomock.Any(), gomock.Any()).Return(queueAPI("q", false), nil)
	// The permissions service lags once, then reports the authorization.
	gomock.InOrder(
		perms.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(permsAPI(converter.Bool(false)), nil),
		perms.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(permsAPI(converter.Bool(true)), nil).Times(2),
	)

	plan := unknownComputedQueuePlan()
	plan.Name = types.StringValue("q")
	plan.AgentPoolID = types.Int64Unknown()
	plan.AuthorizePipelines = types.BoolValue(true)
	resp, state := runQueueCreate(t, r, plan)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, *got.AuthorizePipelines)
	assert.True(t, state.AuthorizePipelines.ValueBool())
}

func TestAgentQueueResource_Create_ByPool_ResolvesPoolName(t *testing.T) {
	r, agent, perms := newQueueResource(t)
	poolName := "my-pool"
	agent.EXPECT().GetAgentPool(gomock.Any(), gomock.Any()).Return(&taskagent.TaskAgentPool{Name: &poolName}, nil)
	var got taskagent.AddAgentQueueArgs
	agent.EXPECT().AddAgentQueue(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.AddAgentQueueArgs) (*taskagent.TaskAgentQueue, error) {
			got = a
			return queueAPI(poolName, false), nil
		},
	).Times(1)
	agent.EXPECT().GetAgentQueue(gomock.Any(), gomock.Any()).Return(queueAPI(poolName, false), nil)
	perms.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(permsAPI(nil), nil)

	plan := unknownComputedQueuePlan()
	plan.Name = types.StringUnknown()
	plan.AgentPoolID = types.Int64Value(12)
	resp, state := runQueueCreate(t, r, plan)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, poolName, *got.Queue.Name)
	assert.Equal(t, 12, *got.Queue.Pool.Id)
	assert.Equal(t, poolName, state.Name.ValueString())
}

func TestAgentQueueResource_Create_NeitherNameNorPool_FailsBeforeAnyCall(t *testing.T) {
	// taskagent-pools-055: an empty queue name used to reach the API. The mocks have no
	// expectations, so any call fails the test.
	r, _, _ := newQueueResource(t)
	plan := unknownComputedQueuePlan()
	plan.Name = types.StringUnknown()
	plan.AgentPoolID = types.Int64Unknown()
	resp, _ := runQueueCreate(t, r, plan)

	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Missing agent queue name", resp.Diagnostics.Errors()[0].Summary())
	assert.True(t, resp.State.Raw.IsNull(), "nothing may be written to state")
}

func TestAgentQueueResource_Create_NameAndPoolID_FailsBeforeAnyCall(t *testing.T) {
	// taskagent-pools-054: with an unknown-at-plan agent_pool_id the plan-time validator
	// cannot see the conflict. Create must reject it instead of overwriting name.
	r, _, _ := newQueueResource(t)
	plan := unknownComputedQueuePlan()
	plan.Name = types.StringValue("mine")
	plan.AgentPoolID = types.Int64Value(12)
	resp, _ := runQueueCreate(t, r, plan)

	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Conflicting agent queue attributes", resp.Diagnostics.Errors()[0].Summary())
	assert.True(t, resp.State.Raw.IsNull(), "nothing may be written to state")
}

// ── Read / Update / Import ────────────────────────────────────────────────────

func existingQueueState() agentQueueModel {
	m := nullQueueModel()
	m.ID = types.StringValue("77")
	m.ProjectID = types.StringValue(testQueueProjectID.String())
	m.Name = types.StringValue("q")
	m.AgentPoolID = types.Int64Value(12)
	m.AuthorizePipelines = types.BoolValue(false)
	m.PoolName = types.StringValue("pool-q")
	return m
}

func TestAgentQueueResource_Read_TracksAuthorizationAndPool(t *testing.T) {
	r, agent, perms := newQueueResource(t)
	agent.EXPECT().GetAgentQueue(gomock.Any(), gomock.Any()).Return(queueAPI("q", true), nil)
	// Authorized outside this resource (for example by betterado_pipeline_authorization).
	perms.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(permsAPI(converter.Bool(true)), nil)

	s := queueResourceSchema(t).Schema
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: queueRaw(t, existingQueueState())}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: queueRaw(t, existingQueueState())}}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state agentQueueModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.True(t, state.AuthorizePipelines.ValueBool())
	assert.True(t, state.PoolIsHosted.ValueBool())
}

func TestAgentQueueResource_Read_QueueGone_RemovesResource(t *testing.T) {
	r, agent, _ := newQueueResource(t)
	agent.EXPECT().GetAgentQueue(gomock.Any(), gomock.Any()).Return(nil, queueNotFound())

	s := queueResourceSchema(t).Schema
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: queueRaw(t, existingQueueState())}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: queueRaw(t, existingQueueState())}}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull())
}

func TestAgentQueueResource_Read_PermissionsError_IsNotSwallowed(t *testing.T) {
	r, agent, perms := newQueueResource(t)
	agent.EXPECT().GetAgentQueue(gomock.Any(), gomock.Any()).Return(queueAPI("q", false), nil)
	perms.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	s := queueResourceSchema(t).Schema
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: queueRaw(t, existingQueueState())}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: queueRaw(t, existingQueueState())}}, resp)

	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Error reading agent queue authorization", resp.Diagnostics.Errors()[0].Summary())
}

func TestAgentQueueResource_Update_TogglesAuthorization(t *testing.T) {
	r, agent, perms := newQueueResource(t)
	var sent *pipelinepermissions.UpdatePipelinePermisionsForResourceArgs
	perms.EXPECT().UpdatePipelinePermisionsForResource(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a pipelinepermissions.UpdatePipelinePermisionsForResourceArgs) (*pipelinepermissions.ResourcePipelinePermissions, error) {
			sent = &a
			return permsAPI(converter.Bool(true)), nil
		},
	).Times(1)
	perms.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(permsAPI(converter.Bool(true)), nil).Times(2)
	agent.EXPECT().GetAgentQueue(gomock.Any(), gomock.Any()).Return(queueAPI("q", false), nil)

	plan := existingQueueState()
	plan.AuthorizePipelines = types.BoolValue(true)
	plan.PoolSize = types.Int64Unknown()

	s := queueResourceSchema(t).Schema
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: queueRaw(t, existingQueueState())}}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: s, Raw: queueRaw(t, plan)},
		State: tfsdk.State{Schema: s, Raw: queueRaw(t, existingQueueState())},
	}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.NotNil(t, sent)
	assert.Equal(t, "queue", *sent.ResourceType)
	assert.Equal(t, "77", *sent.ResourceId)
	assert.True(t, *sent.ResourceAuthorization.AllPipelines.Authorized)
	var state agentQueueModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.True(t, state.AuthorizePipelines.ValueBool())
	assert.False(t, state.PoolSize.IsUnknown(), "computed values must be known after Update")
}

func TestAgentQueueResource_Update_UnchangedAuthorization_WritesNothing(t *testing.T) {
	r, agent, perms := newQueueResource(t)
	// No UpdatePipelinePermisionsForResource expectation: a write fails the test.
	agent.EXPECT().GetAgentQueue(gomock.Any(), gomock.Any()).Return(queueAPI("q", false), nil)
	perms.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(permsAPI(converter.Bool(false)), nil)

	plan := existingQueueState()
	plan.PoolSize = types.Int64Unknown()
	s := queueResourceSchema(t).Schema
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: queueRaw(t, existingQueueState())}}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: s, Raw: queueRaw(t, plan)},
		State: tfsdk.State{Schema: s, Raw: queueRaw(t, existingQueueState())},
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestAgentQueueResource_Import_ReadsEverything(t *testing.T) {
	r, agent, perms := newQueueResource(t)
	agent.EXPECT().GetAgentQueue(gomock.Any(), gomock.Any()).Return(queueAPI("q", false), nil)
	perms.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(permsAPI(converter.Bool(true)), nil)

	s := queueResourceSchema(t).Schema
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: queueNullRaw(t)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: testQueueProjectID.String() + "/77"}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state agentQueueModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "77", state.ID.ValueString())
	assert.True(t, state.AuthorizePipelines.ValueBool())
	assert.Equal(t, "pool-q", state.PoolName.ValueString())
}

// ── data source ───────────────────────────────────────────────────────────────

func queueDataSchema(t *testing.T) datasource.SchemaResponse {
	t.Helper()
	var resp datasource.SchemaResponse
	NewAgentQueueDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func nullQueueDataModel() agentQueueDataModel {
	return agentQueueDataModel{
		ID: types.StringNull(), ProjectID: types.StringNull(), Name: types.StringNull(), QueueID: types.Int64Null(),
		AgentPoolID: types.Int64Null(), PoolName: types.StringNull(), PoolIsHosted: types.BoolNull(),
		PoolIsLegacy: types.BoolNull(), PoolType: types.StringNull(), PoolOptions: types.StringNull(),
		PoolScope: types.StringNull(), PoolSize: types.Int64Null(),
	}
}

func queueDataConfig(t *testing.T, m agentQueueDataModel) tfsdk.Config {
	t.Helper()
	s := queueDataSchema(t).Schema
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return tfsdk.Config{Schema: s, Raw: st.Raw}
}

func runQueueDataSource(t *testing.T, agent *azdosdkmocks.MockTaskagentClient, cfg agentQueueDataModel) (*datasource.ReadResponse, agentQueueDataModel) {
	t.Helper()
	d := &AgentQueueDataSource{client: &client.AggregatedClient{TaskAgentClient: agent, Ctx: context.Background()}}
	s := queueDataSchema(t).Schema
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: queueDataConfig(t, cfg)}, resp)
	var state agentQueueDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &state).HasError())
	}
	return resp, state
}

func TestAgentQueueDataSource_Schema(t *testing.T) {
	attrs := queueDataSchema(t).Schema.Attributes
	for _, name := range []string{"name", "queue_id"} {
		assert.True(t, attrs[name].IsOptional(), "%q must be Optional", name)
		assert.True(t, attrs[name].IsComputed(), "%q must be Computed", name)
	}
	assert.True(t, attrs["project_id"].IsRequired())
	for _, name := range []string{"pool_name", "pool_is_hosted", "pool_is_legacy", "pool_type", "pool_options", "pool_scope", "pool_size"} {
		a, ok := attrs[name]
		require.True(t, ok, "attribute %q must exist", name)
		assert.True(t, a.IsComputed() && !a.IsOptional(), "%q must be Computed only", name)
	}
}

func TestAgentQueueDataSource_ConfigValidators_ExactlyOneOfNameAndQueueID(t *testing.T) {
	d := NewAgentQueueDataSource().(*AgentQueueDataSource)
	errorsFor := func(m agentQueueDataModel) int {
		n := 0
		for _, v := range d.ConfigValidators(context.Background()) {
			resp := &datasource.ValidateConfigResponse{}
			v.ValidateDataSource(context.Background(), datasource.ValidateConfigRequest{Config: queueDataConfig(t, m)}, resp)
			n += len(resp.Diagnostics.Errors())
		}
		return n
	}
	base := nullQueueDataModel()
	base.ProjectID = types.StringValue(testQueueProjectID.String())

	byName := base
	byName.Name = types.StringValue("q")
	assert.Zero(t, errorsFor(byName))

	byID := base
	byID.QueueID = types.Int64Value(77)
	assert.Zero(t, errorsFor(byID))

	both := byName
	both.QueueID = types.Int64Value(77)
	assert.NotZero(t, errorsFor(both))
	assert.NotZero(t, errorsFor(base))
}

func TestAgentQueueDataSource_Read_ByName_ExposesPool(t *testing.T) {
	ctrl := gomock.NewController(t)
	agent := azdosdkmocks.NewMockTaskagentClient(ctrl)
	agent.EXPECT().GetAgentQueues(gomock.Any(), gomock.Any()).Return(&[]taskagent.TaskAgentQueue{*queueAPI("q", true)}, nil)

	cfg := nullQueueDataModel()
	cfg.ProjectID = types.StringValue(testQueueProjectID.String())
	cfg.Name = types.StringValue("q")
	resp, state := runQueueDataSource(t, agent, cfg)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "77", state.ID.ValueString())
	assert.Equal(t, int64(77), state.QueueID.ValueInt64())
	assert.Equal(t, int64(12), state.AgentPoolID.ValueInt64())
	assert.Equal(t, "pool-q", state.PoolName.ValueString())
	assert.True(t, state.PoolIsHosted.ValueBool())
	assert.False(t, state.PoolIsLegacy.ValueBool())
	assert.Equal(t, "automation", state.PoolType.ValueString())
	assert.Equal(t, "none", state.PoolOptions.ValueString())
	assert.Equal(t, testQueuePoolScope.String(), state.PoolScope.ValueString())
	assert.Equal(t, int64(3), state.PoolSize.ValueInt64())
}

func TestAgentQueueDataSource_Read_ByQueueID(t *testing.T) {
	ctrl := gomock.NewController(t)
	agent := azdosdkmocks.NewMockTaskagentClient(ctrl)
	var got taskagent.GetAgentQueueArgs
	agent.EXPECT().GetAgentQueue(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.GetAgentQueueArgs) (*taskagent.TaskAgentQueue, error) {
			got = a
			return queueAPI("q", false), nil
		},
	)

	cfg := nullQueueDataModel()
	cfg.ProjectID = types.StringValue(testQueueProjectID.String())
	cfg.QueueID = types.Int64Value(77)
	resp, state := runQueueDataSource(t, agent, cfg)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, 77, *got.QueueId)
	assert.Equal(t, "q", state.Name.ValueString())
	assert.Equal(t, "77", state.ID.ValueString())
}

func TestAgentQueueDataSource_Read_Errors(t *testing.T) {
	cfgByID := nullQueueDataModel()
	cfgByID.ProjectID = types.StringValue(testQueueProjectID.String())
	cfgByID.QueueID = types.Int64Value(77)
	cfgByName := nullQueueDataModel()
	cfgByName.ProjectID = types.StringValue(testQueueProjectID.String())
	cfgByName.Name = types.StringValue("q")

	t.Run("queue id not found", func(t *testing.T) {
		agent := azdosdkmocks.NewMockTaskagentClient(gomock.NewController(t))
		agent.EXPECT().GetAgentQueue(gomock.Any(), gomock.Any()).Return(nil, queueNotFound())
		resp, _ := runQueueDataSource(t, agent, cfgByID)
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Agent queue not found", resp.Diagnostics.Errors()[0].Summary())
	})
	t.Run("queue id other error is returned", func(t *testing.T) {
		agent := azdosdkmocks.NewMockTaskagentClient(gomock.NewController(t))
		agent.EXPECT().GetAgentQueue(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		resp, _ := runQueueDataSource(t, agent, cfgByID)
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Error reading agent queue", resp.Diagnostics.Errors()[0].Summary())
	})
	t.Run("name not found", func(t *testing.T) {
		agent := azdosdkmocks.NewMockTaskagentClient(gomock.NewController(t))
		agent.EXPECT().GetAgentQueues(gomock.Any(), gomock.Any()).Return(&[]taskagent.TaskAgentQueue{}, nil)
		resp, _ := runQueueDataSource(t, agent, cfgByName)
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Agent queue not found", resp.Diagnostics.Errors()[0].Summary())
	})
	t.Run("name matches several", func(t *testing.T) {
		agent := azdosdkmocks.NewMockTaskagentClient(gomock.NewController(t))
		agent.EXPECT().GetAgentQueues(gomock.Any(), gomock.Any()).
			Return(&[]taskagent.TaskAgentQueue{*queueAPI("q", false), *queueAPI("q", false)}, nil)
		resp, _ := runQueueDataSource(t, agent, cfgByName)
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Multiple agent queues found", resp.Diagnostics.Errors()[0].Summary())
	})
}
