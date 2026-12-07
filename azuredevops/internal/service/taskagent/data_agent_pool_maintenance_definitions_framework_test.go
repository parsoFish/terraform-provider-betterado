//go:build all || taskagent_org_extras

package taskagent

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func agentPoolMaintenanceDefsConfig(poolID int64) agentPoolMaintenanceDefsDataModel {
	return agentPoolMaintenanceDefsDataModel{ID: types.StringNull(), PoolID: types.Int64Value(poolID)}
}

func newAgentPoolMaintenanceDefsUnderTest(f *orgExtrasFake) datasource.DataSource {
	return &agentPoolMaintenanceDefinitionsDataSource{client: orgExtrasAggregated(f)}
}

func TestUnitAgentPoolMaintenanceDefinitionsDataSource_Read(t *testing.T) {
	job := uuid.MustParse("0c1f1d2e-7b6a-4c19-9a40-3a2f6a9d5e10")
	days := taskagent.TaskAgentPoolMaintenanceScheduleDays("monday, friday")
	f := &orgExtrasFake{t: t, maintenanceDefs: func(_ context.Context, poolID int) ([]taskagent.TaskAgentPoolMaintenanceDefinition, error) {
		assert.Equal(t, 7, poolID)
		return []taskagent.TaskAgentPoolMaintenanceDefinition{
			{
				Id: converter.Int(3), Enabled: converter.Bool(true), JobTimeoutInMinutes: converter.Int(60),
				MaxConcurrentAgentsPercentage: converter.Int(25),
				Options:                       &taskagent.TaskAgentPoolMaintenanceOptions{WorkingDirectoryExpirationInDays: converter.Int(14)},
				RetentionPolicy:               &taskagent.TaskAgentPoolMaintenanceRetentionPolicy{NumberOfHistoryRecordsToKeep: converter.Int(5)},
				ScheduleSetting: &taskagent.TaskAgentPoolMaintenanceSchedule{
					DaysToBuild: &days, ScheduleJobId: &job, StartHours: converter.Int(3), StartMinutes: converter.Int(30),
					TimeZoneId: converter.String("UTC"),
				},
			},
			{Id: converter.Int(4)},
		}, nil
	}}

	resp, got := orgExtrasReadDataSource(t, newAgentPoolMaintenanceDefsUnderTest(f), agentPoolMaintenanceDefsConfig(7))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "7", got.ID.ValueString())
	require.Len(t, got.Definitions, 2)

	full := got.Definitions[0]
	assert.Equal(t, int64(3), full.ID.ValueInt64())
	assert.True(t, full.Enabled.ValueBool())
	assert.Equal(t, int64(60), full.JobTimeoutInMinutes.ValueInt64())
	assert.Equal(t, int64(25), full.MaxConcurrentAgentsPercentage.ValueInt64())
	require.NotNil(t, full.Options)
	assert.Equal(t, int64(14), full.Options.WorkingDirectoryExpirationInDays.ValueInt64())
	require.NotNil(t, full.RetentionPolicy)
	assert.Equal(t, int64(5), full.RetentionPolicy.NumberOfHistoryRecordsToKeep.ValueInt64())
	require.NotNil(t, full.ScheduleSetting)
	assert.Equal(t, "monday, friday", full.ScheduleSetting.DaysToBuild.ValueString())
	assert.Equal(t, job.String(), full.ScheduleSetting.ScheduleJobID.ValueString())
	assert.Equal(t, int64(30), full.ScheduleSetting.StartMinutes.ValueInt64())
	assert.Equal(t, "UTC", full.ScheduleSetting.TimeZoneID.ValueString())

	sparse := got.Definitions[1]
	assert.Nil(t, sparse.Options)
	assert.Nil(t, sparse.RetentionPolicy)
	assert.Nil(t, sparse.ScheduleSetting)
	assert.True(t, sparse.Enabled.IsNull())
}

func TestUnitAgentPoolMaintenanceDefinitionsDataSource_NoDefinitions(t *testing.T) {
	f := &orgExtrasFake{t: t, maintenanceDefs: func(context.Context, int) ([]taskagent.TaskAgentPoolMaintenanceDefinition, error) {
		return nil, nil
	}}
	resp, got := orgExtrasReadDataSource(t, newAgentPoolMaintenanceDefsUnderTest(f), agentPoolMaintenanceDefsConfig(1))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.NotNil(t, got.Definitions)
	assert.Empty(t, got.Definitions)
}

func TestUnitAgentPoolMaintenanceDefinitionsDataSource_ReadError(t *testing.T) {
	f := &orgExtrasFake{t: t, maintenanceDefs: func(context.Context, int) ([]taskagent.TaskAgentPoolMaintenanceDefinition, error) {
		return nil, errors.New("pool is gone")
	}}
	resp, _ := orgExtrasReadDataSource(t, newAgentPoolMaintenanceDefsUnderTest(f), agentPoolMaintenanceDefsConfig(9))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "pool is gone")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "pool 9")
}

func TestUnitAgentPoolMaintenanceDefinitionsDataSource_PoolIDValidator(t *testing.T) {
	ds := newAgentPoolMaintenanceDefsUnderTest(&orgExtrasFake{t: t})
	resp := datasource.SchemaResponse{}
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	attr, ok := resp.Schema.Attributes["pool_id"].(schema.Int64Attribute)
	require.True(t, ok)
	require.True(t, attr.IsRequired())

	for value, wantErr := range map[int64]bool{-1: true, 0: true, 1: false, 42: false} {
		var diags diag.Diagnostics
		for _, v := range attr.Int64Validators() {
			vr := &validator.Int64Response{}
			v.ValidateInt64(context.Background(), validator.Int64Request{Path: path.Root("pool_id"), ConfigValue: types.Int64Value(value)}, vr)
			diags.Append(vr.Diagnostics...)
		}
		assert.Equal(t, wantErr, diags.HasError(), "pool_id %d", value)
	}
}
