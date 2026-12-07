package taskagent

import (
	"context"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/elastic"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource              = (*ElasticNodesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ElasticNodesDataSource)(nil)
)

// elasticNodeStateFilterValues are the node states the service accepts for the state filter.
var elasticNodeStateFilterValues = []string{
	string(elastic.ElasticNodeStateValues.None),
	string(elastic.ElasticNodeStateValues.New),
	string(elastic.ElasticNodeStateValues.CreatingCompute),
	string(elastic.ElasticNodeStateValues.StartingAgent),
	string(elastic.ElasticNodeStateValues.Idle),
	string(elastic.ElasticNodeStateValues.Assigned),
	string(elastic.ElasticNodeStateValues.Offline),
	string(elastic.ElasticNodeStateValues.PendingReimage),
	string(elastic.ElasticNodeStateValues.PendingDelete),
	string(elastic.ElasticNodeStateValues.Saved),
	string(elastic.ElasticNodeStateValues.DeletingCompute),
	string(elastic.ElasticNodeStateValues.Deleted),
	string(elastic.ElasticNodeStateValues.Lost),
	string(elastic.ElasticNodeStateValues.ReimagingCompute),
	string(elastic.ElasticNodeStateValues.RestartingAgent),
	string(elastic.ElasticNodeStateValues.FailedToStartPendingDelete),
	string(elastic.ElasticNodeStateValues.FailedToRestartPendingDelete),
	string(elastic.ElasticNodeStateValues.FailedVMPendingDelete),
	string(elastic.ElasticNodeStateValues.AssignedPendingDelete),
	string(elastic.ElasticNodeStateValues.RetryDelete),
}

// ElasticNodesDataSource is the terraform-plugin-framework data source for
// betterado_elastic_nodes.
type ElasticNodesDataSource struct {
	client *client.AggregatedClient
}

// NewElasticNodesDataSource returns a new framework data source for betterado_elastic_nodes.
func NewElasticNodesDataSource() datasource.DataSource {
	return &ElasticNodesDataSource{}
}

// elasticNodesDataModel is the tfsdk model for the betterado_elastic_nodes data source.
type elasticNodesDataModel struct {
	ID     types.String            `tfsdk:"id"`
	PoolID types.Int64             `tfsdk:"pool_id"`
	State  types.String            `tfsdk:"state"`
	Nodes  []elasticNodesItemModel `tfsdk:"nodes"`
}

// elasticNodesItemModel is one node of the list.
type elasticNodesItemModel struct {
	ID             types.Int64  `tfsdk:"id"`
	Name           types.String `tfsdk:"name"`
	PoolID         types.Int64  `tfsdk:"pool_id"`
	AgentID        types.Int64  `tfsdk:"agent_id"`
	AgentState     types.String `tfsdk:"agent_state"`
	ComputeID      types.String `tfsdk:"compute_id"`
	ComputeState   types.String `tfsdk:"compute_state"`
	DesiredState   types.String `tfsdk:"desired_state"`
	RequestID      types.Int64  `tfsdk:"request_id"`
	State          types.String `tfsdk:"state"`
	StateChangedOn types.String `tfsdk:"state_changed_on"`
}

func (d *ElasticNodesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_elastic_nodes"
}

func (d *ElasticNodesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the nodes of an elastic pool (virtual machine scale set agent pool).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the data source (the pool id, followed by the state filter when one is set).",
			},
			"pool_id": schema.Int64Attribute{
				Required:    true,
				Description: "The ID of the elastic pool (the agent pool id).",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"state": schema.StringAttribute{
				Optional:    true,
				Description: "Only list the nodes in this state, for example idle, assigned or pendingDelete.",
				Validators:  []validator.String{stringvalidator.OneOf(elasticNodeStateFilterValues...)},
			},
			"nodes": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The nodes of the pool, ordered by node id. Empty when the pool has no nodes or is not an elastic pool.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.Int64Attribute{
							Computed:    true,
							Description: "The unique ID of the node.",
						},
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "The computer name of the node.",
						},
						"pool_id": schema.Int64Attribute{
							Computed:    true,
							Description: "The ID of the pool the node belongs to.",
						},
						"agent_id": schema.Int64Attribute{
							Computed:    true,
							Description: "The ID of the agent running on the node.",
						},
						"agent_state": schema.StringAttribute{
							Computed:    true,
							Description: "The state of the agent (none, enabled, online or assigned).",
						},
						"compute_id": schema.StringAttribute{
							Computed:    true,
							Description: "The instance ID of the node in the scale set.",
						},
						"compute_state": schema.StringAttribute{
							Computed:    true,
							Description: "The state of the compute host (for example healthy, creating or failed).",
						},
						"desired_state": schema.StringAttribute{
							Computed:    true,
							Description: "The state a user forced the node into, if any.",
						},
						"request_id": schema.Int64Attribute{
							Computed:    true,
							Description: "The ID of the last job request assigned to the agent.",
						},
						"state": schema.StringAttribute{
							Computed:    true,
							Description: "The state of the node.",
						},
						"state_changed_on": schema.StringAttribute{
							Computed:    true,
							Description: "When the state last changed (RFC 3339, UTC).",
						},
					},
				},
			},
		},
	}
}

func (d *ElasticNodesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *ElasticNodesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model elasticNodesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	poolID := int(model.PoolID.ValueInt64())
	args := elastic.GetElasticNodesArgs{PoolId: &poolID}
	id := fmt.Sprintf("%d", poolID)
	if !model.State.IsNull() && !model.State.IsUnknown() {
		state := elastic.ElasticNodeState(model.State.ValueString())
		args.State = &state
		id = fmt.Sprintf("%d/%s", poolID, state)
	}

	nodes, err := d.client.ElasticClient.GetElasticNodes(d.client.Ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error reading elastic nodes",
			fmt.Sprintf("listing the nodes of elastic pool %d: %+v", poolID, err))
		return
	}

	model.ID = types.StringValue(id)
	model.Nodes = flattenElasticNodesList(nodes)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// flattenElasticNodesList converts the API nodes, ordered by node id so the list is stable between reads.
func flattenElasticNodesList(nodes *[]elastic.ElasticNode) []elasticNodesItemModel {
	if nodes == nil {
		return []elasticNodesItemModel{}
	}
	items := make([]elasticNodesItemModel, 0, len(*nodes))
	for _, node := range *nodes {
		item := elasticNodesItemModel{
			ID:             int64Ptr(node.Id),
			Name:           stringPtr(node.Name),
			PoolID:         int64Ptr(node.PoolId),
			AgentID:        int64Ptr(node.AgentId),
			ComputeID:      stringPtr(node.ComputeId),
			StateChangedOn: taskagentTimeOrNull(node.StateChangedOn),
			AgentState:     types.StringNull(),
			ComputeState:   types.StringNull(),
			DesiredState:   types.StringNull(),
			State:          types.StringNull(),
			RequestID:      types.Int64Null(),
		}
		if node.AgentState != nil {
			item.AgentState = types.StringValue(string(*node.AgentState))
		}
		if node.ComputeState != nil {
			item.ComputeState = types.StringValue(string(*node.ComputeState))
		}
		if node.DesiredState != nil {
			item.DesiredState = types.StringValue(string(*node.DesiredState))
		}
		if node.State != nil {
			item.State = types.StringValue(string(*node.State))
		}
		if node.RequestId != nil {
			item.RequestID = types.Int64Value(int64(*node.RequestId))
		}
		items = append(items, item)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].ID.ValueInt64() < items[j].ID.ValueInt64() })
	return items
}
