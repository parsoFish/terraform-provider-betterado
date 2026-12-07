package taskagent

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/poolmaintenance"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource              = (*AgentPoolMaintenanceDefinitionDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*AgentPoolMaintenanceDefinitionDataSource)(nil)
)

// AgentPoolMaintenanceDefinitionDataSource is the terraform-plugin-framework
// data source for betterado_agent_pool_maintenance_definition.
type AgentPoolMaintenanceDefinitionDataSource struct {
	client *client.AggregatedClient
	// maintenance overrides the aggregated client's maintenance client (tests).
	maintenance poolmaintenance.Client
}

// NewAgentPoolMaintenanceDefinitionDataSource returns a new framework data source
// for betterado_agent_pool_maintenance_definition.
func NewAgentPoolMaintenanceDefinitionDataSource() datasource.DataSource {
	return &AgentPoolMaintenanceDefinitionDataSource{}
}

func (d *AgentPoolMaintenanceDefinitionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_agent_pool_maintenance_definition"
}

func (d *AgentPoolMaintenanceDefinitionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access the scheduled maintenance definition of an existing Azure DevOps agent pool.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the definition, `<pool id>/<definition id>`.",
			},
			"pool_id": schema.Int64Attribute{
				Required:    true,
				Description: "The ID of the agent pool.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"definition_id": schema.Int64Attribute{
				Optional: true,
				Computed: true,
				Description: "The ID of the maintenance definition. When it is not set the pool must have exactly " +
					"one definition, which is the one read.",
				Validators: []validator.Int64{int64validator.AtLeast(1)},
			},
			"enabled": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the scheduled maintenance runs.",
			},
			"job_timeout_in_minutes": schema.Int64Attribute{
				Computed:    true,
				Description: "The maintenance job timeout per agent, in minutes.",
			},
			"max_concurrent_agents_percentage": schema.Int64Attribute{
				Computed:    true,
				Description: "The maximum percentage of the pool's agents that run the maintenance job at the same time.",
			},
			"working_directory_expiration_in_days": schema.Int64Attribute{
				Computed:    true,
				Description: "The age in days at which a working directory counts as stale.",
			},
			"number_of_history_records_to_keep": schema.Int64Attribute{
				Computed:    true,
				Description: "The number of maintenance job history records kept for the definition.",
			},
			"days_to_build": schema.SetAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The days of the week the maintenance runs, lower case.",
			},
			"start_hours": schema.Int64Attribute{
				Computed:    true,
				Description: "The hour of the day the maintenance starts, in `time_zone_id`.",
			},
			"start_minutes": schema.Int64Attribute{
				Computed:    true,
				Description: "The minute of the hour the maintenance starts.",
			},
			"time_zone_id": schema.StringAttribute{
				Computed:    true,
				Description: "The time zone of the schedule.",
			},
			"schedule_job_id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the service's scheduled job that queues the maintenance job.",
			},
		},
	}
}

func (d *AgentPoolMaintenanceDefinitionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	d.client = agg
}

func (d *AgentPoolMaintenanceDefinitionDataSource) api() poolmaintenance.Client {
	if d.maintenance != nil {
		return d.maintenance
	}
	return d.client.PoolMaintenanceClient
}

func (d *AgentPoolMaintenanceDefinitionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model agentPoolMaintenanceDefinitionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	poolID := int(model.PoolID.ValueInt64())

	var stored *poolmaintenance.Definition
	if !model.DefinitionID.IsNull() && !model.DefinitionID.IsUnknown() {
		definitionID := int(model.DefinitionID.ValueInt64())
		got, err := d.api().GetMaintenanceDefinition(ctx, poolID, definitionID)
		if err != nil {
			resp.Diagnostics.AddError("Error reading agent pool maintenance definition",
				fmt.Sprintf("reading definition %d of agent pool %d: %+v", definitionID, poolID, err))
			return
		}
		stored = got
	} else {
		definitions, err := d.api().ListMaintenanceDefinitions(ctx, poolID)
		if err != nil {
			resp.Diagnostics.AddError("Error listing agent pool maintenance definitions",
				fmt.Sprintf("listing the maintenance definitions of agent pool %d: %+v", poolID, err))
			return
		}
		switch len(definitions) {
		case 1:
			stored = &definitions[0]
		case 0:
			resp.Diagnostics.AddError("Agent pool maintenance definition not found",
				fmt.Sprintf("agent pool %d has no maintenance definition", poolID))
			return
		default:
			resp.Diagnostics.AddError("Ambiguous agent pool maintenance definition",
				fmt.Sprintf("agent pool %d has %d maintenance definitions: set definition_id to pick one", poolID, len(definitions)))
			return
		}
	}

	resp.Diagnostics.Append(model.applyDefinition(poolID, stored)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
