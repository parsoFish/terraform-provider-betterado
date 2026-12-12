package dashboard

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*DashboardWidgetsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*DashboardWidgetsDataSource)(nil)
)

// DashboardWidgetsDataSource is the terraform-plugin-framework implementation of
// the betterado_dashboard_widgets data source: the widgets of one dashboard.
type DashboardWidgetsDataSource struct {
	client *client.AggregatedClient
}

// NewDashboardWidgetsDataSource returns a new datasource.DataSource for betterado_dashboard_widgets.
func NewDashboardWidgetsDataSource() datasource.DataSource {
	return &DashboardWidgetsDataSource{}
}

// dashboardWidgetsDSModel is the Terraform model of betterado_dashboard_widgets.
type dashboardWidgetsDSModel struct {
	ID          types.String `tfsdk:"id"`
	ProjectID   types.String `tfsdk:"project_id"`
	DashboardID types.String `tfsdk:"dashboard_id"`
	TeamID      types.String `tfsdk:"team_id"`
	ETag        types.String `tfsdk:"etag"`
	Widgets     types.List   `tfsdk:"widgets"`
}

// dashboardWidgetsDSEntry is one element of the widgets attribute. Its
// attribute names follow the betterado_dashboard_widget data source.
type dashboardWidgetsDSEntry struct {
	ID                                  types.String `tfsdk:"id"`
	Name                                types.String `tfsdk:"name"`
	ContributionID                      types.String `tfsdk:"contribution_id"`
	PositionRow                         types.Int64  `tfsdk:"position_row"`
	PositionColumn                      types.Int64  `tfsdk:"position_column"`
	SizeRowSpan                         types.Int64  `tfsdk:"size_row_span"`
	SizeColumnSpan                      types.Int64  `tfsdk:"size_column_span"`
	Settings                            types.String `tfsdk:"settings"`
	SettingsVersionMajor                types.Int64  `tfsdk:"settings_version_major"`
	SettingsVersionMinor                types.Int64  `tfsdk:"settings_version_minor"`
	SettingsVersionPatch                types.Int64  `tfsdk:"settings_version_patch"`
	ArtifactID                          types.String `tfsdk:"artifact_id"`
	IsEnabled                           types.Bool   `tfsdk:"is_enabled"`
	IsNameConfigurable                  types.Bool   `tfsdk:"is_name_configurable"`
	ConfigurationContributionID         types.String `tfsdk:"configuration_contribution_id"`
	ConfigurationContributionRelativeID types.String `tfsdk:"configuration_contribution_relative_id"`
	ContentURI                          types.String `tfsdk:"content_uri"`
	LoadingImageURL                     types.String `tfsdk:"loading_image_url"`
	TypeID                              types.String `tfsdk:"type_id"`
	ETag                                types.String `tfsdk:"etag"`
}

var dashboardWidgetsDSEntryAttrTypes = map[string]attr.Type{
	"id":                                     types.StringType,
	"name":                                   types.StringType,
	"contribution_id":                        types.StringType,
	"position_row":                           types.Int64Type,
	"position_column":                        types.Int64Type,
	"size_row_span":                          types.Int64Type,
	"size_column_span":                       types.Int64Type,
	"settings":                               types.StringType,
	"settings_version_major":                 types.Int64Type,
	"settings_version_minor":                 types.Int64Type,
	"settings_version_patch":                 types.Int64Type,
	"artifact_id":                            types.StringType,
	"is_enabled":                             types.BoolType,
	"is_name_configurable":                   types.BoolType,
	"configuration_contribution_id":          types.StringType,
	"configuration_contribution_relative_id": types.StringType,
	"content_uri":                            types.StringType,
	"loading_image_url":                      types.StringType,
	"type_id":                                types.StringType,
	"etag":                                   types.StringType,
}

func (d *DashboardWidgetsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_dashboard_widgets"
}

func (d *DashboardWidgetsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *DashboardWidgetsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) schema.Attribute { return schema.StringAttribute{Computed: true, Description: desc} }
	num := func(desc string) schema.Attribute { return schema.Int64Attribute{Computed: true, Description: desc} }
	flag := func(desc string) schema.Attribute { return schema.BoolAttribute{Computed: true, Description: desc} }

	resp.Schema = schema.Schema{
		Description: "Use this data source to list the widgets placed on an Azure DevOps dashboard.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "The ID of the dashboard."},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project that holds the dashboard.",
			},
			"dashboard_id": schema.StringAttribute{
				Required:    true,
				Validators:  []validator.String{validate.UUIDString()},
				Description: "The ID of the dashboard to list the widgets of.",
			},
			"team_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID or name of the team the dashboard belongs to. Leave it unset for a project dashboard.",
			},
			"etag": schema.StringAttribute{
				Computed: true,
				Description: "The version token of the list of widgets, as the service returns it, used for optimistic concurrency. " +
					"It is null while the dashboard holds no widget, because the service sends none then.",
			},
			"widgets": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The widgets, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                                     str("The ID of the widget."),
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
						"is_enabled":                             flag("Whether the widget type is enabled."),
						"is_name_configurable":                   flag("Whether the widget type allows a custom name."),
						"configuration_contribution_id":          str("The ID of the contribution that provides the configuration pane of the widget."),
						"configuration_contribution_relative_id": str("The relative ID of the contribution that provides the configuration pane of the widget."),
						"content_uri":                            str("The URI the widget content is loaded from."),
						"loading_image_url":                      str("The URL of the placeholder image shown while the widget loads."),
						"type_id":                                str("The legacy type ID of the widget."),
						"etag":                                   str("The version token of the widget."),
					},
				},
			},
		},
	}
}

func (d *DashboardWidgetsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_dashboard_widgets data source Read: provider client not configured")
		return
	}

	var model dashboardWidgetsDSModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	dashboardID, err := uuid.Parse(model.DashboardID.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("dashboard_id"), "Invalid dashboard ID",
			fmt.Sprintf("%q is not a dashboard ID (a UUID): %s", model.DashboardID.ValueString(), err))
		return
	}

	project := model.ProjectID.ValueString()
	args := azdodashboard.GetWidgetsArgs{Project: &project, DashboardId: &dashboardID}
	if !model.TeamID.IsNull() && model.TeamID.ValueString() != "" {
		team := model.TeamID.ValueString()
		args.Team = &team
	}

	got, err := d.client.DashboardClient.GetWidgets(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Reading dashboard widgets from Azure DevOps",
			fmt.Sprintf("listing the widgets of dashboard %s: %s", dashboardID, err))
		return
	}
	if got == nil {
		resp.Diagnostics.AddError("Reading dashboard widgets from Azure DevOps",
			fmt.Sprintf("the service returned no widget list for dashboard %s", dashboardID))
		return
	}

	var widgets []azdodashboard.Widget
	if got.Widgets != nil {
		widgets = *got.Widgets
	}
	list, diags := dashboardWidgetsDSFlatten(ctx, widgets)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(dashboardID.String())
	model.ETag = dashboardWidgetsDSListETag(got.ETag)
	model.Widgets = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// dashboardWidgetsDSListETag returns the list-level ETag. The SDK reports the
// response header as a one-element list, holding an empty string when the
// service sent none; that is null here.
func dashboardWidgetsDSListETag(etags *[]string) types.String {
	if etags == nil {
		return types.StringNull()
	}
	for _, e := range *etags {
		if e != "" {
			return types.StringValue(e)
		}
	}
	return types.StringNull()
}

// dashboardWidgetsDSFlatten converts the widgets returned by the service to the
// widgets attribute. A field the service omits is null.
func dashboardWidgetsDSFlatten(ctx context.Context, in []azdodashboard.Widget) (types.List, diag.Diagnostics) {
	entries := make([]dashboardWidgetsDSEntry, 0, len(in))
	for i := range in {
		w := &in[i]
		entry := dashboardWidgetsDSEntry{
			ID:                                  dashboardsDSUUID(w.Id),
			Name:                                types.StringPointerValue(w.Name),
			ContributionID:                      types.StringPointerValue(w.ContributionId),
			Settings:                            types.StringPointerValue(w.Settings),
			ArtifactID:                          types.StringPointerValue(w.ArtifactId),
			IsEnabled:                           types.BoolPointerValue(w.IsEnabled),
			IsNameConfigurable:                  types.BoolPointerValue(w.IsNameConfigurable),
			ConfigurationContributionID:         types.StringPointerValue(w.ConfigurationContributionId),
			ConfigurationContributionRelativeID: types.StringPointerValue(w.ConfigurationContributionRelativeId),
			ContentURI:                          types.StringPointerValue(w.ContentUri),
			LoadingImageURL:                     types.StringPointerValue(w.LoadingImageUrl),
			TypeID:                              types.StringPointerValue(w.TypeId),
			ETag:                                types.StringPointerValue(w.ETag),
			PositionRow:                         types.Int64Null(),
			PositionColumn:                      types.Int64Null(),
			SizeRowSpan:                         types.Int64Null(),
			SizeColumnSpan:                      types.Int64Null(),
			SettingsVersionMajor:                types.Int64Null(),
			SettingsVersionMinor:                types.Int64Null(),
			SettingsVersionPatch:                types.Int64Null(),
		}
		if w.Position != nil {
			entry.PositionRow = dashboardsDSInt(w.Position.Row)
			entry.PositionColumn = dashboardsDSInt(w.Position.Column)
		}
		if w.Size != nil {
			entry.SizeRowSpan = dashboardsDSInt(w.Size.RowSpan)
			entry.SizeColumnSpan = dashboardsDSInt(w.Size.ColumnSpan)
		}
		if w.SettingsVersion != nil {
			entry.SettingsVersionMajor = dashboardsDSInt(w.SettingsVersion.Major)
			entry.SettingsVersionMinor = dashboardsDSInt(w.SettingsVersion.Minor)
			entry.SettingsVersionPatch = dashboardsDSInt(w.SettingsVersion.Patch)
		}
		entries = append(entries, entry)
	}
	return types.ListValueFrom(ctx, types.ObjectType{AttrTypes: dashboardWidgetsDSEntryAttrTypes}, entries)
}
