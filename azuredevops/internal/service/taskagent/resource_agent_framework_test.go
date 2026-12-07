//go:build all || resource_agent || data_agent

package taskagent

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// poolAgentFakeCapabilities is an in-memory agentcapabilities.Client.
type poolAgentFakeCapabilities struct {
	puts []map[string]string
	err  error
}

func (f *poolAgentFakeCapabilities) UpdateUserCapabilities(_ context.Context, _, _ int, caps map[string]string) (*taskagent.TaskAgent, error) {
	f.puts = append(f.puts, caps)
	return &taskagent.TaskAgent{}, f.err
}

type poolAgentHarness struct {
	r      *AgentResource
	mock   *azdosdkmocks.MockTaskagentClient
	caps   *poolAgentFakeCapabilities
	schema resource.SchemaResponse
}

func newPoolAgentHarness(t *testing.T) poolAgentHarness {
	t.Helper()
	mock := azdosdkmocks.NewMockTaskagentClient(gomock.NewController(t))
	caps := &poolAgentFakeCapabilities{}
	resp := resource.SchemaResponse{}
	NewAgentResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return poolAgentHarness{
		r: &AgentResource{
			client:         &client.AggregatedClient{TaskAgentClient: mock, AgentCapabilitiesClient: caps, Ctx: context.Background()},
			settleInterval: time.Millisecond,
			settleTimeout:  100 * time.Millisecond,
		},
		mock: mock, caps: caps, schema: resp,
	}
}

// poolAgentPlan is a model as the framework hands it over for a plan: unset
// computed attributes are unknown.
func poolAgentPlan(name string) poolAgentModel {
	return poolAgentModel{
		ID:                     types.StringUnknown(),
		PoolID:                 types.Int64Value(5),
		AgentID:                types.Int64Unknown(),
		Name:                   types.StringValue(name),
		Enabled:                types.BoolUnknown(),
		MaxParallelism:         types.Int64Unknown(),
		UserCapabilities:       types.MapUnknown(types.StringType),
		SystemCapabilities:     types.MapUnknown(types.StringType),
		Version:                types.StringValue("3.225.0"),
		OsDescription:          types.StringUnknown(),
		AuthorizationPublicKey: types.ObjectNull(poolAgentPublicKeyAttrTypes),
		AuthorizationClientID:  types.StringUnknown(),
		AuthorizationURL:       types.StringUnknown(),
		AccessPoint:            types.StringUnknown(),
		ProvisioningState:      types.StringUnknown(),
		Status:                 types.StringUnknown(),
		StatusChangedOn:        types.StringUnknown(),
		CreatedOn:              types.StringUnknown(),
		PendingUpdate:          types.ObjectUnknown(poolAgentPendingUpdateAttrTypes),
		Properties:             types.MapUnknown(types.StringType),
	}
}

func poolAgentStringMap(kv map[string]string) types.Map {
	values, _ := poolAgentStringsToMap(kv)
	return values
}

func poolAgentStringsToMap(kv map[string]string) (types.Map, error) {
	m, diags := types.MapValueFrom(context.Background(), types.StringType, kv)
	if diags.HasError() {
		return m, errors.New(diags.Errors()[0].Detail())
	}
	return m, nil
}

// poolAgentAPI is an agent as the service returns it.
func poolAgentAPI(id int, name string) *taskagent.TaskAgent {
	created := azuredevops.Time{Time: time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)}
	client := uuid.MustParse("2028e787-a9e8-4f7b-916e-99ec18dc93f2")
	status := taskagent.TaskAgentStatusValues.Offline
	return &taskagent.TaskAgent{
		Id:                &id,
		Name:              &name,
		Enabled:           converter.Bool(true),
		MaxParallelism:    converter.Int(1),
		Version:           converter.String("3.225.0"),
		OsDescription:     converter.String("Linux"),
		ProvisioningState: converter.String("Provisioned"),
		Status:            &status,
		CreatedOn:         &created,
		StatusChangedOn:   &created,
		Authorization:     &taskagent.TaskAgentAuthorization{ClientId: &client},
		UserCapabilities:  &map[string]string{},
		SystemCapabilities: &map[string]string{
			"Agent.Name":    name,
			"Agent.Version": "3.225.0",
		},
	}
}

func (h poolAgentHarness) plan(t *testing.T, m poolAgentModel) tfsdk.Plan {
	t.Helper()
	st := tfsdk.State{Schema: h.schema.Schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return tfsdk.Plan{Schema: h.schema.Schema, Raw: st.Raw}
}

func (h poolAgentHarness) state(t *testing.T, m poolAgentModel) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: h.schema.Schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return st
}

func (h poolAgentHarness) create(t *testing.T, m poolAgentModel) (*resource.CreateResponse, poolAgentModel) {
	t.Helper()
	// the framework hands over a null state of the schema's type
	resp := &resource.CreateResponse{State: tfsdk.State{
		Schema: h.schema.Schema,
		Raw:    tftypes.NewValue(h.schema.Schema.Type().TerraformType(context.Background()), nil),
	}}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: h.plan(t, m)}, resp)
	var out poolAgentModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func poolAgentNotFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}
}

func TestUnitAgent_Create_SendsAndReadsBackEveryField(t *testing.T) {
	h := newPoolAgentHarness(t)
	m := poolAgentPlan("build-1")
	m.Enabled = types.BoolValue(false)
	m.MaxParallelism = types.Int64Value(3)
	m.Version = types.StringValue("3.225.0")
	m.OsDescription = types.StringValue("Linux 6.1")
	m.UserCapabilities = poolAgentStringMap(map[string]string{"team": "blue"})
	m.SystemCapabilities = poolAgentStringMap(map[string]string{"Agent.OS": "Linux"})
	key, diags := types.ObjectValue(poolAgentPublicKeyAttrTypes, map[string]attr.Value{
		"exponent": types.StringValue("AQAB"), "modulus": types.StringValue("AQID"),
	})
	require.False(t, diags.HasError())
	m.AuthorizationPublicKey = key

	var added, patched *taskagent.TaskAgent
	// The service ignores enabled and maxParallelism on add and reports what it derived.
	created := poolAgentAPI(21, "build-1")
	h.mock.EXPECT().AddAgent(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.AddAgentArgs) (*taskagent.TaskAgent, error) {
			assert.Equal(t, 5, *a.PoolId)
			added = a.Agent
			return created, nil
		},
	)
	h.mock.EXPECT().UpdateAgent(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.UpdateAgentArgs) (*taskagent.TaskAgent, error) {
			assert.Equal(t, 21, *a.AgentId)
			patched = a.Agent
			return created, nil
		},
	)
	served := poolAgentAPI(21, "build-1")
	served.Enabled, served.MaxParallelism = converter.Bool(false), converter.Int(3)
	served.Version, served.OsDescription = converter.String("3.225.0"), converter.String("Linux 6.1")
	served.UserCapabilities = &map[string]string{"team": "blue"}
	served.SystemCapabilities = &map[string]string{"Agent.OS": "Linux", "Agent.Name": "build-1", "Agent.Version": "3.225.0"}
	served.Authorization.PublicKey = &taskagent.TaskAgentPublicKey{Exponent: &[]byte{1, 0, 1}, Modulus: &[]byte{1, 2, 3}}
	h.mock.EXPECT().GetAgent(gomock.Any(), gomock.Any()).Return(served, nil).AnyTimes()

	resp, got := h.create(t, m)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "build-1", *added.Name)
	assert.False(t, *added.Enabled)
	assert.Equal(t, 3, *added.MaxParallelism)
	assert.Equal(t, "3.225.0", *added.Version)
	assert.Equal(t, "Linux 6.1", *added.OsDescription)
	assert.Equal(t, map[string]string{"Agent.OS": "Linux"}, *added.SystemCapabilities)
	assert.Equal(t, []byte{1, 0, 1}, *added.Authorization.PublicKey.Exponent, "the key is sent decoded from base64")
	assert.Equal(t, []byte{1, 2, 3}, *added.Authorization.PublicKey.Modulus)
	assert.False(t, *patched.Enabled, "enabled is set by an update, the add ignores it")
	assert.Equal(t, 3, *patched.MaxParallelism)
	assert.Equal(t, []map[string]string{{"team": "blue"}}, h.caps.puts)

	assert.Equal(t, "5/21", got.ID.ValueString())
	assert.Equal(t, int64(21), got.AgentID.ValueInt64())
	assert.False(t, got.Enabled.ValueBool())
	assert.Equal(t, int64(3), got.MaxParallelism.ValueInt64())
	assert.Equal(t, "2028e787-a9e8-4f7b-916e-99ec18dc93f2", got.AuthorizationClientID.ValueString())
	assert.Equal(t, "2026-12-04T10:00:00Z", got.CreatedOn.ValueString())
	assert.Equal(t, "offline", got.Status.ValueString())
	assert.Equal(t, "Provisioned", got.ProvisioningState.ValueString())
	assert.True(t, got.AuthorizationURL.IsNull())
	assert.True(t, got.AccessPoint.IsNull())
	assert.True(t, got.PendingUpdate.IsNull())
	assert.Equal(t, map[string]attr.Value{"Agent.OS": types.StringValue("Linux")}, got.SystemCapabilities.Elements(),
		"the capabilities the service derives are not reported")
	assert.Equal(t, "AQAB", got.AuthorizationPublicKey.Attributes()["exponent"].(types.String).ValueString())
}

func TestUnitAgent_Create_OmitsUnsetOptionalFieldsAndSkipsExtraCalls(t *testing.T) {
	h := newPoolAgentHarness(t)
	created := poolAgentAPI(22, "plain")
	var added *taskagent.TaskAgent
	h.mock.EXPECT().AddAgent(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.AddAgentArgs) (*taskagent.TaskAgent, error) {
			added = a.Agent
			return created, nil
		},
	)
	h.mock.EXPECT().GetAgent(gomock.Any(), gomock.Any()).Return(created, nil).AnyTimes()

	resp, got := h.create(t, poolAgentPlan("plain"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Nil(t, added.Enabled)
	assert.Nil(t, added.MaxParallelism)
	assert.Nil(t, added.Authorization)
	assert.Nil(t, added.SystemCapabilities)
	assert.Empty(t, h.caps.puts, "no capabilities call when none is configured")
	assert.True(t, got.AuthorizationPublicKey.IsNull())
	assert.Empty(t, got.UserCapabilities.Elements())
	assert.False(t, got.UserCapabilities.IsNull())
}

func TestUnitAgent_Create_AddError(t *testing.T) {
	h := newPoolAgentHarness(t)
	h.mock.EXPECT().AddAgent(gomock.Any(), gomock.Any()).Return(nil, errors.New("pool is hosted"))

	resp, _ := h.create(t, poolAgentPlan("x"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "pool is hosted")
}

// A read straight after the write can still serve the old agent: the state is
// only set from a read that reflects what was written.
func TestUnitAgent_Create_StaleReadIsPolledUntilItReflectsTheWrite(t *testing.T) {
	h := newPoolAgentHarness(t)
	m := poolAgentPlan("fresh")
	m.UserCapabilities = poolAgentStringMap(map[string]string{"team": "blue"})

	created := poolAgentAPI(23, "fresh")
	h.mock.EXPECT().AddAgent(gomock.Any(), gomock.Any()).Return(created, nil)
	stale := poolAgentAPI(23, "fresh")
	fresh := poolAgentAPI(23, "fresh")
	fresh.UserCapabilities = &map[string]string{"team": "blue"}
	gomock.InOrder(
		h.mock.EXPECT().GetAgent(gomock.Any(), gomock.Any()).Return(stale, nil).Times(2),
		h.mock.EXPECT().GetAgent(gomock.Any(), gomock.Any()).Return(fresh, nil).AnyTimes(),
	)

	resp, got := h.create(t, m)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, map[string]attr.Value{"team": types.StringValue("blue")}, got.UserCapabilities.Elements())
}

func TestUnitAgent_Create_NeverReflectedWriteEndsInAnError(t *testing.T) {
	h := newPoolAgentHarness(t)
	m := poolAgentPlan("never")
	m.UserCapabilities = poolAgentStringMap(map[string]string{"team": "blue"})
	created := poolAgentAPI(24, "never")
	h.mock.EXPECT().AddAgent(gomock.Any(), gomock.Any()).Return(created, nil)
	h.mock.EXPECT().GetAgent(gomock.Any(), gomock.Any()).Return(created, nil).AnyTimes()

	resp, _ := h.create(t, m)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "user_capabilities")
	// the agent exists: its identity stays in state so the failed create is tainted
	var id types.String
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	assert.Equal(t, "5/24", id.ValueString())
}

func TestUnitAgent_Read(t *testing.T) {
	cases := map[string]struct {
		getErr      error
		wantRemoved bool
		wantError   bool
	}{
		"found":         {},
		"gone":          {getErr: poolAgentNotFound(), wantRemoved: true},
		"server error":  {getErr: errors.New("boom"), wantError: true},
		"forbidden not": {getErr: azuredevops.WrappedError{StatusCode: converter.Int(http.StatusForbidden)}, wantError: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			h := newPoolAgentHarness(t)
			prior := poolAgentPlan("r")
			prior.ID, prior.AgentID = types.StringValue("5/31"), types.Int64Value(31)
			if tc.getErr != nil {
				h.mock.EXPECT().GetAgent(gomock.Any(), gomock.Any()).Return(nil, tc.getErr)
			} else {
				h.mock.EXPECT().GetAgent(gomock.Any(), gomock.Any()).DoAndReturn(
					func(_ context.Context, a taskagent.GetAgentArgs) (*taskagent.TaskAgent, error) {
						assert.True(t, *a.IncludeCapabilities, "capabilities are only served on request")
						assert.Equal(t, []string{"*"}, *a.PropertyFilters)
						return poolAgentAPI(31, "r"), nil
					},
				)
			}
			resp := &resource.ReadResponse{State: h.state(t, prior)}
			h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)

			assert.Equal(t, tc.wantError, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			if tc.wantRemoved {
				assert.True(t, resp.State.Raw.IsNull(), "a 404 removes the agent from state")
			}
			if !tc.wantError && !tc.wantRemoved {
				var got poolAgentModel
				require.False(t, resp.State.Get(context.Background(), &got).HasError())
				assert.Equal(t, "r", got.Name.ValueString())
			}
		})
	}
}

func TestUnitAgent_Update_PatchesFieldsAndPutsChangedCapabilities(t *testing.T) {
	h := newPoolAgentHarness(t)
	state := poolAgentPlan("old")
	state.ID, state.AgentID = types.StringValue("5/41"), types.Int64Value(41)
	state.UserCapabilities = poolAgentStringMap(map[string]string{"team": "blue"})
	plan := state
	plan.Name = types.StringValue("new")
	plan.Enabled = types.BoolValue(false)
	plan.UserCapabilities = poolAgentStringMap(map[string]string{"team": "green"})

	var patched *taskagent.TaskAgent
	h.mock.EXPECT().UpdateAgent(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.UpdateAgentArgs) (*taskagent.TaskAgent, error) {
			assert.Equal(t, 5, *a.PoolId)
			assert.Equal(t, 41, *a.AgentId)
			patched = a.Agent
			return poolAgentAPI(41, "new"), nil
		},
	)
	served := poolAgentAPI(41, "new")
	served.Enabled = converter.Bool(false)
	served.UserCapabilities = &map[string]string{"team": "green"}
	// the first read is stale: the rename has not propagated yet
	gomock.InOrder(
		h.mock.EXPECT().GetAgent(gomock.Any(), gomock.Any()).Return(poolAgentAPI(41, "old"), nil),
		h.mock.EXPECT().GetAgent(gomock.Any(), gomock.Any()).Return(served, nil).AnyTimes(),
	)

	resp := &resource.UpdateResponse{State: h.state(t, state)}
	h.r.Update(context.Background(), resource.UpdateRequest{Plan: h.plan(t, plan), State: h.state(t, state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "new", *patched.Name)
	assert.False(t, *patched.Enabled)
	assert.Nil(t, patched.UserCapabilities, "user capabilities travel on their own route")
	assert.Nil(t, patched.Authorization)
	assert.Equal(t, []map[string]string{{"team": "green"}}, h.caps.puts)
	var got poolAgentModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "new", got.Name.ValueString(), "state never keeps the stale name")
}

func TestUnitAgent_Update_UnchangedCapabilitiesAreNotPut(t *testing.T) {
	h := newPoolAgentHarness(t)
	state := poolAgentPlan("same")
	state.ID, state.AgentID = types.StringValue("5/42"), types.Int64Value(42)
	state.UserCapabilities = poolAgentStringMap(map[string]string{"team": "blue"})
	plan := state
	plan.MaxParallelism = types.Int64Value(4)

	h.mock.EXPECT().UpdateAgent(gomock.Any(), gomock.Any()).Return(poolAgentAPI(42, "same"), nil)
	served := poolAgentAPI(42, "same")
	served.MaxParallelism = converter.Int(4)
	served.UserCapabilities = &map[string]string{"team": "blue"}
	h.mock.EXPECT().GetAgent(gomock.Any(), gomock.Any()).Return(served, nil).AnyTimes()

	resp := &resource.UpdateResponse{State: h.state(t, state)}
	h.r.Update(context.Background(), resource.UpdateRequest{Plan: h.plan(t, plan), State: h.state(t, state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, h.caps.puts)
}

func TestUnitAgent_Delete_WaitsUntilTheAgentIsGone(t *testing.T) {
	h := newPoolAgentHarness(t)
	state := poolAgentPlan("d")
	state.ID, state.AgentID = types.StringValue("5/51"), types.Int64Value(51)
	h.mock.EXPECT().DeleteAgent(gomock.Any(), taskagent.DeleteAgentArgs{PoolId: converter.Int(5), AgentId: converter.Int(51)}).Return(nil)
	gomock.InOrder(
		h.mock.EXPECT().GetAgent(gomock.Any(), gomock.Any()).Return(poolAgentAPI(51, "d"), nil).Times(2),
		h.mock.EXPECT().GetAgent(gomock.Any(), gomock.Any()).Return(nil, poolAgentNotFound()),
	)

	resp := &resource.DeleteResponse{State: h.state(t, state)}
	h.r.Delete(context.Background(), resource.DeleteRequest{State: h.state(t, state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestUnitAgent_Delete_StillServedAtTheDeadlineIsAnError(t *testing.T) {
	h := newPoolAgentHarness(t)
	state := poolAgentPlan("d")
	state.ID, state.AgentID = types.StringValue("5/52"), types.Int64Value(52)
	h.mock.EXPECT().DeleteAgent(gomock.Any(), gomock.Any()).Return(nil)
	h.mock.EXPECT().GetAgent(gomock.Any(), gomock.Any()).Return(poolAgentAPI(52, "d"), nil).AnyTimes()

	resp := &resource.DeleteResponse{State: h.state(t, state)}
	h.r.Delete(context.Background(), resource.DeleteRequest{State: h.state(t, state)}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "still served")
}

func TestUnitAgent_Delete_AlreadyGoneIsNotAnError(t *testing.T) {
	h := newPoolAgentHarness(t)
	state := poolAgentPlan("d")
	state.ID, state.AgentID = types.StringValue("5/53"), types.Int64Value(53)
	h.mock.EXPECT().DeleteAgent(gomock.Any(), gomock.Any()).Return(poolAgentNotFound())
	h.mock.EXPECT().GetAgent(gomock.Any(), gomock.Any()).Return(nil, poolAgentNotFound())

	resp := &resource.DeleteResponse{State: h.state(t, state)}
	h.r.Delete(context.Background(), resource.DeleteRequest{State: h.state(t, state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestUnitAgent_ImportState(t *testing.T) {
	t.Run("reads the agent", func(t *testing.T) {
		h := newPoolAgentHarness(t)
		h.mock.EXPECT().GetAgent(gomock.Any(), gomock.Any()).Return(poolAgentAPI(61, "imp"), nil)
		resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
		h.r.ImportState(context.Background(), resource.ImportStateRequest{ID: "5/61"}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got poolAgentModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, int64(5), got.PoolID.ValueInt64())
		assert.Equal(t, "5/61", got.ID.ValueString())
		assert.Equal(t, "imp", got.Name.ValueString())
	})
	t.Run("missing agent", func(t *testing.T) {
		h := newPoolAgentHarness(t)
		h.mock.EXPECT().GetAgent(gomock.Any(), gomock.Any()).Return(nil, poolAgentNotFound())
		resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
		h.r.ImportState(context.Background(), resource.ImportStateRequest{ID: "5/62"}, resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Agent not found", resp.Diagnostics.Errors()[0].Summary())
	})
	for _, id := range []string{"61", "a/1", "1/b", "1/2/3", "", "-1/2"} {
		t.Run("bad id "+id, func(t *testing.T) {
			h := newPoolAgentHarness(t)
			resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
			h.r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
			require.True(t, resp.Diagnostics.HasError())
			assert.Equal(t, "Invalid import ID", resp.Diagnostics.Errors()[0].Summary())
		})
	}
}
