package dashboard

// data_dashboard_framework.go — terraform-plugin-framework implementation of
// the betterado_dashboard data source (one dashboard, by id).

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

var (
	_ datasource.DataSource              = &dashboardDataSource{}
	_ datasource.DataSourceWithConfigure = &dashboardDataSource{}
)

type dashboardDataSource struct {
	client *client.AggregatedClient
}

// NewDashboardDataSource returns the data source that reads one dashboard.
func NewDashboardDataSource() datasource.DataSource {
	return &dashboardDataSource{}
}

type dashboardDataSourceModel struct {
	ID                     types.String `tfsdk:"id"`
	DashboardID            types.String `tfsdk:"dashboard_id"`
	ProjectID              types.String `tfsdk:"project_id"`
	TeamID                 types.String `tfsdk:"team_id"`
	Name                   types.String `tfsdk:"name"`
	Description            types.String `tfsdk:"description"`
	RefreshInterval        types.Int64  `tfsdk:"refresh_interval"`
	Position               types.Int64  `tfsdk:"position"`
	OwnerID                types.String `tfsdk:"owner_id"`
	DashboardScope         types.String `tfsdk:"dashboard_scope"`
	ETag                   types.String `tfsdk:"etag"`
	ModifiedBy             types.String `tfsdk:"modified_by"`
	ModifiedDate           types.String `tfsdk:"modified_date"`
	WidgetIDs              types.List   `tfsdk:"widget_ids"`
	GlobalParametersConfig types.String `tfsdk:"global_parameters_config"`
}

func (d *dashboardDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_dashboard"
}

func (d *dashboardDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads one Azure DevOps Dashboard by id.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the Dashboard.",
			},
			"dashboard_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the Dashboard to read.",
				Validators:  dashboardIDValidators(),
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the Project.",
				Validators:  dashboardIDValidators(),
			},
			"team_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID of the team the Dashboard belongs to. Leave it unset for a project-scoped Dashboard.",
				Validators:  dashboardTeamIDValidators(),
			},
			"name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the Dashboard.",
			},
			"description": schema.StringAttribute{
				Computed:    true,
				Description: "The description of the Dashboard.",
			},
			"refresh_interval": schema.Int64Attribute{
				Computed:    true,
				Description: "The interval, in minutes, for the client to refresh the Dashboard. 0 means disabled.",
			},
			"position": schema.Int64Attribute{
				Computed:    true,
				Description: "The position of the Dashboard within its dashboard group.",
			},
			"owner_id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the owner of the Dashboard.",
			},
			"dashboard_scope": schema.StringAttribute{
				Computed:    true,
				Description: "The scope of the Dashboard, `project` or `project_Team`.",
			},
			"etag": schema.StringAttribute{
				Computed:    true,
				Description: "The version tracking value the service keeps for the Dashboard.",
			},
			"modified_by": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the identity that last modified the Dashboard.",
			},
			"modified_date": schema.StringAttribute{
				Computed:    true,
				Description: "The time the Dashboard was last modified (RFC 3339).",
			},
			"widget_ids": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The IDs of the widgets on the Dashboard.",
			},
			"global_parameters_config": schema.StringAttribute{
				Computed:    true,
				Description: "The global parameters configuration of the Dashboard as JSON, or null when it has none.",
			},
		},
	}
}

func (d *dashboardDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *dashboardDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config dashboardDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	dashboardID, err := uuid.Parse(config.DashboardID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid Dashboard ID", err.Error())
		return
	}
	projectID := config.ProjectID.ValueString()
	args := azdodashboard.GetDashboardArgs{
		Project:     &projectID,
		DashboardId: &dashboardID,
	}
	if dashboardTeamSet(config.TeamID) {
		args.Team = converter.String(config.TeamID.ValueString())
	}

	apiResp, err := d.client.DashboardClient.GetDashboard(d.client.Ctx, args)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Dashboard not found", fmt.Sprintf("Dashboard %s was not found in project %s", dashboardID, projectID))
			return
		}
		resp.Diagnostics.AddError("Error reading Dashboard", err.Error())
		return
	}

	model := dashboardModel{ProjectID: config.ProjectID, TeamID: config.TeamID}
	if err := dashboardApplyResponse(&model, apiResp); err != nil {
		resp.Diagnostics.AddError("Reading the Dashboard", err.Error())
		return
	}

	state := dashboardDataSourceModel{
		ID:                     types.StringValue(dashboardID.String()),
		DashboardID:            config.DashboardID,
		ProjectID:              config.ProjectID,
		TeamID:                 model.TeamID,
		Name:                   model.Name,
		Description:            model.Description,
		RefreshInterval:        model.RefreshInterval,
		Position:               model.Position,
		OwnerID:                model.OwnerID,
		DashboardScope:         model.DashboardScope,
		ETag:                   model.ETag,
		ModifiedBy:             model.ModifiedBy,
		ModifiedDate:           model.ModifiedDate,
		WidgetIDs:              model.WidgetIDs,
		GlobalParametersConfig: model.GlobalParametersConfig,
	}
	if state.TeamID.IsNull() || state.TeamID.IsUnknown() {
		state.TeamID = types.StringNull()
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
