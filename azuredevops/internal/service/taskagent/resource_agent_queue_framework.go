package taskagent

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*AgentQueueResource)(nil)
	_ resource.ResourceWithConfigure   = (*AgentQueueResource)(nil)
	_ resource.ResourceWithImportState = (*AgentQueueResource)(nil)

	_ resource.ResourceWithConfigValidators = (*AgentQueueResource)(nil)
)

// ── Int64 plan modifier helpers ───────────────────────────────────────────────

// requiresReplaceInt64Modifier forces replacement when an Int64 attribute changes.
type requiresReplaceInt64Modifier struct{}

func requiresReplaceInt64() planmodifier.Int64 { return requiresReplaceInt64Modifier{} }

func (requiresReplaceInt64Modifier) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (requiresReplaceInt64Modifier) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (requiresReplaceInt64Modifier) PlanModifyInt64(_ context.Context, req planmodifier.Int64Request, resp *planmodifier.Int64Response) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

// useStateForUnknownInt64QueueModifier copies prior state value for computed Int64.
// Named with suffix to avoid conflict with release package's useStateForUnknownInt64.
type useStateForUnknownInt64QueueModifier struct{}

func useStateForUnknownInt64Queue() planmodifier.Int64 { return useStateForUnknownInt64QueueModifier{} }

func (useStateForUnknownInt64QueueModifier) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (useStateForUnknownInt64QueueModifier) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (useStateForUnknownInt64QueueModifier) PlanModifyInt64(_ context.Context, req planmodifier.Int64Request, resp *planmodifier.Int64Response) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() || req.StateValue.IsUnknown() {
		return
	}
	resp.PlanValue = req.StateValue
}

// ── Resource ──────────────────────────────────────────────────────────────────

// AgentQueueResource is the terraform-plugin-framework implementation of betterado_agent_queue.
type AgentQueueResource struct {
	client *client.AggregatedClient
}

// NewAgentQueueResource returns a new resource.Resource for betterado_agent_queue.
func NewAgentQueueResource() resource.Resource {
	return &AgentQueueResource{}
}

// agentQueueModel is the Terraform state model for betterado_agent_queue.
type agentQueueModel struct {
	ID                 types.String `tfsdk:"id"`
	ProjectID          types.String `tfsdk:"project_id"`
	Name               types.String `tfsdk:"name"`
	AgentPoolID        types.Int64  `tfsdk:"agent_pool_id"`
	AuthorizePipelines types.Bool   `tfsdk:"authorize_pipelines"`
	PoolName           types.String `tfsdk:"pool_name"`
	PoolIsHosted       types.Bool   `tfsdk:"pool_is_hosted"`
	PoolIsLegacy       types.Bool   `tfsdk:"pool_is_legacy"`
	PoolType           types.String `tfsdk:"pool_type"`
	PoolOptions        types.String `tfsdk:"pool_options"`
	PoolScope          types.String `tfsdk:"pool_scope"`
	PoolSize           types.Int64  `tfsdk:"pool_size"`
}

// ConfigValidators requires exactly one of name and agent_pool_id: a queue is either
// created by name, or created for an existing pool (and then takes the pool's name).
func (r *AgentQueueResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(path.MatchRoot("name"), path.MatchRoot("agent_pool_id")),
	}
}

func (r *AgentQueueResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_agent_queue"
}

func (r *AgentQueueResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an Azure DevOps Agent Queue.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				PlanModifiers: []planmodifier.String{
					useStateForUnknown(),
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
				PlanModifiers: []planmodifier.String{
					requiresReplace(),
				},
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the agent queue. Conflicts with agent_pool_id: exactly one of the two must be set. Populated from the pool when agent_pool_id is used.",
				PlanModifiers: []planmodifier.String{
					requiresReplace(),
					useStateForUnknown(),
				},
			},
			"agent_pool_id": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID of the agent pool to use. Conflicts with name: exactly one of the two must be set.",
				PlanModifiers: []planmodifier.Int64{
					requiresReplaceInt64(),
					useStateForUnknownInt64Queue(),
				},
			},
			"authorize_pipelines": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Description: "Whether every pipeline of the project is authorized to use the queue. " +
					"When omitted the queue is created unauthorized and the current setting is tracked, " +
					"so a betterado_pipeline_authorization for the queue does not produce a diff.",
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},
			"pool_name": schema.StringAttribute{
				Computed:      true,
				Description:   "The name of the agent pool the queue points at.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"pool_is_hosted": schema.BoolAttribute{
				Computed:      true,
				Description:   "Whether the agent pool is managed by the service (Microsoft-hosted).",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"pool_is_legacy": schema.BoolAttribute{
				Computed:      true,
				Description:   "Whether the agent pool is a legacy pool.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"pool_type": schema.StringAttribute{
				Computed:      true,
				Description:   "The type of the agent pool (automation or deployment).",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"pool_options": schema.StringAttribute{
				Computed:      true,
				Description:   "Additional settings of the agent pool, for example elasticPool or singleUseAgents.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"pool_scope": schema.StringAttribute{
				Computed:      true,
				Description:   "The scope (organization or project id) the agent pool belongs to.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"pool_size": schema.Int64Attribute{
				Computed:    true,
				Description: "The current number of agents in the agent pool.",
			},
		},
	}
}

func (r *AgentQueueResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *AgentQueueResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model agentQueueModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	queue := &taskagent.TaskAgentQueue{}

	// ExactlyOneOf cannot judge an agent_pool_id that is unknown at plan time (a reference to
	// a pool created in the same apply), so the conflict is enforced again here, on the
	// configuration, before anything is sent: name used to be silently overwritten.
	var cfgName types.String
	var cfgPoolID types.Int64
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("name"), &cfgName)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("agent_pool_id"), &cfgPoolID)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !cfgName.IsNull() && !cfgPoolID.IsNull() {
		resp.Diagnostics.AddError("Conflicting agent queue attributes",
			"name and agent_pool_id cannot both be set: a queue created for a pool takes the pool's name")
		return
	}

	hasPool := !model.AgentPoolID.IsNull() && !model.AgentPoolID.IsUnknown()
	hasName := !model.Name.IsNull() && !model.Name.IsUnknown() && model.Name.ValueString() != ""
	if !hasPool && !hasName {
		resp.Diagnostics.AddError("Missing agent queue name",
			"one of name or agent_pool_id must be set to create an agent queue")
		return
	}

	authorize := !model.AuthorizePipelines.IsNull() && !model.AuthorizePipelines.IsUnknown() &&
		model.AuthorizePipelines.ValueBool()

	if hasPool {
		poolID := int(model.AgentPoolID.ValueInt64())
		queue.Pool = &taskagent.TaskAgentPoolReference{
			Id: &poolID,
		}
		// Resolve pool name from pool ID
		referencedPool, err := r.client.TaskAgentClient.GetAgentPool(r.client.Ctx, taskagent.GetAgentPoolArgs{
			PoolId: &poolID,
		})
		if err != nil {
			resp.Diagnostics.AddError("Error looking up agent pool",
				fmt.Sprintf("looking up referenced agent pool: %+v", err))
			return
		}
		queue.Name = referencedPool.Name
	} else {
		queue.Name = converter.String(model.Name.ValueString())
	}

	createdQueue, err := r.client.TaskAgentClient.AddAgentQueue(r.client.Ctx, taskagent.AddAgentQueueArgs{
		Queue:              queue,
		Project:            &projectID,
		AuthorizePipelines: converter.Bool(authorize),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating agent queue",
			fmt.Sprintf("creating agent queue in Azure DevOps: %+v", err))
		return
	}

	if createdQueue == nil || createdQueue.Id == nil {
		resp.Diagnostics.AddError("Error creating agent queue", "the service returned no queue id")
		return
	}
	model.ID = types.StringValue(strconv.Itoa(*createdQueue.Id))

	if authorize {
		if err := waitForQueueAuthorization(ctx, r.client, projectID, *createdQueue.Id, true); err != nil {
			resp.Diagnostics.AddError("Error authorizing pipelines for agent queue", err.Error())
			return
		}
	}

	resp.Diagnostics.Append(r.readIntoModel(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *AgentQueueResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model agentQueueModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(r.readIntoModel(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if model.ID.IsNull() || model.ID.ValueString() == "" {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// Update only ever changes authorize_pipelines: every other attribute forces replacement.
func (r *AgentQueueResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var model, prior agentQueueModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !model.AuthorizePipelines.IsUnknown() && !model.AuthorizePipelines.IsNull() &&
		!model.AuthorizePipelines.Equal(prior.AuthorizePipelines) {
		queueID, err := strconv.Atoi(model.ID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Invalid agent queue ID", fmt.Sprintf("parse agent queue ID: %+v", err))
			return
		}
		projectID := model.ProjectID.ValueString()
		want := model.AuthorizePipelines.ValueBool()
		if err := writeQueueAuthorization(ctx, r.client, projectID, queueID, want); err != nil {
			resp.Diagnostics.AddError("Error updating agent queue authorization", fmt.Sprintf("%+v", err))
			return
		}
		if err := waitForQueueAuthorization(ctx, r.client, projectID, queueID, want); err != nil {
			resp.Diagnostics.AddError("Error updating agent queue authorization", err.Error())
			return
		}
	}

	resp.Diagnostics.Append(r.readIntoModel(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *AgentQueueResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model agentQueueModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	queueID, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid agent queue ID",
			fmt.Sprintf("parse agent queue ID: %+v", err))
		return
	}
	projectID := model.ProjectID.ValueString()

	if err := r.client.TaskAgentClient.DeleteAgentQueue(r.client.Ctx, taskagent.DeleteAgentQueueArgs{
		QueueId: &queueID,
		Project: &projectID,
	}); err != nil {
		resp.Diagnostics.AddError("Error deleting agent queue", err.Error())
	}
}

func (r *AgentQueueResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// Import ID format: <project_id>/<queue_id>
	projectID, queueIDStr, err := splitProjectQualifiedID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("expected <project_id>/<queue_id>, got %q: %v", req.ID, err))
		return
	}
	model := agentQueueModel{
		ID:        types.StringValue(queueIDStr),
		ProjectID: types.StringValue(projectID),
	}
	resp.Diagnostics.Append(r.readIntoModel(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// readIntoModel fetches the agent queue by the ID and project_id in model and populates model fields.
// If the queue is not found (404), model.ID is set to null.
func (r *AgentQueueResource) readIntoModel(ctx context.Context, model *agentQueueModel) diag.Diagnostics {
	var diags diag.Diagnostics

	queueID, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		diags.AddError("Invalid agent queue ID", fmt.Sprintf("parse agent queue ID: %+v", err))
		return diags
	}
	projectID := model.ProjectID.ValueString()

	queue, err := r.client.TaskAgentClient.GetAgentQueue(r.client.Ctx, taskagent.GetAgentQueueArgs{
		QueueId: &queueID,
		Project: &projectID,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			model.ID = types.StringNull()
			return diags
		}
		diags.AddError("Error reading agent queue",
			fmt.Sprintf("looking up Agent Queue with ID %d in project %s. Error: %v", queueID, projectID, err))
		return diags
	}

	if queue.Name != nil {
		model.Name = types.StringValue(*queue.Name)
	}
	pool := flattenQueuePool(queue.Pool)
	if !pool.ID.IsNull() {
		model.AgentPoolID = pool.ID
	} else if model.AgentPoolID.IsUnknown() {
		model.AgentPoolID = types.Int64Null()
	}
	model.PoolName = pool.Name
	model.PoolIsHosted = pool.IsHosted
	model.PoolIsLegacy = pool.IsLegacy
	model.PoolType = pool.PoolType
	model.PoolOptions = pool.Options
	model.PoolScope = pool.Scope
	model.PoolSize = pool.Size

	authorized, err := readQueueAuthorization(ctx, r.client, projectID, queueID)
	if err != nil {
		diags.AddError("Error reading agent queue authorization",
			fmt.Sprintf("looking up pipeline permissions of Agent Queue %d in project %s. Error: %v", queueID, projectID, err))
		return diags
	}
	model.AuthorizePipelines = types.BoolValue(authorized)
	return diags
}

// splitProjectQualifiedID splits "projectID/resourceID" into its two parts.
func splitProjectQualifiedID(id string) (string, string, error) {
	for i := len(id) - 1; i >= 0; i-- {
		if id[i] == '/' {
			return id[:i], id[i+1:], nil
		}
	}
	return "", "", fmt.Errorf("no '/' separator found in %q", id)
}
