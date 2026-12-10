package taskagent

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*AgentResource)(nil)
	_ resource.ResourceWithConfigure   = (*AgentResource)(nil)
	_ resource.ResourceWithImportState = (*AgentResource)(nil)
)

// AgentResource is the terraform-plugin-framework implementation of betterado_agent.
type AgentResource struct {
	client *client.AggregatedClient
	// settleInterval and settleTimeout bound the wait for a read to reflect a
	// write; zero uses poolAgentSettleInterval / poolAgentSettleTimeout.
	settleInterval time.Duration
	settleTimeout  time.Duration
}

// NewAgentResource returns a new resource.Resource for betterado_agent.
func NewAgentResource() resource.Resource { return &AgentResource{} }

// poolAgentModel is the Terraform state model for betterado_agent.
type poolAgentModel struct {
	ID                     types.String `tfsdk:"id"`
	PoolID                 types.Int64  `tfsdk:"pool_id"`
	AgentID                types.Int64  `tfsdk:"agent_id"`
	Name                   types.String `tfsdk:"name"`
	Enabled                types.Bool   `tfsdk:"enabled"`
	MaxParallelism         types.Int64  `tfsdk:"max_parallelism"`
	UserCapabilities       types.Map    `tfsdk:"user_capabilities"`
	SystemCapabilities     types.Map    `tfsdk:"system_capabilities"`
	Version                types.String `tfsdk:"version"`
	OsDescription          types.String `tfsdk:"os_description"`
	AuthorizationPublicKey types.Object `tfsdk:"authorization_public_key"`
	AuthorizationClientID  types.String `tfsdk:"authorization_client_id"`
	AuthorizationURL       types.String `tfsdk:"authorization_url"`
	AccessPoint            types.String `tfsdk:"access_point"`
	ProvisioningState      types.String `tfsdk:"provisioning_state"`
	Status                 types.String `tfsdk:"status"`
	StatusChangedOn        types.String `tfsdk:"status_changed_on"`
	CreatedOn              types.String `tfsdk:"created_on"`
	PendingUpdate          types.Object `tfsdk:"pending_update"`
	Properties             types.Map    `tfsdk:"properties"`
}

func (r *AgentResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_agent"
}

func (r *AgentResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an agent registration in an Azure DevOps agent pool. Registering an agent through " +
			"this resource only creates its record; a real agent host connects with the agent software.",
		Attributes: poolAgentResourceAttributes(),
	}
}

func (r *AgentResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	r.client = agg
}

// poolAgentID builds the composite resource ID.
func poolAgentID(poolID, agentID int64) string {
	return fmt.Sprintf("%d/%d", poolID, agentID)
}

// parsePoolAgentID splits "<pool_id>/<agent_id>".
func parsePoolAgentID(id string) (int, int, error) {
	parts := strings.Split(id, "/")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("agent ID %q must have the form <pool_id>/<agent_id>", id)
	}
	poolID, err := strconv.Atoi(parts[0])
	if err != nil || poolID < 0 {
		return 0, 0, fmt.Errorf("agent ID %q: pool_id %q is not a number", id, parts[0])
	}
	agentID, err := strconv.Atoi(parts[1])
	if err != nil || agentID < 0 {
		return 0, 0, fmt.Errorf("agent ID %q: agent_id %q is not a number", id, parts[1])
	}
	return poolID, agentID, nil
}

// toAgent builds the API payload from the planned values; unset optional
// attributes (null or unknown) are left out so the service applies its default.
func (m poolAgentModel) toAgent(ctx context.Context) (*taskagent.TaskAgent, diag.Diagnostics) {
	var diags diag.Diagnostics
	agent := &taskagent.TaskAgent{
		Name:           poolAgentStringPtr(m.Name),
		Enabled:        poolAgentBoolPtr(m.Enabled),
		MaxParallelism: poolAgentIntPtr(m.MaxParallelism),
		Version:        poolAgentStringPtr(m.Version),
		OsDescription:  poolAgentStringPtr(m.OsDescription),
	}
	if !m.AgentID.IsNull() && !m.AgentID.IsUnknown() {
		agent.Id = poolAgentIntPtr(m.AgentID)
	}
	system, d := poolAgentMapFromTypes(ctx, m.SystemCapabilities)
	diags.Append(d...)
	if system != nil {
		agent.SystemCapabilities = &system
	}
	user, d := poolAgentMapFromTypes(ctx, m.UserCapabilities)
	diags.Append(d...)
	if user != nil {
		agent.UserCapabilities = &user
	}
	key, err := poolAgentPublicKeyFromObject(m.AuthorizationPublicKey)
	if err != nil {
		diags.AddAttributeError(path.Root("authorization_public_key"), "Invalid public key", err.Error())
	} else if key != nil {
		agent.Authorization = &taskagent.TaskAgentAuthorization{PublicKey: key}
	}
	return agent, diags
}

// applyValues copies a read agent into the model. The configured public key is
// kept when the service does not return one.
func (m *poolAgentModel) applyValues(poolID int64, v poolAgentValues) {
	m.PoolID = types.Int64Value(poolID)
	m.AgentID = v.AgentID
	m.ID = types.StringValue(poolAgentID(poolID, v.AgentID.ValueInt64()))
	m.Name = v.Name
	m.Enabled = v.Enabled
	m.MaxParallelism = v.MaxParallelism
	m.UserCapabilities = v.UserCapabilities
	m.SystemCapabilities = v.SystemCapabilities
	m.Version = v.Version
	m.OsDescription = v.OsDescription
	if !v.PublicKey.IsNull() {
		m.AuthorizationPublicKey = v.PublicKey
	} else if m.AuthorizationPublicKey.IsUnknown() {
		m.AuthorizationPublicKey = types.ObjectNull(poolAgentPublicKeyAttrTypes)
	}
	m.AuthorizationClientID = v.ClientID
	m.AuthorizationURL = v.AuthorizationURL
	m.AccessPoint = v.AccessPoint
	m.ProvisioningState = v.ProvisioningState
	m.Status = v.Status
	m.StatusChangedOn = v.StatusChangedOn
	m.CreatedOn = v.CreatedOn
	m.PendingUpdate = v.PendingUpdate
	m.Properties = v.Properties
}

func (r *AgentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan poolAgentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	poolID := int(plan.PoolID.ValueInt64())
	body, diags := plan.toAgent(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.client.TaskAgentClient.AddAgent(r.client.Ctx, taskagent.AddAgentArgs{PoolId: &poolID, Agent: body})
	if err != nil {
		resp.Diagnostics.AddError("Error creating agent",
			fmt.Sprintf("registering agent %q in pool %d: %+v", plan.Name.ValueString(), poolID, err))
		return
	}
	if created == nil || created.Id == nil {
		resp.Diagnostics.AddError("Error creating agent", "the service returned no agent ID")
		return
	}
	agentID := *created.Id
	// The agent exists from here on: keep its identity in state so a failure
	// below taints it instead of leaving it behind.
	plan.ID = types.StringValue(poolAgentID(int64(poolID), int64(agentID)))
	plan.AgentID = types.Int64Value(int64(agentID))
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), plan.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("pool_id"), plan.PoolID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("agent_id"), plan.AgentID)...)

	// The service ignores enabled and max_parallelism when an agent is added:
	// set them with an update when the plan asks for something else.
	if created.Enabled != nil && poolAgentDiffers(plan.Enabled, types.BoolValue(*created.Enabled)) ||
		created.MaxParallelism != nil && poolAgentDiffers(plan.MaxParallelism, types.Int64Value(int64(*created.MaxParallelism))) {
		patch := &taskagent.TaskAgent{Id: &agentID, Enabled: poolAgentBoolPtr(plan.Enabled), MaxParallelism: poolAgentIntPtr(plan.MaxParallelism)}
		if _, err := r.client.TaskAgentClient.UpdateAgent(r.client.Ctx, taskagent.UpdateAgentArgs{PoolId: &poolID, AgentId: &agentID, Agent: patch}); err != nil {
			resp.Diagnostics.AddError("Error configuring agent after creation", err.Error())
			return
		}
	}

	if user, d := poolAgentMapFromTypes(ctx, plan.UserCapabilities); d.HasError() {
		resp.Diagnostics.Append(d...)
		return
	} else if len(user) > 0 {
		if _, err := r.client.AgentCapabilitiesClient.UpdateUserCapabilities(r.client.Ctx, poolID, agentID, user); err != nil {
			resp.Diagnostics.AddError("Error setting agent user capabilities", err.Error())
			return
		}
	}

	if err := r.settle(ctx, &plan, poolAgentExpectationFromPlan(plan)); err != nil {
		resp.Diagnostics.AddError("Error reading agent after creation", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *AgentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model poolAgentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	gone, diags := r.readIntoModel(ctx, &model)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if gone {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *AgentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state poolAgentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	poolID, agentID, err := parsePoolAgentID(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid agent ID", err.Error())
		return
	}
	plan.ID, plan.AgentID = state.ID, state.AgentID

	body, diags := plan.toAgent(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The user capabilities have their own route and the key cannot be changed.
	body.UserCapabilities, body.Authorization = nil, nil
	if _, err := r.client.TaskAgentClient.UpdateAgent(r.client.Ctx, taskagent.UpdateAgentArgs{PoolId: &poolID, AgentId: &agentID, Agent: body}); err != nil {
		resp.Diagnostics.AddError("Error updating agent",
			fmt.Sprintf("updating agent %d in pool %d: %+v", agentID, poolID, err))
		return
	}

	if !plan.UserCapabilities.IsUnknown() && !plan.UserCapabilities.Equal(state.UserCapabilities) {
		user, d := poolAgentMapFromTypes(ctx, plan.UserCapabilities)
		resp.Diagnostics.Append(d...)
		if resp.Diagnostics.HasError() {
			return
		}
		if _, err := r.client.AgentCapabilitiesClient.UpdateUserCapabilities(r.client.Ctx, poolID, agentID, user); err != nil {
			resp.Diagnostics.AddError("Error updating agent user capabilities", err.Error())
			return
		}
	}

	if err := r.settle(ctx, &plan, poolAgentExpectationFromPlan(plan)); err != nil {
		resp.Diagnostics.AddError("Error reading agent after update", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *AgentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model poolAgentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	poolID, agentID, err := parsePoolAgentID(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid agent ID", err.Error())
		return
	}
	err = r.client.TaskAgentClient.DeleteAgent(r.client.Ctx, taskagent.DeleteAgentArgs{PoolId: &poolID, AgentId: &agentID})
	if err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Error deleting agent", err.Error())
		return
	}
	if err := r.waitGone(ctx, poolID, agentID); err != nil {
		resp.Diagnostics.AddError("Error waiting for agent deletion", err.Error())
	}
}

func (r *AgentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	poolID, agentID, err := parsePoolAgentID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	model := poolAgentModel{
		ID:                     types.StringValue(poolAgentID(int64(poolID), int64(agentID))),
		AuthorizationPublicKey: types.ObjectNull(poolAgentPublicKeyAttrTypes),
	}
	gone, diags := r.readIntoModel(ctx, &model)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if gone {
		resp.Diagnostics.AddError("Agent not found", fmt.Sprintf("agent %d does not exist in pool %d", agentID, poolID))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// readIntoModel reads the agent named by model.ID into model. gone is true
// when the agent does not exist (404); any other error is returned.
func (r *AgentResource) readIntoModel(ctx context.Context, model *poolAgentModel) (gone bool, diags diag.Diagnostics) {
	poolID, agentID, err := parsePoolAgentID(model.ID.ValueString())
	if err != nil {
		diags.AddError("Invalid agent ID", err.Error())
		return false, diags
	}
	agent, err := r.client.TaskAgentClient.GetAgent(ctx, poolAgentGetArgs(poolID, agentID))
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return true, diags
		}
		diags.AddError("Error reading agent",
			fmt.Sprintf("looking up agent %d in pool %d: %v", agentID, poolID, err))
		return false, diags
	}
	if agent == nil || agent.Id == nil {
		return true, diags
	}
	values, d := flattenPoolAgent(agent)
	diags.Append(d...)
	if diags.HasError() {
		return false, diags
	}
	if values.SystemCapabilities, d = poolAgentWithoutDerivedCapabilities(values.SystemCapabilities); d.HasError() {
		diags.Append(d...)
		return false, diags
	}
	model.applyValues(int64(poolID), values)
	return false, diags
}

// poolAgentGetArgs asks for the capabilities and the property bag, which the
// service leaves out of a plain GET.
func poolAgentGetArgs(poolID, agentID int) taskagent.GetAgentArgs {
	include := true
	return taskagent.GetAgentArgs{
		PoolId:              &poolID,
		AgentId:             &agentID,
		IncludeCapabilities: &include,
		PropertyFilters:     &[]string{"*"},
	}
}

// waitGone polls until the agent is no longer served (the service can answer
// for a deleted agent for a few seconds), bounded and context-aware.
func (r *AgentResource) waitGone(ctx context.Context, poolID, agentID int) error {
	err := retry.UntilGone(ctx, retry.Options{
		What:     fmt.Sprintf("agent %d in pool %d to be deleted", agentID, poolID),
		Timeout:  retry.Or(r.settleTimeout, poolAgentSettleTimeout),
		Interval: r.settleInterval,
	}, func(ctx context.Context) (bool, error) {
		agent, err := r.client.TaskAgentClient.GetAgent(ctx, poolAgentGetArgs(poolID, agentID))
		if err != nil {
			if utils.ResponseWasNotFound(err) {
				return false, nil
			}
			return false, fmt.Errorf("looking up agent %d in pool %d: %w", agentID, poolID, err)
		}
		return agent != nil && agent.Id != nil, nil
	})
	return retry.Describe(err, func(timeout *retry.TimeoutError) string {
		return fmt.Sprintf("timed out after %s: agent %d in pool %d is still served", timeout.Timeout, agentID, poolID)
	})
}

// poolAgentDiffers reports whether the planned value is known and not equal to
// the value the service holds.
func poolAgentDiffers(planned, held attr.Value) bool {
	return !planned.IsNull() && !planned.IsUnknown() && !planned.Equal(held)
}
