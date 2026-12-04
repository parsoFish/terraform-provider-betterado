package taskagent

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource              = (*AgentQueueDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*AgentQueueDataSource)(nil)

	_ datasource.DataSourceWithConfigValidators = (*AgentQueueDataSource)(nil)
)

// AgentQueueDataSource is the terraform-plugin-framework data source for betterado_agent_queue.
type AgentQueueDataSource struct {
	client *client.AggregatedClient
}

// NewAgentQueueDataSource returns a new framework data source for betterado_agent_queue.
func NewAgentQueueDataSource() datasource.DataSource {
	return &AgentQueueDataSource{}
}

// agentQueueDataModel is the tfsdk model for the data source.
type agentQueueDataModel struct {
	ID           types.String `tfsdk:"id"`
	ProjectID    types.String `tfsdk:"project_id"`
	Name         types.String `tfsdk:"name"`
	QueueID      types.Int64  `tfsdk:"queue_id"`
	AgentPoolID  types.Int64  `tfsdk:"agent_pool_id"`
	PoolName     types.String `tfsdk:"pool_name"`
	PoolIsHosted types.Bool   `tfsdk:"pool_is_hosted"`
	PoolIsLegacy types.Bool   `tfsdk:"pool_is_legacy"`
	PoolType     types.String `tfsdk:"pool_type"`
	PoolOptions  types.String `tfsdk:"pool_options"`
	PoolScope    types.String `tfsdk:"pool_scope"`
	PoolSize     types.Int64  `tfsdk:"pool_size"`
}

// ConfigValidators requires exactly one lookup key: the queue name or the queue id.
func (d *AgentQueueDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("name"), path.MatchRoot("queue_id")),
	}
}

func (d *AgentQueueDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_agent_queue"
}

func (d *AgentQueueDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an existing Azure DevOps Agent Queue.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the agent queue.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the agent queue to look up. Exactly one of name and queue_id must be set.",
			},
			"queue_id": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID of the agent queue to look up. Exactly one of name and queue_id must be set.",
			},
			"agent_pool_id": schema.Int64Attribute{
				Computed:    true,
				Description: "The ID of the underlying agent pool.",
			},
			"pool_name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the underlying agent pool.",
			},
			"pool_is_hosted": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the underlying agent pool is managed by the service (Microsoft-hosted).",
			},
			"pool_is_legacy": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the underlying agent pool is a legacy pool.",
			},
			"pool_type": schema.StringAttribute{
				Computed:    true,
				Description: "The type of the underlying agent pool (automation or deployment).",
			},
			"pool_options": schema.StringAttribute{
				Computed:    true,
				Description: "Additional settings of the underlying agent pool.",
			},
			"pool_scope": schema.StringAttribute{
				Computed:    true,
				Description: "The scope (organization or project id) the underlying agent pool belongs to.",
			},
			"pool_size": schema.Int64Attribute{
				Computed:    true,
				Description: "The current number of agents in the underlying agent pool.",
			},
		},
	}
}

func (d *AgentQueueDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *AgentQueueDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model agentQueueDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()

	queue, diags := d.lookupQueue(ctx, projectID, model)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(strconv.Itoa(*queue.Id))
	model.QueueID = types.Int64Value(int64(*queue.Id))
	model.Name = types.StringNull()
	if queue.Name != nil {
		model.Name = types.StringValue(*queue.Name)
	}
	pool := flattenQueuePool(queue.Pool)
	model.AgentPoolID = pool.ID
	model.PoolName = pool.Name
	model.PoolIsHosted = pool.IsHosted
	model.PoolIsLegacy = pool.IsLegacy
	model.PoolType = pool.PoolType
	model.PoolOptions = pool.Options
	model.PoolScope = pool.Scope
	model.PoolSize = pool.Size
	if queue.ProjectId != nil {
		model.ProjectID = types.StringValue(queue.ProjectId.String())
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// lookupQueue finds the queue by id when queue_id is set, otherwise by name.
func (d *AgentQueueDataSource) lookupQueue(_ context.Context, projectID string, model agentQueueDataModel) (*taskagent.TaskAgentQueue, diag.Diagnostics) {
	var diags diag.Diagnostics

	if !model.QueueID.IsNull() && !model.QueueID.IsUnknown() {
		queueID := int(model.QueueID.ValueInt64())
		queue, err := d.client.TaskAgentClient.GetAgentQueue(d.client.Ctx, taskagent.GetAgentQueueArgs{
			QueueId: &queueID,
			Project: &projectID,
		})
		if err != nil {
			if utils.ResponseWasNotFound(err) {
				diags.AddError("Agent queue not found",
					fmt.Sprintf("Unable to find agent queue with id: %d in project: %s", queueID, projectID))
				return nil, diags
			}
			diags.AddError("Error reading agent queue", err.Error())
			return nil, diags
		}
		if queue == nil || queue.Id == nil {
			diags.AddError("Agent queue not found",
				fmt.Sprintf("Unable to find agent queue with id: %d in project: %s", queueID, projectID))
			return nil, diags
		}
		return queue, diags
	}

	name := model.Name.ValueString()
	agentQueues, err := d.client.TaskAgentClient.GetAgentQueues(d.client.Ctx, taskagent.GetAgentQueuesArgs{
		Project:   &projectID,
		QueueName: &name,
	})
	if err != nil {
		diags.AddError("Error reading agent queues", err.Error())
		return nil, diags
	}
	if agentQueues == nil || len(*agentQueues) == 0 {
		diags.AddError("Agent queue not found",
			fmt.Sprintf("Unable to find agent queue with name: %s in project: %s", name, projectID))
		return nil, diags
	}
	if len(*agentQueues) > 1 {
		diags.AddError("Multiple agent queues found",
			fmt.Sprintf("Found multiple agent queues for name: %s in project: %s", name, projectID))
		return nil, diags
	}
	queue := (*agentQueues)[0]
	if queue.Id == nil {
		diags.AddError("Error reading agent queues", "the service returned a queue without an id")
		return nil, diags
	}
	return &queue, diags
}
