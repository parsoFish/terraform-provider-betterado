package taskagent

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/poolmaintenance"
)

// agentPoolMaintenanceDefinitionModel is the state model shared by the
// betterado_agent_pool_maintenance_definition resource and data source.
type agentPoolMaintenanceDefinitionModel struct {
	ID                               types.String `tfsdk:"id"`
	PoolID                           types.Int64  `tfsdk:"pool_id"`
	DefinitionID                     types.Int64  `tfsdk:"definition_id"`
	Enabled                          types.Bool   `tfsdk:"enabled"`
	JobTimeoutInMinutes              types.Int64  `tfsdk:"job_timeout_in_minutes"`
	MaxConcurrentAgentsPercentage    types.Int64  `tfsdk:"max_concurrent_agents_percentage"`
	WorkingDirectoryExpirationInDays types.Int64  `tfsdk:"working_directory_expiration_in_days"`
	NumberOfHistoryRecordsToKeep     types.Int64  `tfsdk:"number_of_history_records_to_keep"`
	DaysToBuild                      types.Set    `tfsdk:"days_to_build"`
	StartHours                       types.Int64  `tfsdk:"start_hours"`
	StartMinutes                     types.Int64  `tfsdk:"start_minutes"`
	TimeZoneID                       types.String `tfsdk:"time_zone_id"`
	ScheduleJobID                    types.String `tfsdk:"schedule_job_id"`
}

// agentPoolMaintenanceDefinitionID is the resource id: "<pool id>/<definition id>".
func agentPoolMaintenanceDefinitionID(poolID, definitionID int) string {
	return fmt.Sprintf("%d/%d", poolID, definitionID)
}

// parseAgentPoolMaintenanceDefinitionID splits an id built by
// agentPoolMaintenanceDefinitionID, rejecting anything else.
func parseAgentPoolMaintenanceDefinitionID(id string) (poolID, definitionID int, err error) {
	poolPart, definitionPart, ok := strings.Cut(id, "/")
	if !ok {
		return 0, 0, fmt.Errorf("expected \"<pool id>/<definition id>\", got %q", id)
	}
	poolID, err = strconv.Atoi(poolPart)
	if err != nil || poolID <= 0 {
		return 0, 0, fmt.Errorf("pool id %q in %q is not a positive integer", poolPart, id)
	}
	definitionID, err = strconv.Atoi(definitionPart)
	if err != nil || definitionID <= 0 {
		return 0, 0, fmt.Errorf("definition id %q in %q is not a positive integer", definitionPart, id)
	}
	return poolID, definitionID, nil
}

func agentPoolMaintenanceInt(value types.Int64) *int {
	if value.IsNull() || value.IsUnknown() {
		return nil
	}
	return converter.Int(int(value.ValueInt64()))
}

// toDefinition builds the API payload from the model. Attributes that are null
// or unknown are left out so the service applies its own default.
func (m agentPoolMaintenanceDefinitionModel) toDefinition(ctx context.Context) (*poolmaintenance.Definition, diag.Diagnostics) {
	var diags diag.Diagnostics
	definition := &poolmaintenance.Definition{
		JobTimeoutInMinutes:           agentPoolMaintenanceInt(m.JobTimeoutInMinutes),
		MaxConcurrentAgentsPercentage: agentPoolMaintenanceInt(m.MaxConcurrentAgentsPercentage),
	}
	if !m.Enabled.IsNull() && !m.Enabled.IsUnknown() {
		definition.Enabled = converter.Bool(m.Enabled.ValueBool())
	}
	if days := agentPoolMaintenanceInt(m.WorkingDirectoryExpirationInDays); days != nil {
		definition.Options = &poolmaintenance.Options{WorkingDirectoryExpirationInDays: days}
	}
	if keep := agentPoolMaintenanceInt(m.NumberOfHistoryRecordsToKeep); keep != nil {
		definition.RetentionPolicy = &poolmaintenance.RetentionPolicy{NumberOfHistoryRecordsToKeep: keep}
	}

	schedule := &poolmaintenance.Schedule{
		StartHours:   agentPoolMaintenanceInt(m.StartHours),
		StartMinutes: agentPoolMaintenanceInt(m.StartMinutes),
	}
	if !m.TimeZoneID.IsNull() && !m.TimeZoneID.IsUnknown() {
		schedule.TimeZoneId = converter.String(m.TimeZoneID.ValueString())
	}
	if !m.DaysToBuild.IsNull() && !m.DaysToBuild.IsUnknown() {
		var days []string
		diags.Append(m.DaysToBuild.ElementsAs(ctx, &days, false)...)
		flags, err := poolmaintenance.DaysFromNames(days)
		if err != nil {
			diags.AddAttributeError(path.Root("days_to_build"), "Invalid days_to_build", err.Error())
			return nil, diags
		}
		schedule.DaysToBuild = &flags
	}
	if schedule.StartHours != nil || schedule.StartMinutes != nil || schedule.TimeZoneId != nil || schedule.DaysToBuild != nil {
		definition.ScheduleSetting = schedule
	}
	return definition, diags
}

func agentPoolMaintenanceInt64(value *int) types.Int64 {
	if value == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*value))
}

// applyDefinition stores what the service reports into the model. Every
// attribute the service does not report becomes null, never a stale value.
func (m *agentPoolMaintenanceDefinitionModel) applyDefinition(poolID int, definition *poolmaintenance.Definition) diag.Diagnostics {
	var diags diag.Diagnostics
	if definition.Id == nil {
		diags.AddError("Incomplete maintenance definition", "the service returned a maintenance definition without an id")
		return diags
	}
	m.ID = types.StringValue(agentPoolMaintenanceDefinitionID(poolID, *definition.Id))
	m.PoolID = types.Int64Value(int64(poolID))
	m.DefinitionID = types.Int64Value(int64(*definition.Id))
	m.Enabled = types.BoolNull()
	if definition.Enabled != nil {
		m.Enabled = types.BoolValue(*definition.Enabled)
	}
	m.JobTimeoutInMinutes = agentPoolMaintenanceInt64(definition.JobTimeoutInMinutes)
	m.MaxConcurrentAgentsPercentage = agentPoolMaintenanceInt64(definition.MaxConcurrentAgentsPercentage)

	m.WorkingDirectoryExpirationInDays = types.Int64Null()
	if definition.Options != nil {
		m.WorkingDirectoryExpirationInDays = agentPoolMaintenanceInt64(definition.Options.WorkingDirectoryExpirationInDays)
	}
	m.NumberOfHistoryRecordsToKeep = types.Int64Null()
	if definition.RetentionPolicy != nil {
		m.NumberOfHistoryRecordsToKeep = agentPoolMaintenanceInt64(definition.RetentionPolicy.NumberOfHistoryRecordsToKeep)
	}

	m.DaysToBuild = types.SetNull(types.StringType)
	m.StartHours, m.StartMinutes = types.Int64Null(), types.Int64Null()
	m.TimeZoneID, m.ScheduleJobID = types.StringNull(), types.StringNull()
	if schedule := definition.ScheduleSetting; schedule != nil {
		if schedule.DaysToBuild != nil {
			days := schedule.DaysToBuild.Names()
			elements := make([]attr.Value, 0, len(days))
			for _, day := range days {
				elements = append(elements, types.StringValue(day))
			}
			set, setDiags := types.SetValue(types.StringType, elements)
			diags.Append(setDiags...)
			m.DaysToBuild = set
		}
		m.StartHours = agentPoolMaintenanceInt64(schedule.StartHours)
		m.StartMinutes = agentPoolMaintenanceInt64(schedule.StartMinutes)
		if schedule.TimeZoneId != nil {
			m.TimeZoneID = types.StringValue(*schedule.TimeZoneId)
		}
		if schedule.ScheduleJobId != nil {
			m.ScheduleJobID = types.StringValue(schedule.ScheduleJobId.String())
		}
	}
	return diags
}
