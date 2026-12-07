package taskagent

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = (*agentPoolMaintenanceDefinitionsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*agentPoolMaintenanceDefinitionsDataSource)(nil)
)

// agentPoolMaintenanceDefinitionsDataSource is the data source for
// betterado_agent_pool_maintenance_definitions.
type agentPoolMaintenanceDefinitionsDataSource struct {
	client *client.AggregatedClient
}

// NewAgentPoolMaintenanceDefinitionsDataSource returns the data source for
// betterado_agent_pool_maintenance_definitions.
func NewAgentPoolMaintenanceDefinitionsDataSource() datasource.DataSource {
	return &agentPoolMaintenanceDefinitionsDataSource{}
}

type agentPoolMaintenanceDefsDataModel struct {
	ID          types.String                    `tfsdk:"id"`
	PoolID      types.Int64                     `tfsdk:"pool_id"`
	Definitions []agentPoolMaintenanceDefsModel `tfsdk:"definitions"`
}

type agentPoolMaintenanceDefsModel struct {
	ID                            types.Int64                     `tfsdk:"id"`
	Enabled                       types.Bool                      `tfsdk:"enabled"`
	JobTimeoutInMinutes           types.Int64                     `tfsdk:"job_timeout_in_minutes"`
	MaxConcurrentAgentsPercentage types.Int64                     `tfsdk:"max_concurrent_agents_percentage"`
	Options                       *agentPoolMaintenanceOptsModel  `tfsdk:"options"`
	RetentionPolicy               *agentPoolMaintenanceRetModel   `tfsdk:"retention_policy"`
	ScheduleSetting               *agentPoolMaintenanceSchedModel `tfsdk:"schedule_setting"`
}

type agentPoolMaintenanceOptsModel struct {
	WorkingDirectoryExpirationInDays types.Int64 `tfsdk:"working_directory_expiration_in_days"`
}

type agentPoolMaintenanceRetModel struct {
	NumberOfHistoryRecordsToKeep types.Int64 `tfsdk:"number_of_history_records_to_keep"`
}

type agentPoolMaintenanceSchedModel struct {
	DaysToBuild   types.String `tfsdk:"days_to_build"`
	ScheduleJobID types.String `tfsdk:"schedule_job_id"`
	StartHours    types.Int64  `tfsdk:"start_hours"`
	StartMinutes  types.Int64  `tfsdk:"start_minutes"`
	TimeZoneID    types.String `tfsdk:"time_zone_id"`
}

func (d *agentPoolMaintenanceDefinitionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_agent_pool_maintenance_definitions"
}

func (d *agentPoolMaintenanceDefinitionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the maintenance definitions of an agent pool.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The id of the data source: the id of the pool.",
			},
			"pool_id": schema.Int64Attribute{
				Required:    true,
				Description: "The id of the agent pool.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"definitions": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The maintenance definitions of the pool. Empty when the pool has none.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                               schema.Int64Attribute{Computed: true, Description: "The id of the maintenance definition."},
						"enabled":                          schema.BoolAttribute{Computed: true, Description: "Whether maintenance is enabled."},
						"job_timeout_in_minutes":           schema.Int64Attribute{Computed: true, Description: "The maintenance job timeout per agent, in minutes."},
						"max_concurrent_agents_percentage": schema.Int64Attribute{Computed: true, Description: "The maximum percentage of the agents of the pool running the maintenance job at the same time."},
						"options": schema.SingleNestedAttribute{
							Computed:    true,
							Description: "The maintenance options.",
							Attributes: map[string]schema.Attribute{
								"working_directory_expiration_in_days": schema.Int64Attribute{Computed: true, Description: "The number of days after which a working directory is considered stale."},
							},
						},
						"retention_policy": schema.SingleNestedAttribute{
							Computed:    true,
							Description: "The retention policy of the maintenance job records.",
							Attributes: map[string]schema.Attribute{
								"number_of_history_records_to_keep": schema.Int64Attribute{Computed: true, Description: "The number of maintenance job records kept."},
							},
						},
						"schedule_setting": schema.SingleNestedAttribute{
							Computed:    true,
							Description: "The schedule of the maintenance job.",
							Attributes: map[string]schema.Attribute{
								"days_to_build":   schema.StringAttribute{Computed: true, Description: "The days of the week the job runs on."},
								"schedule_job_id": schema.StringAttribute{Computed: true, Description: "The id of the scheduled job that queues the maintenance job."},
								"start_hours":     schema.Int64Attribute{Computed: true, Description: "The local-time hour the job starts."},
								"start_minutes":   schema.Int64Attribute{Computed: true, Description: "The local-time minute the job starts."},
								"time_zone_id":    schema.StringAttribute{Computed: true, Description: "The time zone of the schedule."},
							},
						},
					},
				},
			},
		},
	}
}

func (d *agentPoolMaintenanceDefinitionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	agg, diags := orgExtrasClientFrom(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	d.client = agg
}

func (d *agentPoolMaintenanceDefinitionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model agentPoolMaintenanceDefsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	poolID := int(model.PoolID.ValueInt64())
	defs, err := d.client.TaskAgentOrgExtrasClient.GetMaintenanceDefinitions(ctx, poolID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading the maintenance definitions",
			fmt.Sprintf("listing the maintenance definitions of agent pool %d: %v", poolID, err))
		return
	}

	model.ID = types.StringValue(strconv.Itoa(poolID))
	model.Definitions = flattenAgentPoolMaintenanceDefs(defs)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func flattenAgentPoolMaintenanceDefs(defs []taskagent.TaskAgentPoolMaintenanceDefinition) []agentPoolMaintenanceDefsModel {
	rows := make([]agentPoolMaintenanceDefsModel, 0, len(defs))
	for _, def := range defs {
		row := agentPoolMaintenanceDefsModel{
			ID:                            orgExtrasInt64(def.Id),
			Enabled:                       orgExtrasBool(def.Enabled),
			JobTimeoutInMinutes:           orgExtrasInt64(def.JobTimeoutInMinutes),
			MaxConcurrentAgentsPercentage: orgExtrasInt64(def.MaxConcurrentAgentsPercentage),
		}
		if def.Options != nil {
			row.Options = &agentPoolMaintenanceOptsModel{
				WorkingDirectoryExpirationInDays: orgExtrasInt64(def.Options.WorkingDirectoryExpirationInDays),
			}
		}
		if def.RetentionPolicy != nil {
			row.RetentionPolicy = &agentPoolMaintenanceRetModel{
				NumberOfHistoryRecordsToKeep: orgExtrasInt64(def.RetentionPolicy.NumberOfHistoryRecordsToKeep),
			}
		}
		if s := def.ScheduleSetting; s != nil {
			sched := &agentPoolMaintenanceSchedModel{
				ScheduleJobID: orgExtrasUUID(s.ScheduleJobId),
				StartHours:    orgExtrasInt64(s.StartHours),
				StartMinutes:  orgExtrasInt64(s.StartMinutes),
				TimeZoneID:    orgExtrasString(s.TimeZoneId),
				DaysToBuild:   types.StringNull(),
			}
			if s.DaysToBuild != nil {
				sched.DaysToBuild = types.StringValue(string(*s.DaysToBuild))
			}
			row.ScheduleSetting = sched
		}
		rows = append(rows, row)
	}
	return rows
}
