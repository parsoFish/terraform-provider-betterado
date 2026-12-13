package dashboard

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*DashboardWidgetDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*DashboardWidgetDataSource)(nil)
)

// DashboardWidgetDataSource is the terraform-plugin-framework implementation of the
// betterado_dashboard_widget data source.
type DashboardWidgetDataSource struct {
	client *client.AggregatedClient
}

// NewDashboardWidgetDataSource returns a new datasource.DataSource for betterado_dashboard_widget.
func NewDashboardWidgetDataSource() datasource.DataSource {
	return &DashboardWidgetDataSource{}
}

func (d *DashboardWidgetDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_dashboard_widget"
}

func (d *DashboardWidgetDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) schema.Attribute { return schema.StringAttribute{Computed: true, Description: desc} }
	num := func(desc string) schema.Attribute { return schema.Int64Attribute{Computed: true, Description: desc} }
	flag := func(desc string) schema.Attribute { return schema.BoolAttribute{Computed: true, Description: desc} }

	resp.Schema = schema.Schema{
		Description: "Use this data source to read a widget of an Azure DevOps dashboard.",
		Attributes: map[string]schema.Attribute{
			"id":           schema.StringAttribute{Required: true, Validators: []validator.String{validate.UUIDString()}, Description: "The ID of the widget."},
			"project_id":   schema.StringAttribute{Required: true, Description: "The ID of the project that holds the dashboard."},
			"dashboard_id": schema.StringAttribute{Required: true, Validators: []validator.String{validate.UUIDString()}, Description: "The ID of the dashboard the widget is placed on."},
			"team_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID of the team the dashboard belongs to. Leave it unset for a project dashboard.",
			},
			"name":                                   str("The title of the widget."),
			"contribution_id":                        str("The type of the widget, as the ID of its contribution."),
			"position_row":                           num("The row of the widget on the dashboard grid."),
			"position_column":                        num("The column of the widget on the dashboard grid."),
			"size_row_span":                          num("The height of the widget in grid rows."),
			"size_column_span":                       num("The width of the widget in grid columns."),
			"settings":                               str("The configuration of the widget as a JSON document."),
			"settings_version_major":                 num("The major component of the version of the settings schema."),
			"settings_version_minor":                 num("The minor component of the version of the settings schema."),
			"settings_version_patch":                 num("The patch component of the version of the settings schema."),
			"artifact_id":                            str("The identifier of the feature artifact the widget is pinned to."),
			"is_name_configurable":                   flag("Whether the widget type allows a custom name."),
			"configuration_contribution_id":          str("The ID of the contribution that provides the configuration pane of the widget."),
			"configuration_contribution_relative_id": str("The relative ID of the contribution that provides the configuration pane of the widget."),
			"loading_image_url":                      str("The URL of the placeholder image shown while the widget loads."),
			"type_id":                                str("The legacy type ID of the widget."),
			"etag":                                   str("The version token of the widget."),
			"dashboard_etag":                         str("The version token of the dashboard the widget is on, as returned with the widget."),
		},
	}
}

func (d *DashboardWidgetDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *DashboardWidgetDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model dashboardWidgetModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	route, err := dashboardWidgetRouteOf(&model)
	if err != nil {
		resp.Diagnostics.AddError("Invalid dashboard widget configuration", err.Error())
		return
	}
	widgetID, err := dashboardWidgetIDOf(&model)
	if err != nil {
		resp.Diagnostics.AddError("Invalid dashboard widget configuration", err.Error())
		return
	}

	widget, err := d.client.DashboardClient.GetWidget(ctx, azdodashboard.GetWidgetArgs{
		Project:     route.project,
		Team:        route.team,
		DashboardId: route.dashboardID,
		WidgetId:    widgetID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Reading dashboard widget from Azure DevOps", err.Error())
		return
	}
	if widget == nil {
		resp.Diagnostics.AddError("Reading dashboard widget from Azure DevOps", "the service returned no widget")
		return
	}

	dashboardWidgetFlatten(widget, &model)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
