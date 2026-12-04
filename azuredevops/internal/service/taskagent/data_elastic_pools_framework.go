package taskagent

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/elastic"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource              = (*ElasticPoolsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ElasticPoolsDataSource)(nil)
)

// elasticPoolsDataSourceID is the fixed id of the data source: the list is organisation wide.
const elasticPoolsDataSourceID = "elastic-pools"

// ElasticPoolsDataSource is the terraform-plugin-framework data source for
// betterado_elastic_pools.
type ElasticPoolsDataSource struct {
	client *client.AggregatedClient
}

// NewElasticPoolsDataSource returns a new framework data source for betterado_elastic_pools.
func NewElasticPoolsDataSource() datasource.DataSource {
	return &ElasticPoolsDataSource{}
}

// elasticPoolsDataModel is the tfsdk model for the betterado_elastic_pools data source.
type elasticPoolsDataModel struct {
	ID           types.String            `tfsdk:"id"`
	ElasticPools []elasticPoolsItemModel `tfsdk:"elastic_pools"`
}

// elasticPoolsItemModel is one elastic pool of the list.
type elasticPoolsItemModel struct {
	PoolID               types.Int64  `tfsdk:"pool_id"`
	AzureResourceID      types.String `tfsdk:"azure_resource_id"`
	ServiceEndpointID    types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointScope types.String `tfsdk:"service_endpoint_scope"`
	DesiredIdle          types.Int64  `tfsdk:"desired_idle"`
	DesiredSize          types.Int64  `tfsdk:"desired_size"`
	MaxCapacity          types.Int64  `tfsdk:"max_capacity"`
	MaxSavedNodeCount    types.Int64  `tfsdk:"max_saved_node_count"`
	OrchestrationType    types.String `tfsdk:"orchestration_type"`
	OsType               types.String `tfsdk:"os_type"`
	RecycleAfterEachUse  types.Bool   `tfsdk:"recycle_after_each_use"`
	AgentInteractiveUI   types.Bool   `tfsdk:"agent_interactive_ui"`
	TimeToLiveMinutes    types.Int64  `tfsdk:"time_to_live_minutes"`
	SizingAttempts       types.Int64  `tfsdk:"sizing_attempts"`
	State                types.String `tfsdk:"state"`
	OfflineSince         types.String `tfsdk:"offline_since"`
}

func (d *ElasticPoolsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_elastic_pools"
}

func (d *ElasticPoolsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the elastic pools (virtual machine scale set agent pools) of the organization.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the data source.",
			},
			"elastic_pools": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The elastic pools of the organization, ordered by pool id. Empty when the organization has none.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"pool_id": schema.Int64Attribute{
							Computed:    true,
							Description: "The ID of the agent pool associated with the elastic pool.",
						},
						"azure_resource_id": schema.StringAttribute{
							Computed:    true,
							Description: "The Azure resource ID of the virtual machine scale set.",
						},
						"service_endpoint_id": schema.StringAttribute{
							Computed:    true,
							Description: "The ID of the service endpoint used to connect to the Azure subscription.",
						},
						"service_endpoint_scope": schema.StringAttribute{
							Computed:    true,
							Description: "The ID of the project the service endpoint belongs to.",
						},
						"desired_idle": schema.Int64Attribute{
							Computed:    true,
							Description: "Number of agents kept ready waiting for jobs.",
						},
						"desired_size": schema.Int64Attribute{
							Computed:    true,
							Description: "The desired size of the pool.",
						},
						"max_capacity": schema.Int64Attribute{
							Computed:    true,
							Description: "Maximum number of nodes in the elastic pool.",
						},
						"max_saved_node_count": schema.Int64Attribute{
							Computed:    true,
							Description: "Number of failed nodes kept in the pool for investigation.",
						},
						"orchestration_type": schema.StringAttribute{
							Computed:    true,
							Description: "The orchestration type of the scale set (uniform or flexible).",
						},
						"os_type": schema.StringAttribute{
							Computed:    true,
							Description: "The operating system type of the nodes (windows or linux).",
						},
						"recycle_after_each_use": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether a node is discarded after each job.",
						},
						"agent_interactive_ui": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether agents are configured to run with an interactive UI.",
						},
						"time_to_live_minutes": schema.Int64Attribute{
							Computed:    true,
							Description: "The minimum time in minutes to keep idle agents alive.",
						},
						"sizing_attempts": schema.Int64Attribute{
							Computed:    true,
							Description: "The number of sizing attempts executed while trying to reach the desired size.",
						},
						"state": schema.StringAttribute{
							Computed:    true,
							Description: "The state of the elastic pool (online, offline, unhealthy or new).",
						},
						"offline_since": schema.StringAttribute{
							Computed:    true,
							Description: "When the pool was first detected to be offline (RFC 3339, UTC); null when it is not offline.",
						},
					},
				},
			},
		},
	}
}

func (d *ElasticPoolsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *ElasticPoolsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	pools, err := d.client.ElasticClient.GetElasticPools(d.client.Ctx, elastic.GetElasticPoolsArgs{})
	if err != nil {
		resp.Diagnostics.AddError("Error reading elastic pools", fmt.Sprintf("listing elastic pools: %+v", err))
		return
	}

	model := elasticPoolsDataModel{
		ID:           types.StringValue(elasticPoolsDataSourceID),
		ElasticPools: flattenElasticPoolsList(pools),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// flattenElasticPoolsList converts the API pools, ordered by pool id so the list is stable between reads.
func flattenElasticPoolsList(pools *[]elastic.ElasticPool) []elasticPoolsItemModel {
	if pools == nil {
		return []elasticPoolsItemModel{}
	}
	items := make([]elasticPoolsItemModel, 0, len(*pools))
	for _, pool := range *pools {
		item := elasticPoolsItemModel{
			PoolID:              int64Ptr(pool.PoolId),
			AzureResourceID:     stringPtr(pool.AzureId),
			DesiredIdle:         int64Ptr(pool.DesiredIdle),
			DesiredSize:         int64Ptr(pool.DesiredSize),
			MaxCapacity:         int64Ptr(pool.MaxCapacity),
			MaxSavedNodeCount:   int64Ptr(pool.MaxSavedNodeCount),
			RecycleAfterEachUse: boolPtr(pool.RecycleAfterEachUse),
			AgentInteractiveUI:  boolPtr(pool.AgentInteractiveUI),
			TimeToLiveMinutes:   int64Ptr(pool.TimeToLiveMinutes),
			SizingAttempts:      int64Ptr(pool.SizingAttempts),
			OfflineSince:        taskagentTimeOrNull(pool.OfflineSince),
		}
		item.ServiceEndpointID = types.StringNull()
		if pool.ServiceEndpointId != nil {
			item.ServiceEndpointID = types.StringValue(pool.ServiceEndpointId.String())
		}
		item.ServiceEndpointScope = types.StringNull()
		if pool.ServiceEndpointScope != nil {
			item.ServiceEndpointScope = types.StringValue(pool.ServiceEndpointScope.String())
		}
		item.OrchestrationType = types.StringNull()
		if pool.OrchestrationType != nil {
			item.OrchestrationType = types.StringValue(string(*pool.OrchestrationType))
		}
		item.OsType = types.StringNull()
		if pool.OsType != nil {
			item.OsType = types.StringValue(string(*pool.OsType))
		}
		item.State = types.StringNull()
		if pool.State != nil {
			item.State = types.StringValue(string(*pool.State))
		}
		items = append(items, item)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].PoolID.ValueInt64() < items[j].PoolID.ValueInt64() })
	return items
}

// taskagentTimeOrNull renders a service timestamp as RFC 3339 in UTC, or null when absent.
func taskagentTimeOrNull(t *azuredevops.Time) types.String {
	if t == nil || t.Time.IsZero() {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339Nano))
}
