//go:build all || resource_agent_pool_maintenance_definition || data_agent_pool_maintenance_definition

package taskagent

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/poolmaintenance"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// poolMaintenanceFake is an in-memory poolmaintenance.Client. Its reads serve
// staleDefinition when set, to model the service's eventual consistency.
type poolMaintenanceFake struct {
	list            []poolmaintenance.Definition
	getResult       *poolmaintenance.Definition
	staleDefinition *poolmaintenance.Definition
	writeResult     *poolmaintenance.Definition
	err             error
	sent            *poolmaintenance.Definition
	sentPool        int
	sentDefinition  int
	deleted         bool
}

func (f *poolMaintenanceFake) ListMaintenanceDefinitions(_ context.Context, _ int) ([]poolmaintenance.Definition, error) {
	return f.list, f.err
}

func (f *poolMaintenanceFake) GetMaintenanceDefinition(_ context.Context, _, _ int) (*poolmaintenance.Definition, error) {
	if f.err != nil {
		return nil, f.err
	}
	if f.staleDefinition != nil {
		return f.staleDefinition, nil
	}
	return f.getResult, nil
}

func (f *poolMaintenanceFake) AddMaintenanceDefinition(_ context.Context, poolID int, d *poolmaintenance.Definition) (*poolmaintenance.Definition, error) {
	f.sent, f.sentPool = d, poolID
	return f.writeResult, f.err
}

func (f *poolMaintenanceFake) UpdateMaintenanceDefinition(_ context.Context, poolID, definitionID int, d *poolmaintenance.Definition) (*poolmaintenance.Definition, error) {
	f.sent, f.sentPool, f.sentDefinition = d, poolID, definitionID
	return f.writeResult, f.err
}

func (f *poolMaintenanceFake) DeleteMaintenanceDefinition(_ context.Context, poolID, definitionID int) error {
	f.sentPool, f.sentDefinition, f.deleted = poolID, definitionID, true
	return f.err
}

func poolMaintenanceNotFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}
}

// poolMaintenanceAPIDefinition is a fully populated definition as the service returns it.
func poolMaintenanceAPIDefinition(id int) *poolmaintenance.Definition {
	jobID := uuid.MustParse("11111111-2222-3333-4444-555555555555")
	return &poolmaintenance.Definition{
		Id:                            converter.Int(id),
		Enabled:                       converter.Bool(true),
		JobTimeoutInMinutes:           converter.Int(45),
		MaxConcurrentAgentsPercentage: converter.Int(25),
		Options:                       &poolmaintenance.Options{WorkingDirectoryExpirationInDays: converter.Int(7)},
		RetentionPolicy:               &poolmaintenance.RetentionPolicy{NumberOfHistoryRecordsToKeep: converter.Int(5)},
		ScheduleSetting: &poolmaintenance.Schedule{
			DaysToBuild:   converter.ToPtr(poolmaintenance.Monday | poolmaintenance.Friday),
			ScheduleJobId: &jobID,
			StartHours:    converter.Int(3),
			StartMinutes:  converter.Int(30),
			TimeZoneId:    converter.String("UTC"),
		},
	}
}

func poolMaintenanceDays(days ...string) types.Set {
	values := make([]attr.Value, 0, len(days))
	for _, day := range days {
		values = append(values, types.StringValue(day))
	}
	return types.SetValueMust(types.StringType, values)
}

// poolMaintenancePlan is a plan with only pool_id set; everything else unknown.
func poolMaintenancePlan(poolID int64) agentPoolMaintenanceDefinitionModel {
	return agentPoolMaintenanceDefinitionModel{
		ID: types.StringUnknown(), PoolID: types.Int64Value(poolID), DefinitionID: types.Int64Unknown(),
		Enabled: types.BoolUnknown(), JobTimeoutInMinutes: types.Int64Unknown(),
		MaxConcurrentAgentsPercentage: types.Int64Unknown(), WorkingDirectoryExpirationInDays: types.Int64Unknown(),
		NumberOfHistoryRecordsToKeep: types.Int64Unknown(), DaysToBuild: types.SetUnknown(types.StringType),
		StartHours: types.Int64Unknown(), StartMinutes: types.Int64Unknown(),
		TimeZoneID: types.StringUnknown(), ScheduleJobID: types.StringUnknown(),
	}
}

type poolMaintenanceHarness struct {
	r      *AgentPoolMaintenanceDefinitionResource
	fake   *poolMaintenanceFake
	schema resource.SchemaResponse
}

func newPoolMaintenanceHarness(t *testing.T) poolMaintenanceHarness {
	t.Helper()
	fake := &poolMaintenanceFake{}
	r := &AgentPoolMaintenanceDefinitionResource{maintenance: fake}
	sr := resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, &sr)
	require.False(t, sr.Diagnostics.HasError(), "%v", sr.Diagnostics)
	return poolMaintenanceHarness{r: r, fake: fake, schema: sr}
}

func (h poolMaintenanceHarness) raw(t *testing.T, m agentPoolMaintenanceDefinitionModel) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: h.schema.Schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return st
}

func (h poolMaintenanceHarness) create(t *testing.T, plan agentPoolMaintenanceDefinitionModel) (*resource.CreateResponse, agentPoolMaintenanceDefinitionModel) {
	t.Helper()
	raw := h.raw(t, plan)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: h.schema.Schema, Raw: raw.Raw}}, resp)
	var out agentPoolMaintenanceDefinitionModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func TestUnitPoolMaintenanceID(t *testing.T) {
	poolID, definitionID, err := parseAgentPoolMaintenanceDefinitionID("12/3")
	require.NoError(t, err)
	assert.Equal(t, 12, poolID)
	assert.Equal(t, 3, definitionID)
	assert.Equal(t, "12/3", agentPoolMaintenanceDefinitionID(12, 3))
	for _, bad := range []string{"", "12", "12/", "/3", "a/3", "12/b", "0/3", "12/-1", "12/3/4"} {
		_, _, err := parseAgentPoolMaintenanceDefinitionID(bad)
		assert.Error(t, err, bad)
	}
}

func TestUnitPoolMaintenanceValidators(t *testing.T) {
	r := &AgentPoolMaintenanceDefinitionResource{}
	sr := resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, &sr)
	require.False(t, sr.Schema.ValidateImplementation(context.Background()).HasError())

	validateInt := func(name string, value int64) bool {
		attribute := sr.Schema.Attributes[name].(schema.Int64Attribute)
		for _, v := range attribute.Validators {
			resp := &validator.Int64Response{}
			v.ValidateInt64(context.Background(), validator.Int64Request{ConfigValue: types.Int64Value(value)}, resp)
			if resp.Diagnostics.HasError() {
				return false
			}
		}
		return true
	}
	for name, bounds := range map[string][2]int64{
		"start_hours": {0, 23}, "start_minutes": {0, 59}, "max_concurrent_agents_percentage": {1, 100},
		"job_timeout_in_minutes": {1, 1440}, "working_directory_expiration_in_days": {1, 3650},
		"number_of_history_records_to_keep": {1, 1000}, "pool_id": {1, 1 << 30},
	} {
		assert.True(t, validateInt(name, bounds[0]), "%s accepts %d", name, bounds[0])
		assert.True(t, validateInt(name, bounds[1]), "%s accepts %d", name, bounds[1])
		assert.False(t, validateInt(name, bounds[0]-1), "%s rejects %d", name, bounds[0]-1)
		if name != "pool_id" {
			assert.False(t, validateInt(name, bounds[1]+1), "%s rejects %d", name, bounds[1]+1)
		}
	}

	validateDays := func(days ...string) bool {
		attribute := sr.Schema.Attributes["days_to_build"].(schema.SetAttribute)
		for _, v := range attribute.Validators {
			resp := &validator.SetResponse{}
			v.ValidateSet(context.Background(), validator.SetRequest{ConfigValue: poolMaintenanceDays(days...)}, resp)
			if resp.Diagnostics.HasError() {
				return false
			}
		}
		return true
	}
	assert.True(t, validateDays("monday", "sunday"))
	assert.True(t, validateDays())
	assert.False(t, validateDays("monday", "Funday"))
	assert.False(t, validateDays("all"), "the whole week is spelled out, not `all`")
}

func TestUnitPoolMaintenance_ToDefinition_OmitsUnknown(t *testing.T) {
	definition, diags := poolMaintenancePlan(9).toDefinition(context.Background())
	require.False(t, diags.HasError())
	assert.Equal(t, &poolmaintenance.Definition{}, definition)
}

func TestUnitPoolMaintenance_Create_SendsPlanAndTrustsTheWriteResponse(t *testing.T) {
	h := newPoolMaintenanceHarness(t)
	plan := poolMaintenancePlan(9)
	plan.Enabled = types.BoolValue(true)
	plan.JobTimeoutInMinutes = types.Int64Value(45)
	plan.WorkingDirectoryExpirationInDays = types.Int64Value(7)
	plan.DaysToBuild = poolMaintenanceDays("friday", "monday")
	plan.StartHours = types.Int64Value(3)

	h.fake.writeResult = poolMaintenanceAPIDefinition(4)
	// A read straight after the write still serves the old definition.
	h.fake.staleDefinition = &poolmaintenance.Definition{Id: converter.Int(4), Enabled: converter.Bool(false)}

	resp, got := h.create(t, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	sent := h.fake.sent
	assert.Equal(t, 9, h.fake.sentPool)
	assert.True(t, *sent.Enabled)
	assert.Equal(t, 45, *sent.JobTimeoutInMinutes)
	assert.Nil(t, sent.MaxConcurrentAgentsPercentage, "unset values are left to the service")
	assert.Equal(t, 7, *sent.Options.WorkingDirectoryExpirationInDays)
	assert.Nil(t, sent.RetentionPolicy)
	assert.Equal(t, poolmaintenance.Monday|poolmaintenance.Friday, *sent.ScheduleSetting.DaysToBuild)
	assert.Equal(t, 3, *sent.ScheduleSetting.StartHours)
	assert.Nil(t, sent.ScheduleSetting.StartMinutes)

	assert.Equal(t, "9/4", got.ID.ValueString())
	assert.Equal(t, int64(4), got.DefinitionID.ValueInt64())
	assert.True(t, got.Enabled.ValueBool(), "state comes from the write response, not the stale read")
	assert.Equal(t, int64(25), got.MaxConcurrentAgentsPercentage.ValueInt64())
	assert.Equal(t, int64(5), got.NumberOfHistoryRecordsToKeep.ValueInt64())
	assert.True(t, got.DaysToBuild.Equal(poolMaintenanceDays("monday", "friday")))
	assert.Equal(t, int64(30), got.StartMinutes.ValueInt64())
	assert.Equal(t, "UTC", got.TimeZoneID.ValueString())
	assert.Equal(t, "11111111-2222-3333-4444-555555555555", got.ScheduleJobID.ValueString())
}

func TestUnitPoolMaintenance_Create_Errors(t *testing.T) {
	h := newPoolMaintenanceHarness(t)
	h.fake.err = errors.New("boom")
	resp, _ := h.create(t, poolMaintenancePlan(9))
	assert.True(t, resp.Diagnostics.HasError())

	h = newPoolMaintenanceHarness(t)
	h.fake.writeResult = &poolmaintenance.Definition{Enabled: converter.Bool(true)}
	resp, _ = h.create(t, poolMaintenancePlan(9))
	assert.True(t, resp.Diagnostics.HasError(), "a response without an id is refused")
}

func TestUnitPoolMaintenance_Update_SendsFullDefinitionAndTrustsTheWriteResponse(t *testing.T) {
	h := newPoolMaintenanceHarness(t)
	var current agentPoolMaintenanceDefinitionModel
	require.False(t, current.applyDefinition(9, poolMaintenanceAPIDefinition(4)).HasError())

	plan := current
	plan.JobTimeoutInMinutes = types.Int64Value(60)
	updated := poolMaintenanceAPIDefinition(4)
	updated.JobTimeoutInMinutes = converter.Int(60)
	h.fake.writeResult = updated
	h.fake.staleDefinition = poolMaintenanceAPIDefinition(4) // still the old timeout

	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
	planRaw := h.raw(t, plan)
	h.r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: h.schema.Schema, Raw: planRaw.Raw},
		State: h.raw(t, current),
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, 9, h.fake.sentPool)
	assert.Equal(t, 4, h.fake.sentDefinition)
	assert.Equal(t, 4, *h.fake.sent.Id)
	assert.Equal(t, 60, *h.fake.sent.JobTimeoutInMinutes)
	assert.Equal(t, 25, *h.fake.sent.MaxConcurrentAgentsPercentage, "the full definition is sent")
	assert.Equal(t, poolmaintenance.Monday|poolmaintenance.Friday, *h.fake.sent.ScheduleSetting.DaysToBuild)

	var got agentPoolMaintenanceDefinitionModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(60), got.JobTimeoutInMinutes.ValueInt64(), "state comes from the write response, not the stale read")
}

func TestUnitPoolMaintenance_Read(t *testing.T) {
	cases := map[string]struct {
		err         error
		wantRemoved bool
		wantError   bool
	}{
		"found":      {},
		"gone":       {err: poolMaintenanceNotFound(), wantRemoved: true},
		"server err": {err: azuredevops.WrappedError{StatusCode: converter.Int(http.StatusInternalServerError)}, wantError: true},
		"other err":  {err: errors.New("network"), wantError: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			h := newPoolMaintenanceHarness(t)
			h.fake.getResult = poolMaintenanceAPIDefinition(4)
			h.fake.err = tc.err
			state := poolMaintenancePlan(9)
			state.ID = types.StringValue("9/4")
			resp := &resource.ReadResponse{State: h.raw(t, state)}
			h.r.Read(context.Background(), resource.ReadRequest{State: h.raw(t, state)}, resp)

			assert.Equal(t, tc.wantError, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			if tc.wantRemoved {
				assert.True(t, resp.State.Raw.IsNull(), "a definition deleted outside Terraform leaves the state")
			}
			if tc.err == nil {
				var got agentPoolMaintenanceDefinitionModel
				require.False(t, resp.State.Get(context.Background(), &got).HasError())
				assert.Equal(t, int64(45), got.JobTimeoutInMinutes.ValueInt64())
			}
		})
	}
}

func TestUnitPoolMaintenance_Read_InvalidID(t *testing.T) {
	h := newPoolMaintenanceHarness(t)
	state := poolMaintenancePlan(9)
	state.ID = types.StringValue("nonsense")
	resp := &resource.ReadResponse{State: h.raw(t, state)}
	h.r.Read(context.Background(), resource.ReadRequest{State: h.raw(t, state)}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestUnitPoolMaintenance_Delete(t *testing.T) {
	cases := map[string]struct {
		err       error
		wantError bool
	}{
		"deleted":    {},
		"already":    {err: poolMaintenanceNotFound()},
		"server err": {err: errors.New("boom"), wantError: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			h := newPoolMaintenanceHarness(t)
			h.fake.err = tc.err
			state := poolMaintenancePlan(9)
			state.ID = types.StringValue("9/4")
			resp := &resource.DeleteResponse{}
			h.r.Delete(context.Background(), resource.DeleteRequest{State: h.raw(t, state)}, resp)
			assert.Equal(t, tc.wantError, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.True(t, h.fake.deleted)
			assert.Equal(t, 9, h.fake.sentPool)
			assert.Equal(t, 4, h.fake.sentDefinition)
		})
	}
}

func TestUnitPoolMaintenance_ImportState(t *testing.T) {
	h := newPoolMaintenanceHarness(t)
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: h.schema.Schema, Raw: h.raw(t, poolMaintenancePlan(0)).Raw}}
	h.r.ImportState(context.Background(), resource.ImportStateRequest{ID: "9/4"}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got agentPoolMaintenanceDefinitionModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "9/4", got.ID.ValueString())
	assert.Equal(t, int64(9), got.PoolID.ValueInt64())
	assert.Equal(t, int64(4), got.DefinitionID.ValueInt64())

	bad := &resource.ImportStateResponse{State: tfsdk.State{Schema: h.schema.Schema, Raw: h.raw(t, poolMaintenancePlan(0)).Raw}}
	h.r.ImportState(context.Background(), resource.ImportStateRequest{ID: "4"}, bad)
	assert.True(t, bad.Diagnostics.HasError())
}

func TestUnitPoolMaintenance_Apply_NullsWhatTheServiceOmits(t *testing.T) {
	var got agentPoolMaintenanceDefinitionModel
	require.False(t, got.applyDefinition(9, &poolmaintenance.Definition{Id: converter.Int(4)}).HasError())
	assert.True(t, got.Enabled.IsNull())
	assert.True(t, got.DaysToBuild.IsNull())
	assert.True(t, got.StartHours.IsNull())
	assert.True(t, got.TimeZoneID.IsNull())
	assert.True(t, got.ScheduleJobID.IsNull())
	assert.True(t, got.WorkingDirectoryExpirationInDays.IsNull())
}

type poolMaintenanceDataHarness struct {
	d      *AgentPoolMaintenanceDefinitionDataSource
	fake   *poolMaintenanceFake
	schema datasource.SchemaResponse
}

func newPoolMaintenanceDataHarness(t *testing.T) poolMaintenanceDataHarness {
	t.Helper()
	fake := &poolMaintenanceFake{}
	d := &AgentPoolMaintenanceDefinitionDataSource{maintenance: fake}
	sr := datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sr)
	require.False(t, sr.Diagnostics.HasError(), "%v", sr.Diagnostics)
	require.False(t, sr.Schema.ValidateImplementation(context.Background()).HasError())
	return poolMaintenanceDataHarness{d: d, fake: fake, schema: sr}
}

func (h poolMaintenanceDataHarness) read(t *testing.T, poolID int64, definitionID types.Int64) (*datasource.ReadResponse, agentPoolMaintenanceDefinitionModel) {
	t.Helper()
	cfg := poolMaintenancePlan(poolID)
	cfg.ID, cfg.DefinitionID = types.StringNull(), definitionID
	cfg.Enabled, cfg.JobTimeoutInMinutes = types.BoolNull(), types.Int64Null()
	cfg.MaxConcurrentAgentsPercentage, cfg.WorkingDirectoryExpirationInDays = types.Int64Null(), types.Int64Null()
	cfg.NumberOfHistoryRecordsToKeep, cfg.DaysToBuild = types.Int64Null(), types.SetNull(types.StringType)
	cfg.StartHours, cfg.StartMinutes = types.Int64Null(), types.Int64Null()
	cfg.TimeZoneID, cfg.ScheduleJobID = types.StringNull(), types.StringNull()
	st := tfsdk.State{Schema: h.schema.Schema}
	require.False(t, st.Set(context.Background(), cfg).HasError())

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: h.schema.Schema}}
	h.d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: h.schema.Schema, Raw: st.Raw}}, resp)
	var got agentPoolMaintenanceDefinitionModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestUnitPoolMaintenanceDataSource_ByDefinitionID(t *testing.T) {
	h := newPoolMaintenanceDataHarness(t)
	h.fake.getResult = poolMaintenanceAPIDefinition(4)
	resp, got := h.read(t, 9, types.Int64Value(4))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "9/4", got.ID.ValueString())
	assert.Equal(t, int64(45), got.JobTimeoutInMinutes.ValueInt64())
	assert.True(t, got.DaysToBuild.Equal(poolMaintenanceDays("monday", "friday")))
}

func TestUnitPoolMaintenanceDataSource_SoleDefinitionOfPool(t *testing.T) {
	h := newPoolMaintenanceDataHarness(t)
	h.fake.list = []poolmaintenance.Definition{*poolMaintenanceAPIDefinition(4)}
	resp, got := h.read(t, 9, types.Int64Null())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, int64(4), got.DefinitionID.ValueInt64())
	assert.Equal(t, "9/4", got.ID.ValueString())
}

func TestUnitPoolMaintenanceDataSource_Failures(t *testing.T) {
	h := newPoolMaintenanceDataHarness(t)
	resp, _ := h.read(t, 9, types.Int64Null())
	assert.True(t, resp.Diagnostics.HasError(), "a pool without a definition is an error")

	h = newPoolMaintenanceDataHarness(t)
	h.fake.list = []poolmaintenance.Definition{*poolMaintenanceAPIDefinition(4), *poolMaintenanceAPIDefinition(5)}
	resp, _ = h.read(t, 9, types.Int64Null())
	assert.True(t, resp.Diagnostics.HasError(), "two definitions need a definition_id")

	h = newPoolMaintenanceDataHarness(t)
	h.fake.err = poolMaintenanceNotFound()
	resp, _ = h.read(t, 9, types.Int64Value(4))
	assert.True(t, resp.Diagnostics.HasError(), "a missing definition is an error, not an empty result")

	h = newPoolMaintenanceDataHarness(t)
	h.fake.err = errors.New("boom")
	resp, _ = h.read(t, 9, types.Int64Null())
	assert.True(t, resp.Diagnostics.HasError())
}
