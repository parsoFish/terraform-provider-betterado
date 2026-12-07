package taskagent

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/poolmaintenance"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*AgentPoolMaintenanceDefinitionResource)(nil)
	_ resource.ResourceWithConfigure   = (*AgentPoolMaintenanceDefinitionResource)(nil)
	_ resource.ResourceWithImportState = (*AgentPoolMaintenanceDefinitionResource)(nil)
)

// AgentPoolMaintenanceDefinitionResource is the terraform-plugin-framework
// implementation of betterado_agent_pool_maintenance_definition.
type AgentPoolMaintenanceDefinitionResource struct {
	client *client.AggregatedClient
	// maintenance overrides the aggregated client's maintenance client (tests).
	maintenance poolmaintenance.Client
}

// NewAgentPoolMaintenanceDefinitionResource returns a new resource.Resource for
// betterado_agent_pool_maintenance_definition.
func NewAgentPoolMaintenanceDefinitionResource() resource.Resource {
	return &AgentPoolMaintenanceDefinitionResource{}
}

func (r *AgentPoolMaintenanceDefinitionResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_agent_pool_maintenance_definition"
}

func (r *AgentPoolMaintenanceDefinitionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	optionalInt := func(description string, min, max int64) schema.Int64Attribute {
		return schema.Int64Attribute{
			Optional:      true,
			Computed:      true,
			Description:   description,
			Validators:    []validator.Int64{int64validator.Between(min, max)},
			PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
		}
	}
	resp.Schema = schema.Schema{
		Description: "Manages the scheduled maintenance of an Azure DevOps agent pool: the recurring job that " +
			"cleans stale working directories off the pool's agents.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The ID of the definition, `<pool id>/<definition id>`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"pool_id": schema.Int64Attribute{
				Required:      true,
				Description:   "The ID of the agent pool the definition belongs to. Changing it forces a new definition.",
				Validators:    []validator.Int64{int64validator.AtLeast(1)},
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"definition_id": schema.Int64Attribute{
				Computed:      true,
				Description:   "The server-assigned ID of the maintenance definition.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"enabled": schema.BoolAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "Whether the scheduled maintenance runs. The service chooses the value when it is not set.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"job_timeout_in_minutes": optionalInt(
				"The maintenance job timeout per agent, in minutes.", 1, 1440,
			),
			"max_concurrent_agents_percentage": optionalInt(
				"The maximum percentage of the pool's agents that run the maintenance job at the same time.", 1, 100,
			),
			"working_directory_expiration_in_days": optionalInt(
				"The age in days at which a working directory counts as stale and is removed.", 1, 3650,
			),
			"number_of_history_records_to_keep": optionalInt(
				"The number of maintenance job history records kept for this definition.", 1, 1000,
			),
			"days_to_build": schema.SetAttribute{
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				Description: "The days of the week the maintenance runs, lower case (`monday` to `sunday`). " +
					"An empty set schedules no run.",
				Validators:    []validator.Set{setvalidator.ValueStringsAre(stringvalidator.OneOf(poolmaintenance.DayNames...))},
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
			},
			"start_hours":   optionalInt("The hour of the day (0 to 23, in `time_zone_id`) the maintenance starts.", 0, 23),
			"start_minutes": optionalInt("The minute of the hour (0 to 59) the maintenance starts.", 0, 59),
			"time_zone_id": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "The time zone of the schedule, as a time zone id such as `UTC`.",
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"schedule_job_id": schema.StringAttribute{
				Computed:      true,
				Description:   "The ID of the service's scheduled job that queues the maintenance job.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *AgentPoolMaintenanceDefinitionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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
	r.client = agg
}

// api returns the maintenance client in use.
func (r *AgentPoolMaintenanceDefinitionResource) api() poolmaintenance.Client {
	if r.maintenance != nil {
		return r.maintenance
	}
	return r.client.PoolMaintenanceClient
}

func (r *AgentPoolMaintenanceDefinitionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan agentPoolMaintenanceDefinitionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	poolID := int(plan.PoolID.ValueInt64())

	definition, diags := plan.toDefinition(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	// State is built from the write's own response: a read straight after the
	// write may still serve the old definition.
	stored, err := r.api().AddMaintenanceDefinition(ctx, poolID, definition)
	if err != nil {
		resp.Diagnostics.AddError("Error creating agent pool maintenance definition",
			fmt.Sprintf("creating the maintenance definition of agent pool %d: %+v", poolID, err))
		return
	}
	resp.Diagnostics.Append(plan.applyDefinition(poolID, stored)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *AgentPoolMaintenanceDefinitionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state agentPoolMaintenanceDefinitionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	poolID, definitionID, err := parseAgentPoolMaintenanceDefinitionID(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid agent pool maintenance definition ID", err.Error())
		return
	}

	stored, err := r.api().GetMaintenanceDefinition(ctx, poolID, definitionID)
	if err != nil {
		if poolmaintenance.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading agent pool maintenance definition",
			fmt.Sprintf("reading definition %d of agent pool %d: %+v", definitionID, poolID, err))
		return
	}
	resp.Diagnostics.Append(state.applyDefinition(poolID, stored)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *AgentPoolMaintenanceDefinitionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state agentPoolMaintenanceDefinitionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	poolID, definitionID, err := parseAgentPoolMaintenanceDefinitionID(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid agent pool maintenance definition ID", err.Error())
		return
	}

	definition, diags := plan.toDefinition(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The update replaces the whole definition; the id travels in the body too.
	definition.Id = &definitionID
	stored, err := r.api().UpdateMaintenanceDefinition(ctx, poolID, definitionID, definition)
	if err != nil {
		resp.Diagnostics.AddError("Error updating agent pool maintenance definition",
			fmt.Sprintf("updating definition %d of agent pool %d: %+v", definitionID, poolID, err))
		return
	}
	resp.Diagnostics.Append(plan.applyDefinition(poolID, stored)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *AgentPoolMaintenanceDefinitionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state agentPoolMaintenanceDefinitionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	poolID, definitionID, err := parseAgentPoolMaintenanceDefinitionID(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid agent pool maintenance definition ID", err.Error())
		return
	}
	if err := r.api().DeleteMaintenanceDefinition(ctx, poolID, definitionID); err != nil {
		if poolmaintenance.IsNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Error deleting agent pool maintenance definition",
			fmt.Sprintf("deleting definition %d of agent pool %d: %+v", definitionID, poolID, err))
	}
}

func (r *AgentPoolMaintenanceDefinitionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	poolID, definitionID, err := parseAgentPoolMaintenanceDefinitionID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error()+"; import with \"<pool id>/<definition id>\"")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), agentPoolMaintenanceDefinitionID(poolID, definitionID))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("pool_id"), int64(poolID))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("definition_id"), int64(definitionID))...)
}
