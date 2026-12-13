package taskagent

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// elasticPoolResourceAttributes is the schema of betterado_elastic_pool.
//
// Attributes the service computes and changes on its own (desired_size,
// offline_since, sizing_attempts, state, size, target_size, properties) carry no
// UseStateForUnknown: they are unknown in a plan that updates the pool and are
// set from the read after the write. The ones that never change after creation
// keep their prior value in the plan.
func elasticPoolResourceAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed: true,
			PlanModifiers: []planmodifier.String{
				useStateForUnknown(),
			},
		},
		"name": schema.StringAttribute{
			Required:    true,
			Description: "The name of the elastic pool.",
			Validators:  []validator.String{agentPoolNameNotBlank{}},
		},
		"azure_resource_id": schema.StringAttribute{
			Required:    true,
			Description: "The Azure resource ID of the virtual machine scale set.",
		},
		"service_endpoint_id": schema.StringAttribute{
			Required:    true,
			Description: "The ID of the service endpoint used to connect to the Azure subscription containing the scale set.",
			Validators:  []validator.String{validate.UUIDString()},
		},
		"service_endpoint_scope": schema.StringAttribute{
			Required:    true,
			Description: "The ID of the project where the service endpoint is defined.",
			Validators:  []validator.String{validate.UUIDString()},
		},
		"desired_idle": schema.Int64Attribute{
			Required:    true,
			Description: "Number of agents to have ready waiting for jobs.",
			Validators:  []validator.Int64{int64validator.AtLeast(0)},
		},
		"max_capacity": schema.Int64Attribute{
			Required:    true,
			Description: "Maximum number of machines in the elastic pool.",
			Validators:  []validator.Int64{int64validator.AtLeast(0)},
		},
		"recycle_after_each_use": schema.BoolAttribute{
			Optional:    true,
			Computed:    true,
			Default:     defaultBool(false),
			Description: "Setting this value to true will recycle the agent after each use.",
		},
		"agent_interactive_ui": schema.BoolAttribute{
			Optional:    true,
			Computed:    true,
			Default:     defaultBool(false),
			Description: "Set whether agents should be configured to run with interactive UI.",
		},
		"time_to_live_minutes": schema.Int64Attribute{
			Optional:    true,
			Computed:    true,
			Default:     defaultInt64(30),
			Description: "The time in minutes to keep idle agents alive.",
			Validators:  []validator.Int64{int64validator.AtLeast(0)},
		},
		"auto_provision": schema.BoolAttribute{
			Optional: true,
			Computed: true,
			Default:  defaultBool(false),
			Description: "Setting this value to true will automatically provision Azure Pipelines agent pools: " +
				"the service creates a queue for the pool in every project (the `autoProvisionProjectPools` flag of the create call).",
		},
		"auto_update": schema.BoolAttribute{
			Optional:    true,
			Computed:    true,
			Default:     defaultBool(true),
			Description: "Setting this value to true will automatically update Azure Pipelines agents.",
		},
		"project_id": schema.StringAttribute{
			Optional:   true,
			Validators: []validator.String{validate.UUIDStringOrEmpty()},
			Computed:   true,
			Default:    defaultString(""),
			Description: "The ID of the project (optional). When set, the service creates a queue for the pool in this project " +
				"and `agent_queue_id` holds it. The queue is created with the pool only, so changing this forces a new pool.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
		},
		"authorize_all_pipelines": schema.BoolAttribute{
			Optional: true,
			Computed: true,
			Default:  defaultBool(false),
			Description: "Whether all pipelines are authorized to use the new pool. The service takes this flag " +
				"with the create call and does not report it back, so changing it forces a new pool.",
			PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
		},
		"os_type": schema.StringAttribute{
			Optional:      true,
			Computed:      true,
			Description:   "The operating system of the scale set's machines: `windows` or `linux`. The service chooses one when unset.",
			Validators:    []validator.String{stringvalidator.OneOf(elasticPoolOSTypes...)},
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"max_saved_node_count": schema.Int64Attribute{
			Optional:      true,
			Computed:      true,
			Description:   "The number of machines kept in the pool after a failure, for investigation.",
			Validators:    []validator.Int64{int64validator.AtLeast(0)},
			PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
		},
		"orchestration_type": schema.StringAttribute{
			Optional:      true,
			Computed:      true,
			Description:   "The orchestration mode of the scale set: `uniform` or `flexible`. The service chooses one when unset.",
			Validators:    []validator.String{stringvalidator.OneOf(elasticPoolOrchestrationTypes...)},
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"auto_size": schema.BoolAttribute{
			Optional:      true,
			Computed:      true,
			Description:   "Whether the backing agent pool autosizes itself. The service chooses a value when unset.",
			PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
		},
		"desired_size": schema.Int64Attribute{
			Computed:    true,
			Description: "The size the service is currently sizing the pool to.",
		},
		"offline_since": schema.StringAttribute{
			Computed:    true,
			Description: "The time the pool was first detected offline (RFC 3339); null while it is online.",
		},
		"sizing_attempts": schema.Int64Attribute{
			Computed:    true,
			Description: "The number of sizing attempts made while trying to reach the desired size.",
		},
		"state": schema.StringAttribute{
			Computed:    true,
			Description: "The state of the pool: `online`, `offline`, `unhealthy` or `new`.",
		},
		"agent_queue_id": schema.Int64Attribute{
			Computed:      true,
			Description:   "The ID of the queue the service created in `project_id`; null when no project was given.",
			PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
		},
		"options": schema.StringAttribute{
			Computed:      true,
			Description:   "The options flags of the backing agent pool (`elasticPool` for a pool owned by an elastic pool).",
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"size": schema.Int64Attribute{
			Computed:    true,
			Description: "The current number of agents in the pool.",
		},
		"target_size": schema.Int64Attribute{
			Computed:    true,
			Description: "The target parallelism of the backing agent pool; null for pools without a pool provider.",
		},
		"created_on": schema.StringAttribute{
			Computed:      true,
			Description:   "The creation time of the backing agent pool (RFC 3339).",
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"created_by": schema.SingleNestedAttribute{
			Computed:      true,
			Description:   "The identity that created the pool.",
			Attributes:    agentPoolIdentityResourceAttributes(),
			PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
		},
		"owner": schema.SingleNestedAttribute{
			Computed:      true,
			Description:   "The owner (administrator) identity of the pool.",
			Attributes:    agentPoolIdentityResourceAttributes(),
			PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
		},
		"is_hosted": schema.BoolAttribute{
			Computed:      true,
			Description:   "Whether the backing agent pool is managed by the service (Microsoft-hosted).",
			PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
		},
		"is_legacy": schema.BoolAttribute{
			Computed:      true,
			Description:   "Whether the backing agent pool is a legacy pool.",
			PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
		},
		"scope": schema.StringAttribute{
			Computed:      true,
			Description:   "The ID of the scope (host) the backing agent pool belongs to.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"properties": schema.MapAttribute{
			Computed:    true,
			ElementType: types.StringType,
			Description: "The server-managed property bag of the backing agent pool.",
		},
	}
}
