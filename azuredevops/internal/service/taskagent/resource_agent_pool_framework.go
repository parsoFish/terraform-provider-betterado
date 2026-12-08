package taskagent

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*AgentPoolResource)(nil)
	_ resource.ResourceWithConfigure   = (*AgentPoolResource)(nil)
	_ resource.ResourceWithImportState = (*AgentPoolResource)(nil)
)

// AgentPoolResource is the terraform-plugin-framework implementation of betterado_agent_pool.
type AgentPoolResource struct {
	client *client.AggregatedClient
	// settleInterval and settleTimeout bound the wait for a read to reflect a
	// write; zero uses agentPoolSettleInterval / agentPoolSettleTimeout.
	settleInterval time.Duration
	settleTimeout  time.Duration
}

// NewAgentPoolResource returns a new resource.Resource for betterado_agent_pool.
func NewAgentPoolResource() resource.Resource {
	return &AgentPoolResource{}
}

// agentPoolModel is the Terraform state model for betterado_agent_pool.
type agentPoolModel struct {
	ID            types.String `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	PoolType      types.String `tfsdk:"pool_type"`
	AutoProvision types.Bool   `tfsdk:"auto_provision"`
	AutoUpdate    types.Bool   `tfsdk:"auto_update"`
	AgentCloudID  types.Int64  `tfsdk:"agent_cloud_id"`
	AutoSize      types.Bool   `tfsdk:"auto_size"`
	Options       types.String `tfsdk:"options"`
	Metadata      types.String `tfsdk:"metadata"`
	Owner         types.Object `tfsdk:"owner"`
	CreatedBy     types.Object `tfsdk:"created_by"`
	CreatedOn     types.String `tfsdk:"created_on"`
	IsHosted      types.Bool   `tfsdk:"is_hosted"`
	IsLegacy      types.Bool   `tfsdk:"is_legacy"`
	Size          types.Int64  `tfsdk:"size"`
	TargetSize    types.Int64  `tfsdk:"target_size"`
	Scope         types.String `tfsdk:"scope"`
	Properties    types.Map    `tfsdk:"properties"`
}

func (r *AgentPoolResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_agent_pool"
}

func (r *AgentPoolResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an Azure DevOps Agent Pool.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				PlanModifiers: []planmodifier.String{
					useStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the agent pool.",
				Validators:  []validator.String{agentPoolNameNotBlank{}},
			},
			"pool_type": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  defaultString(string(taskagent.TaskAgentPoolTypeValues.Automation)),
				Description: "Specifies whether the agent pool type is `automation` or `deployment` (matched case-insensitively). " +
					"The API reports the value in lower case; the value you configure is kept as written. Changing it forces a new pool.",
				Validators: []validator.String{stringvalidator.OneOfCaseInsensitive(agentPoolPoolTypes...)},
				PlanModifiers: []planmodifier.String{
					requiresReplaceFold(),
				},
			},
			"auto_provision": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     defaultBool(false),
				Description: "Setting this value to true will automatically provision Azure Pipelines agent pools.",
			},
			"auto_update": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     defaultBool(true),
				Description: "Setting this value to true will automatically update Azure Pipelines agents.",
			},
			"agent_cloud_id": schema.Int64Attribute{
				Optional:    true,
				Description: "The ID of the agent cloud the pool is associated with.",
			},
			"auto_size": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Whether the pool autosizes itself based on the agent cloud provider settings. The service defaults it to true.",
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},
			"options": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "Additional pool settings: `none`, `singleUseAgents` (agents are re-imaged after each job) or " +
					"`singleUseAgents, preserveAgentOnJobFailure` (a failed job's agent is held for investigation). " +
					"The service defaults it to `none`.",
				Validators: []validator.String{stringvalidator.OneOf(agentPoolWritableOptions...)},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"metadata": schema.StringAttribute{
				Optional:    true,
				Description: "Free-text metadata stored with the pool (the pool metadata route).",
			},
			"owner": schema.SingleNestedAttribute{
				Computed:      true,
				Description:   "The owner (administrator) identity of the pool.",
				Attributes:    agentPoolIdentityResourceAttributes(),
				PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
			},
			"created_by": schema.SingleNestedAttribute{
				Computed:      true,
				Description:   "The identity that created the pool.",
				Attributes:    agentPoolIdentityResourceAttributes(),
				PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
			},
			"created_on": schema.StringAttribute{
				Computed:      true,
				Description:   "The creation time of the pool (RFC 3339).",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"is_hosted": schema.BoolAttribute{
				Computed:      true,
				Description:   "Whether the pool is managed by the service (Microsoft-hosted).",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"is_legacy": schema.BoolAttribute{
				Computed:      true,
				Description:   "Whether the pool is a legacy pool.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"size": schema.Int64Attribute{
				Computed:    true,
				Description: "The current number of agents in the pool.",
			},
			"target_size": schema.Int64Attribute{
				Computed:      true,
				Description:   "The target parallelism of a pool backed by a pool provider; null for regular pools.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"scope": schema.StringAttribute{
				Computed:      true,
				Description:   "The ID of the scope (host) the pool belongs to.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"properties": schema.MapAttribute{
				Computed:      true,
				ElementType:   types.StringType,
				Description:   "The server-managed property bag of the pool.",
				PlanModifiers: []planmodifier.Map{mapplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

// agentPoolIdentityResourceAttributes describes an identity reference.
func agentPoolIdentityResourceAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":           schema.StringAttribute{Computed: true, Description: "The identity ID."},
		"display_name": schema.StringAttribute{Computed: true, Description: "The display name."},
		"unique_name":  schema.StringAttribute{Computed: true, Description: "The unique name (sign-in address or principal name)."},
		"descriptor":   schema.StringAttribute{Computed: true, Description: "The subject descriptor."},
	}
}

// toPool builds the API payload from the planned values. Unset optional
// attributes (null or unknown) are left out so the service applies its default.
func (m agentPoolModel) toPool() *taskagent.TaskAgentPool {
	pool := &taskagent.TaskAgentPool{
		Name:          converter.String(m.Name.ValueString()),
		PoolType:      converter.ToPtr(taskagent.TaskAgentPoolType(strings.ToLower(m.PoolType.ValueString()))),
		AutoProvision: converter.Bool(m.AutoProvision.ValueBool()),
		AutoUpdate:    converter.Bool(m.AutoUpdate.ValueBool()),
	}
	if known(m.AgentCloudID.IsNull(), m.AgentCloudID.IsUnknown()) {
		pool.AgentCloudId = converter.Int(int(m.AgentCloudID.ValueInt64()))
	}
	if known(m.AutoSize.IsNull(), m.AutoSize.IsUnknown()) {
		pool.AutoSize = converter.Bool(m.AutoSize.ValueBool())
	}
	if known(m.Options.IsNull(), m.Options.IsUnknown()) {
		pool.Options = converter.ToPtr(taskagent.TaskAgentPoolOptions(m.Options.ValueString()))
	}
	return pool
}

func known(isNull, isUnknown bool) bool { return !isNull && !isUnknown }

func (r *AgentPoolResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *AgentPoolResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model agentPoolModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args := taskagent.AddAgentPoolArgs{Pool: model.toPool()}

	agentPool, err := r.client.TaskAgentClient.AddAgentPool(r.client.Ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error creating agent pool",
			fmt.Sprintf("creating agent pool in Azure DevOps: %+v", err))
		return
	}

	// auto_update can only be set to false after creation
	if args.Pool.AutoUpdate != nil && !*args.Pool.AutoUpdate {
		// The update replaces the whole pool: carry over what the service chose at creation.
		updatePool := *args.Pool
		if updatePool.AutoSize == nil {
			updatePool.AutoSize = agentPool.AutoSize
		}
		if updatePool.Options == nil {
			updatePool.Options = agentPool.Options
		}
		updateArgs := taskagent.UpdateAgentPoolArgs{
			PoolId: agentPool.Id,
			Pool:   &updatePool,
		}
		agentPool, err = r.client.TaskAgentClient.UpdateAgentPool(r.client.Ctx, updateArgs)
		if err != nil {
			resp.Diagnostics.AddError("Error updating agent pool after creation",
				fmt.Sprintf("updating agent pool in Azure DevOps: %+v", err))
			return
		}
		if err := r.syncPoolStatus(updateArgs); err != nil {
			resp.Diagnostics.AddError("Error syncing agent pool status", err.Error())
			return
		}
	}

	model.ID = types.StringValue(strconv.Itoa(*agentPool.Id))

	if known(model.Metadata.IsNull(), model.Metadata.IsUnknown()) && model.Metadata.ValueString() != "" {
		if err := r.client.PoolMetadataClient.SetPoolMetadata(r.client.Ctx, *agentPool.Id, model.Metadata.ValueString()); err != nil {
			resp.Diagnostics.AddError("Error setting agent pool metadata", err.Error())
			// The pool exists; keep it in state so a retry updates rather than duplicates it.
			resp.Diagnostics.Append(r.readIntoModel(&model)...)
			resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
			return
		}
	}

	if err := r.settle(ctx, &model, expectationFromPlan(model)); err != nil {
		resp.Diagnostics.AddError("Error reading agent pool after creation", err.Error())
		// The pool exists; keep it in state so a retry updates rather than duplicates it.
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), model.ID)...)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *AgentPoolResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model agentPoolModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(r.readIntoModel(&model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if model.ID.IsNull() || model.ID.ValueString() == "" {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *AgentPoolResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan agentPoolModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state agentPoolModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID

	poolID, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid agent pool ID",
			fmt.Sprintf("parse agent pool ID: %+v", err))
		return
	}

	updateArgs := taskagent.UpdateAgentPoolArgs{
		PoolId: &poolID,
		Pool:   plan.toPool(),
	}

	if _, err = r.client.TaskAgentClient.UpdateAgentPool(r.client.Ctx, updateArgs); err != nil {
		resp.Diagnostics.AddError("Error updating agent pool",
			fmt.Sprintf("updating agent pool in Azure DevOps: %+v", err))
		return
	}

	if err := r.syncPoolStatus(updateArgs); err != nil {
		resp.Diagnostics.AddError("Error syncing agent pool status", err.Error())
		return
	}

	if plan.Metadata.ValueString() != state.Metadata.ValueString() {
		if err := r.client.PoolMetadataClient.SetPoolMetadata(r.client.Ctx, poolID, plan.Metadata.ValueString()); err != nil {
			resp.Diagnostics.AddError("Error updating agent pool metadata", err.Error())
			return
		}
	}

	if err := r.settle(ctx, &plan, expectationFromPlan(plan)); err != nil {
		resp.Diagnostics.AddError("Error reading agent pool after update", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *AgentPoolResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model agentPoolModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	poolID, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid agent pool ID",
			fmt.Sprintf("parse agent pool ID: %+v", err))
		return
	}

	if err := r.client.TaskAgentClient.DeleteAgentPool(r.client.Ctx, taskagent.DeleteAgentPoolArgs{PoolId: &poolID}); err != nil {
		resp.Diagnostics.AddError("Error deleting agent pool", err.Error())
		return
	}

	// Wait for pool to be fully deleted
	stateConf := &retry.StateChangeConf{
		Pending: []string{"Waiting"},
		Target:  []string{"Synched"},
		Refresh: func() (interface{}, string, error) {
			s := "Waiting"
			ap, err := r.client.TaskAgentClient.GetAgentPool(r.client.Ctx, taskagent.GetAgentPoolArgs{PoolId: &poolID})
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					s = "Synched"
				} else {
					return nil, "", fmt.Errorf("looking up Agent Pool with ID: %+v", err)
				}
			}
			if ap == nil {
				s = "Synched"
			}
			return s, s, nil
		},
		Timeout:                   5 * time.Minute,
		MinTimeout:                3 * time.Second,
		Delay:                     1 * time.Second,
		ContinuousTargetOccurence: 2,
	}
	if _, err := stateConf.WaitForStateContext(r.client.Ctx); err != nil {
		resp.Diagnostics.AddError("Error waiting for agent pool deletion",
			fmt.Sprintf("waiting for Agent Pool deleted. %v", err))
	}
}

func (r *AgentPoolResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	model := agentPoolModel{
		ID: types.StringValue(req.ID),
	}
	resp.Diagnostics.Append(r.readIntoModel(&model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// readIntoModel fetches the agent pool by the ID in model and populates model fields.
// If the pool is not found (404), model.ID is set to null.
func (r *AgentPoolResource) readIntoModel(model *agentPoolModel) diag.Diagnostics {
	var diags diag.Diagnostics

	poolID, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		diags.AddError("Invalid agent pool ID", fmt.Sprintf("parse agent pool ID: %+v", err))
		return diags
	}

	agentPool, err := r.client.TaskAgentClient.GetAgentPool(r.client.Ctx, taskagent.GetAgentPoolArgs{PoolId: &poolID})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			model.ID = types.StringNull()
			return diags
		}
		diags.AddError("Error reading agent pool",
			fmt.Sprintf("looking up Agent Pool with ID %d. Error: %v", poolID, err))
		return diags
	}

	model.Name = types.StringValue(converter.ToString(agentPool.Name, ""))
	if agentPool.PoolType != nil {
		apiType := string(*agentPool.PoolType)
		// Keep the configured spelling when it only differs in case (the API reports lower case).
		if !model.PoolType.IsNull() && !model.PoolType.IsUnknown() && strings.EqualFold(model.PoolType.ValueString(), apiType) {
			apiType = model.PoolType.ValueString()
		}
		model.PoolType = types.StringValue(apiType)
	}
	if agentPool.AutoProvision != nil {
		model.AutoProvision = types.BoolValue(*agentPool.AutoProvision)
	}
	if agentPool.AutoUpdate != nil {
		model.AutoUpdate = types.BoolValue(*agentPool.AutoUpdate)
	}

	computed, d := flattenAgentPoolComputed(agentPool)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	model.AgentCloudID = computed.AgentCloudID
	autoSize, err := r.readAutoSize(poolID, agentPool, model.AutoSize)
	if err != nil {
		diags.AddError("Error reading agent pool",
			fmt.Sprintf("looking up auto size of Agent Pool %d: %v", poolID, err))
		return diags
	}
	model.AutoSize = autoSize
	model.Options = computed.Options
	model.Owner = computed.Owner
	model.CreatedBy = computed.CreatedBy
	model.CreatedOn = computed.CreatedOn
	model.IsHosted = computed.IsHosted
	model.IsLegacy = computed.IsLegacy
	model.Size = computed.Size
	model.TargetSize = computed.TargetSize
	model.Scope = computed.Scope
	model.Properties = computed.Properties

	metadata, err := r.client.PoolMetadataClient.GetPoolMetadata(r.client.Ctx, poolID)
	if err != nil {
		diags.AddError("Error reading agent pool metadata",
			fmt.Sprintf("reading metadata of Agent Pool %d: %v", poolID, err))
		return diags
	}
	// A pool without metadata reads as empty; keep null (or an explicit "") as configured.
	if metadata != "" || (!model.Metadata.IsNull() && !model.Metadata.IsUnknown() && model.Metadata.ValueString() != "") {
		model.Metadata = types.StringValue(metadata)
	} else if model.Metadata.IsUnknown() {
		model.Metadata = types.StringNull()
	}
	return diags
}

// syncPoolStatus waits for the agent pool to match the desired state.
func (r *AgentPoolResource) syncPoolStatus(params taskagent.UpdateAgentPoolArgs) error {
	stateConf := &retry.StateChangeConf{
		Pending: []string{"Waiting"},
		Target:  []string{"Synched"},
		Refresh: func() (interface{}, string, error) {
			s := "Waiting"
			ap, err := r.client.TaskAgentClient.GetAgentPool(r.client.Ctx, taskagent.GetAgentPoolArgs{PoolId: params.PoolId})
			if err != nil {
				return nil, "", fmt.Errorf("looking up Agent Pool with ID: %+v", err)
			}
			if *ap.AutoUpdate == *params.Pool.AutoUpdate &&
				*ap.AutoProvision == *params.Pool.AutoProvision &&
				*ap.PoolType == *params.Pool.PoolType {
				s = "Synched"
			}
			return s, s, nil
		},
		Timeout:                   5 * time.Minute,
		MinTimeout:                3 * time.Second,
		Delay:                     1 * time.Second,
		ContinuousTargetOccurence: 2,
	}
	if r.settleInterval > 0 { // tests shorten every poll of this resource
		stateConf.MinTimeout, stateConf.Delay = r.settleInterval, r.settleInterval
	}
	if _, err := stateConf.WaitForStateContext(r.client.Ctx); err != nil {
		return fmt.Errorf("waiting for Agent Pool ready. %v", err)
	}
	return nil
}

// readAutoSize returns the pool's autoSize flag (see lookupAgentPoolAutoSize).
// When the list does not (yet) show the pool, the value already in the model is
// kept.
func (r *AgentPoolResource) readAutoSize(poolID int, pool *taskagent.TaskAgentPool, prior types.Bool) (types.Bool, error) {
	autoSize, err := lookupAgentPoolAutoSize(r.client.Ctx, r.client.TaskAgentClient, poolID, pool)
	if err != nil {
		return types.BoolNull(), err
	}
	if autoSize != nil {
		return types.BoolValue(*autoSize), nil
	}
	if prior.IsUnknown() {
		return types.BoolNull(), nil
	}
	return prior, nil
}
