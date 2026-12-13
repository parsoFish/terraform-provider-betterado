package dashboard

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/dashboardgroup"
)

var (
	_ datasource.DataSource              = (*DashboardGroupDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*DashboardGroupDataSource)(nil)
)

// DashboardGroupDataSource is the betterado_dashboard_group data source.
type DashboardGroupDataSource struct {
	client *client.AggregatedClient
}

// NewDashboardGroupDataSource returns the betterado_dashboard_group data source.
func NewDashboardGroupDataSource() datasource.DataSource {
	return &DashboardGroupDataSource{}
}

func (d *DashboardGroupDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_dashboard_group"
}

func (d *DashboardGroupDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the dashboard group of a team: its dashboards, in the order the service lists them, and the permissions of the team over them.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of this data source: `<project_id>/<team_id>`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project the team belongs to.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"team_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the team.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"team_dashboard_permission": schema.StringAttribute{
				Computed:    true,
				Description: "The permissions of the team over its dashboards, as the service reports them (`none`, or a list of `read`, `create`, `edit`, `delete`, `managePermissions`).",
			},
			"dashboard_entries": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The dashboards of the team, in the order the service lists them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"dashboard_id": schema.StringAttribute{
							Computed:    true,
							Description: "The ID of the dashboard.",
						},
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "The name of the dashboard.",
						},
						"position": schema.Int64Attribute{
							Computed:    true,
							Description: "The position of the dashboard within the group.",
						},
						"description": schema.StringAttribute{
							Computed:    true,
							Description: "The description of the dashboard.",
						},
						"refresh_interval": schema.Int64Attribute{
							Computed:    true,
							Description: "The interval in minutes at which the dashboard refreshes itself; 0 when it does not.",
						},
					},
				},
			},
		},
	}
}

func (d *DashboardGroupDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data", fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	d.client = agg
}

func (d *DashboardGroupDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model dashboardGroupDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project, team := model.ProjectID.ValueString(), model.TeamID.ValueString()
	group, err := d.client.DashboardGroupClient.GetDashboardGroup(ctx, dashboardgroup.GetDashboardGroupArgs{Project: &project, Team: &team})
	if err != nil {
		resp.Diagnostics.AddError("Reading the dashboard group", fmt.Sprintf("reading the dashboard group of team %s: %s", team, err))
		return
	}

	entries, diags := dashboardGroupFlattenDataEntries(ctx, group)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(dashboardGroupID(project, team))
	model.TeamDashboardPermission = dashboardGroupPermission(group)
	model.DashboardEntries = entries
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
