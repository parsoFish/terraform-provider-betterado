package taskagent

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/elastic"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource              = (*ElasticPoolDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ElasticPoolDataSource)(nil)
)

// ElasticPoolDataSource is the terraform-plugin-framework data source for
// betterado_elastic_pool.
type ElasticPoolDataSource struct {
	client *client.AggregatedClient
}

// NewElasticPoolDataSource returns a new framework data source for betterado_elastic_pool.
func NewElasticPoolDataSource() datasource.DataSource {
	return &ElasticPoolDataSource{}
}

// elasticPoolDataModel is the tfsdk model for the data source.
type elasticPoolDataModel struct {
	ID                   types.String `tfsdk:"id"`
	PoolID               types.Int64  `tfsdk:"pool_id"`
	Name                 types.String `tfsdk:"name"`
	AzureResourceID      types.String `tfsdk:"azure_resource_id"`
	ServiceEndpointID    types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointScope types.String `tfsdk:"service_endpoint_scope"`
	DesiredIdle          types.Int64  `tfsdk:"desired_idle"`
	MaxCapacity          types.Int64  `tfsdk:"max_capacity"`
	RecycleAfterEachUse  types.Bool   `tfsdk:"recycle_after_each_use"`
	AgentInteractiveUI   types.Bool   `tfsdk:"agent_interactive_ui"`
	TimeToLiveMinutes    types.Int64  `tfsdk:"time_to_live_minutes"`
	AutoProvision        types.Bool   `tfsdk:"auto_provision"`
	AutoUpdate           types.Bool   `tfsdk:"auto_update"`
	OsType               types.String `tfsdk:"os_type"`
	MaxSavedNodeCount    types.Int64  `tfsdk:"max_saved_node_count"`
	OrchestrationType    types.String `tfsdk:"orchestration_type"`
	AutoSize             types.Bool   `tfsdk:"auto_size"`
	DesiredSize          types.Int64  `tfsdk:"desired_size"`
	OfflineSince         types.String `tfsdk:"offline_since"`
	SizingAttempts       types.Int64  `tfsdk:"sizing_attempts"`
	State                types.String `tfsdk:"state"`
	Options              types.String `tfsdk:"options"`
	Size                 types.Int64  `tfsdk:"size"`
	TargetSize           types.Int64  `tfsdk:"target_size"`
	CreatedOn            types.String `tfsdk:"created_on"`
	CreatedBy            types.Object `tfsdk:"created_by"`
	Owner                types.Object `tfsdk:"owner"`
	IsHosted             types.Bool   `tfsdk:"is_hosted"`
	IsLegacy             types.Bool   `tfsdk:"is_legacy"`
	Scope                types.String `tfsdk:"scope"`
	Properties           types.Map    `tfsdk:"properties"`
}

func (d *ElasticPoolDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_elastic_pool"
}

func (d *ElasticPoolDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) schema.Attribute { return schema.StringAttribute{Computed: true, Description: desc} }
	num := func(desc string) schema.Attribute { return schema.Int64Attribute{Computed: true, Description: desc} }
	flag := func(desc string) schema.Attribute { return schema.BoolAttribute{Computed: true, Description: desc} }
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an existing Azure DevOps Elastic Pool (VMSS agent pool).",
		Attributes: map[string]schema.Attribute{
			"id": str("The ID of the elastic pool (the ID of its agent pool)."),
			"pool_id": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "The numeric ID of the elastic pool. Exactly one of `name` and `pool_id` must be set.",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the elastic pool. Exactly one of `name` and `pool_id` must be set.",
				Validators: []validator.String{
					agentPoolNameNotBlank{},
					stringvalidator.ExactlyOneOf(path.MatchRoot("pool_id")),
				},
			},
			"azure_resource_id":      str("The Azure resource ID of the virtual machine scale set."),
			"service_endpoint_id":    str("The ID of the service endpoint used to connect to the Azure subscription containing the scale set."),
			"service_endpoint_scope": str("The ID of the project where the service endpoint is defined."),
			"desired_idle":           num("Number of agents to have ready waiting for jobs."),
			"max_capacity":           num("Maximum number of machines in the elastic pool."),
			"recycle_after_each_use": flag("Whether the agent is recycled after each use."),
			"agent_interactive_ui":   flag("Whether agents are configured to run with interactive UI."),
			"time_to_live_minutes":   num("The time in minutes idle agents are kept alive."),
			"auto_provision":         flag("Whether a queue is automatically provisioned for the pool in every project."),
			"auto_update":            flag("Whether agents in the pool are automatically updated."),
			"os_type":                str("The operating system of the scale set's machines: `windows` or `linux`."),
			"max_saved_node_count":   num("The number of machines kept in the pool after a failure, for investigation."),
			"orchestration_type":     str("The orchestration mode of the scale set: `uniform` or `flexible`."),
			"auto_size":              flag("Whether the backing agent pool autosizes itself."),
			"desired_size":           num("The size the service is currently sizing the pool to."),
			"offline_since":          str("The time the pool was first detected offline (RFC 3339); null while it is online."),
			"sizing_attempts":        num("The number of sizing attempts made while trying to reach the desired size."),
			"state":                  str("The state of the pool: `online`, `offline`, `unhealthy` or `new`."),
			"options":                str("The options flags of the backing agent pool."),
			"size":                   num("The current number of agents in the pool."),
			"target_size":            num("The target parallelism of the backing agent pool; null for pools without a pool provider."),
			"created_on":             str("The creation time of the backing agent pool (RFC 3339)."),
			"created_by": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The identity that created the pool.",
				Attributes:  agentPoolIdentityDataSourceAttributes(),
			},
			"owner": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The owner (administrator) identity of the pool.",
				Attributes:  agentPoolIdentityDataSourceAttributes(),
			},
			"is_hosted": flag("Whether the backing agent pool is managed by the service (Microsoft-hosted)."),
			"is_legacy": flag("Whether the backing agent pool is a legacy pool."),
			"scope":     str("The ID of the scope (host) the backing agent pool belongs to."),
			"properties": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The server-managed property bag of the backing agent pool.",
			},
		},
	}
}

func (d *ElasticPoolDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *ElasticPoolDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model elasticPoolDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	poolID, err := d.resolvePoolID(model)
	if err != nil {
		resp.Diagnostics.AddError("Elastic pool not found", err.Error())
		return
	}

	ep, err := d.client.ElasticClient.GetElasticPool(d.client.Ctx, elastic.GetElasticPoolArgs{PoolId: &poolID})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Elastic pool not found",
				fmt.Sprintf("Unable to find an elastic pool with id %d (a pool that is not backed by a scale set is not an elastic pool)", poolID))
			return
		}
		resp.Diagnostics.AddError("Error reading elastic pool", fmt.Sprintf("looking up Elastic Pool with ID %d: %v", poolID, err))
		return
	}
	if ep == nil {
		resp.Diagnostics.AddError("Elastic pool not found", fmt.Sprintf("Unable to find an elastic pool with id %d", poolID))
		return
	}
	pool, err := d.client.TaskAgentClient.GetAgentPool(d.client.Ctx, taskagent.GetAgentPoolArgs{PoolId: &poolID})
	if err != nil {
		resp.Diagnostics.AddError("Error reading agent pool", fmt.Sprintf("looking up Agent Pool with ID %d: %v", poolID, err))
		return
	}
	if pool == nil {
		resp.Diagnostics.AddError("Elastic pool not found", fmt.Sprintf("Unable to find the agent pool of elastic pool %d", poolID))
		return
	}
	autoSize, err := lookupAgentPoolAutoSize(d.client.Ctx, d.client.TaskAgentClient, poolID, pool)
	if err != nil {
		resp.Diagnostics.AddError("Error reading agent pool",
			fmt.Sprintf("looking up auto size of Agent Pool %d: %v", poolID, err))
		return
	}

	view, diags := flattenElasticPool(ep, pool, autoSize)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, newElasticPoolDataModel(poolID, view))...)
}

// resolvePoolID returns pool_id, or the id of the pool named in name.
func (d *ElasticPoolDataSource) resolvePoolID(model elasticPoolDataModel) (int, error) {
	if !model.PoolID.IsNull() && !model.PoolID.IsUnknown() {
		return int(model.PoolID.ValueInt64()), nil
	}
	name := model.Name.ValueString()
	pools, err := d.client.TaskAgentClient.GetAgentPools(d.client.Ctx, taskagent.GetAgentPoolsArgs{PoolName: converter.String(name)})
	if err != nil {
		return 0, fmt.Errorf("looking up agent pools named %q: %w", name, err)
	}
	var ids []int
	if pools != nil {
		for _, p := range *pools {
			if p.Id != nil && p.Name != nil && *p.Name == name {
				ids = append(ids, *p.Id)
			}
		}
	}
	switch len(ids) {
	case 0:
		return 0, fmt.Errorf("unable to find a pool with name: %s", name)
	case 1:
		return ids[0], nil
	default:
		return 0, fmt.Errorf("found %d pools named %q (ids %v); use pool_id", len(ids), name, ids)
	}
}

func newElasticPoolDataModel(poolID int, v elasticPoolView) *elasticPoolDataModel {
	return &elasticPoolDataModel{
		ID:                   types.StringValue(strconv.Itoa(poolID)),
		PoolID:               types.Int64Value(int64(poolID)),
		Name:                 v.Name,
		AzureResourceID:      v.AzureResourceID,
		ServiceEndpointID:    v.ServiceEndpointID,
		ServiceEndpointScope: v.ServiceEndpointScope,
		DesiredIdle:          v.DesiredIdle,
		MaxCapacity:          v.MaxCapacity,
		RecycleAfterEachUse:  v.RecycleAfterEachUse,
		AgentInteractiveUI:   v.AgentInteractiveUI,
		TimeToLiveMinutes:    v.TimeToLiveMinutes,
		AutoProvision:        v.AutoProvision,
		AutoUpdate:           v.AutoUpdate,
		OsType:               v.OsType,
		MaxSavedNodeCount:    v.MaxSavedNodeCount,
		OrchestrationType:    v.OrchestrationType,
		AutoSize:             v.Backing.AutoSize,
		DesiredSize:          v.DesiredSize,
		OfflineSince:         v.OfflineSince,
		SizingAttempts:       v.SizingAttempts,
		State:                v.State,
		Options:              v.Backing.Options,
		Size:                 v.Backing.Size,
		TargetSize:           v.Backing.TargetSize,
		CreatedOn:            v.Backing.CreatedOn,
		CreatedBy:            v.Backing.CreatedBy,
		Owner:                v.Backing.Owner,
		IsHosted:             v.Backing.IsHosted,
		IsLegacy:             v.Backing.IsLegacy,
		Scope:                v.Backing.Scope,
		Properties:           v.Backing.Properties,
	}
}
