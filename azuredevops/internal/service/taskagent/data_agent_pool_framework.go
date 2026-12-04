package taskagent

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource              = (*AgentPoolDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*AgentPoolDataSource)(nil)
)

// AgentPoolDataSource is the terraform-plugin-framework data source for
// betterado_agent_pool.
type AgentPoolDataSource struct {
	client *client.AggregatedClient
}

// NewAgentPoolDataSource returns a new framework data source for betterado_agent_pool.
func NewAgentPoolDataSource() datasource.DataSource {
	return &AgentPoolDataSource{}
}

// agentPoolDataModel is the tfsdk model for the data source.
type agentPoolDataModel struct {
	ID            types.String `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	PoolType      types.String `tfsdk:"pool_type"`
	AutoProvision types.Bool   `tfsdk:"auto_provision"`
	AutoUpdate    types.Bool   `tfsdk:"auto_update"`
	PoolID        types.Int64  `tfsdk:"pool_id"`
	AgentCloudID  types.Int64  `tfsdk:"agent_cloud_id"`
	AutoSize      types.Bool   `tfsdk:"auto_size"`
	Options       types.String `tfsdk:"options"`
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

func (d *AgentPoolDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_agent_pool"
}

func (d *AgentPoolDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an existing Azure DevOps Agent Pool.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the agent pool.",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the agent pool. Exactly one of `name` and `pool_id` must be set.",
				Validators: []validator.String{
					agentPoolNameNotBlank{},
					stringvalidator.ExactlyOneOf(path.MatchRoot("pool_id")),
				},
			},
			"pool_id": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "The numeric ID of the agent pool. Exactly one of `name` and `pool_id` must be set.",
			},
			"pool_type": schema.StringAttribute{
				Computed:    true,
				Description: "The type of the agent pool (Automation or Deployment).",
			},
			"auto_provision": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the agent pool is automatically provisioned.",
			},
			"auto_update": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether agents in the pool are automatically updated.",
			},
			"agent_cloud_id": schema.Int64Attribute{
				Computed:    true,
				Description: "The ID of the agent cloud the pool is associated with.",
			},
			"auto_size": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the pool autosizes itself based on the agent cloud provider settings.",
			},
			"options": schema.StringAttribute{
				Computed:    true,
				Description: "Additional pool settings (none, elasticPool, singleUseAgents, preserveAgentOnJobFailure).",
			},
			"owner": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The owner (administrator) identity of the pool.",
				Attributes:  agentPoolIdentityDataSourceAttributes(),
			},
			"created_by": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The identity that created the pool.",
				Attributes:  agentPoolIdentityDataSourceAttributes(),
			},
			"created_on": schema.StringAttribute{
				Computed:    true,
				Description: "The creation time of the pool (RFC 3339).",
			},
			"is_hosted": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the pool is managed by the service (Microsoft-hosted).",
			},
			"is_legacy": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the pool is a legacy pool.",
			},
			"size": schema.Int64Attribute{
				Computed:    true,
				Description: "The current number of agents in the pool.",
			},
			"target_size": schema.Int64Attribute{
				Computed:    true,
				Description: "The target parallelism of a pool backed by a pool provider; null for regular pools.",
			},
			"scope": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the scope (host) the pool belongs to.",
			},
			"properties": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The server-managed property bag of the pool.",
			},
		},
	}
}

// agentPoolIdentityDataSourceAttributes describes an identity reference.
func agentPoolIdentityDataSourceAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":           schema.StringAttribute{Computed: true, Description: "The identity ID."},
		"display_name": schema.StringAttribute{Computed: true, Description: "The display name."},
		"unique_name":  schema.StringAttribute{Computed: true, Description: "The unique name (sign-in address or principal name)."},
		"descriptor":   schema.StringAttribute{Computed: true, Description: "The subject descriptor."},
	}
}

func (d *AgentPoolDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *AgentPoolDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model agentPoolDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	pool := d.lookupPool(model, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(strconv.Itoa(*pool.Id))
	model.PoolID = types.Int64Value(int64(*pool.Id))
	model.Name = types.StringValue(converter.ToString(pool.Name, ""))
	if pool.PoolType != nil {
		model.PoolType = types.StringValue(string(*pool.PoolType))
	}
	if pool.AutoProvision != nil {
		model.AutoProvision = types.BoolValue(*pool.AutoProvision)
	}
	if pool.AutoUpdate != nil {
		model.AutoUpdate = types.BoolValue(*pool.AutoUpdate)
	}

	autoSize, err := lookupAgentPoolAutoSize(d.client.Ctx, d.client.TaskAgentClient, *pool.Id, pool)
	if err != nil {
		resp.Diagnostics.AddError("Error reading agent pool",
			fmt.Sprintf("looking up auto size of Agent Pool %d: %v", *pool.Id, err))
		return
	}
	resolved := *pool
	resolved.AutoSize = autoSize

	computed, diags := flattenAgentPoolComputed(&resolved)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.AgentCloudID = computed.AgentCloudID
	model.AutoSize = computed.AutoSize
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

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// lookupPool finds the pool by id when pool_id is set, otherwise by name.
func (d *AgentPoolDataSource) lookupPool(model agentPoolDataModel, diags *diag.Diagnostics) *taskagent.TaskAgentPool {
	if !model.PoolID.IsNull() && !model.PoolID.IsUnknown() {
		id := int(model.PoolID.ValueInt64())
		pool, err := d.client.TaskAgentClient.GetAgentPool(d.client.Ctx, taskagent.GetAgentPoolArgs{PoolId: &id})
		if err != nil {
			if utils.ResponseWasNotFound(err) {
				diags.AddError("Agent pool not found", fmt.Sprintf("Unable to find agent pool with id: %d", id))
				return nil
			}
			diags.AddError("Error reading agent pool", err.Error())
			return nil
		}
		if pool == nil || pool.Id == nil {
			diags.AddError("Agent pool not found", fmt.Sprintf("Unable to find agent pool with id: %d", id))
			return nil
		}
		return pool
	}

	poolName := model.Name.ValueString()
	agentPools, err := d.client.TaskAgentClient.GetAgentPools(d.client.Ctx, taskagent.GetAgentPoolsArgs{
		PoolName: converter.String(poolName),
	})
	if err != nil {
		diags.AddError("Error reading agent pools", err.Error())
		return nil
	}
	if agentPools == nil || len(*agentPools) == 0 {
		diags.AddError("Agent pool not found",
			fmt.Sprintf("Unable to find agent pool with name: %s", poolName))
		return nil
	}
	if len(*agentPools) > 1 {
		diags.AddError("Multiple agent pools found",
			fmt.Sprintf("Found multiple agent pools for name: %s. Agent pools found: %+v", poolName, agentPools))
		return nil
	}
	return &(*agentPools)[0]
}
