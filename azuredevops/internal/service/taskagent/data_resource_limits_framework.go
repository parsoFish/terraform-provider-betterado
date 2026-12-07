package taskagent

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/taskagentorgextras"
)

// resourceLimitsDataSourceID is the fixed id of the organisation-wide list.
const resourceLimitsDataSourceID = "resource-limits"

var (
	_ datasource.DataSource              = (*resourceLimitsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*resourceLimitsDataSource)(nil)
)

// resourceLimitsDataSource is the data source for betterado_resource_limits.
type resourceLimitsDataSource struct {
	client *client.AggregatedClient
}

// NewResourceLimitsDataSource returns the data source for betterado_resource_limits.
func NewResourceLimitsDataSource() datasource.DataSource {
	return &resourceLimitsDataSource{}
}

type resourceLimitsDataModel struct {
	ID     types.String             `tfsdk:"id"`
	Limits []resourceLimitsRowModel `tfsdk:"limits"`
}

type resourceLimitsRowModel struct {
	HostID                    types.String `tfsdk:"host_id"`
	ParallelismTag            types.String `tfsdk:"parallelism_tag"`
	IsHosted                  types.Bool   `tfsdk:"is_hosted"`
	IsPremium                 types.Bool   `tfsdk:"is_premium"`
	QuotaID                   types.String `tfsdk:"quota_id"`
	TotalCount                types.Int64  `tfsdk:"total_count"`
	TotalMinutes              types.Int64  `tfsdk:"total_minutes"`
	FailedToReachAllProviders types.Bool   `tfsdk:"failed_to_reach_all_providers"`
	ResourceLimitsData        types.Map    `tfsdk:"resource_limits_data"`
}

func (d *resourceLimitsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_resource_limits"
}

func (d *resourceLimitsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the hosted and self-hosted parallelism limits of the organisation (free, purchased and total counts, hosted minutes).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Always `" + resourceLimitsDataSourceID + "`: the limits are organisation-wide.",
			},
			"limits": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The parallelism limits of the organisation, one entry per parallelism tag and hosting kind.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"host_id":         schema.StringAttribute{Computed: true, Description: "The id of the organisation the limit belongs to."},
						"parallelism_tag": schema.StringAttribute{Computed: true, Description: "The parallelism tag: `Private`, `Public` or `Quota`."},
						"is_hosted":       schema.BoolAttribute{Computed: true, Description: "Whether the limit counts Microsoft-hosted (true) or self-hosted (false) parallel jobs."},
						"is_premium":      schema.BoolAttribute{Computed: true, Description: "Whether the limit counts premium hosted parallel jobs."},
						"quota_id":        schema.StringAttribute{Computed: true, Description: "The id of the quota the limit belongs to; set on `Quota` entries only."},
						"total_count":     schema.Int64Attribute{Computed: true, Description: "The total number of parallel jobs."},
						"total_minutes":   schema.Int64Attribute{Computed: true, Description: "The total number of hosted minutes; set on limits that are metered in minutes."},
						"failed_to_reach_all_providers": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the service failed to reach every provider when it computed the limit.",
						},
						"resource_limits_data": schema.MapAttribute{
							ElementType: types.StringType,
							Computed:    true,
							Description: "The provider-specific counters behind the limit (for example `FreeCount` and `PurchasedCount`).",
						},
					},
				},
			},
		},
	}
}

func (d *resourceLimitsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	agg, diags := orgExtrasClientFrom(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	d.client = agg
}

func (d *resourceLimitsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	limits, err := d.client.TaskAgentOrgExtrasClient.GetResourceLimits(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error reading the resource limits", fmt.Sprintf("reading the parallelism limits: %v", err))
		return
	}

	rows := make([]resourceLimitsRowModel, 0, len(limits))
	for _, limit := range limits {
		row, diags := flattenResourceLimit(ctx, limit)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		rows = append(rows, row)
	}

	model := resourceLimitsDataModel{ID: types.StringValue(resourceLimitsDataSourceID), Limits: rows}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func flattenResourceLimit(ctx context.Context, limit taskagentorgextras.ResourceLimit) (resourceLimitsRowModel, diag.Diagnostics) {
	data, diags := types.MapValueFrom(ctx, types.StringType, limit.ResourceLimitsData)
	if limit.ResourceLimitsData == nil {
		data = types.MapNull(types.StringType)
		diags = nil
	}
	return resourceLimitsRowModel{
		HostID:                    orgExtrasUUID(limit.HostID),
		ParallelismTag:            orgExtrasString(limit.ParallelismTag),
		IsHosted:                  orgExtrasBool(limit.IsHosted),
		IsPremium:                 orgExtrasBool(limit.IsPremium),
		QuotaID:                   orgExtrasUUID(limit.QuotaID),
		TotalCount:                orgExtrasInt64(limit.TotalCount),
		TotalMinutes:              orgExtrasInt64(limit.TotalMinutes),
		FailedToReachAllProviders: orgExtrasBool(limit.FailedToReachAllProviders),
		ResourceLimitsData:        data,
	}, diags
}
