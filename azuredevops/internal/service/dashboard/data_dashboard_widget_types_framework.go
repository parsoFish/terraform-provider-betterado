package dashboard

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*DashboardWidgetTypesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*DashboardWidgetTypesDataSource)(nil)
)

// DashboardWidgetTypesDataSource is the framework data source for
// betterado_dashboard_widget_types: the catalogue of widget types a dashboard
// can hold.
type DashboardWidgetTypesDataSource struct {
	client *client.AggregatedClient
}

// NewDashboardWidgetTypesDataSource returns a new datasource.DataSource for
// betterado_dashboard_widget_types.
func NewDashboardWidgetTypesDataSource() datasource.DataSource {
	return &DashboardWidgetTypesDataSource{}
}

// dashboardWidgetTypesModel is the Terraform model of betterado_dashboard_widget_types.
type dashboardWidgetTypesModel struct {
	ID          types.String `tfsdk:"id"`
	Scope       types.String `tfsdk:"scope"`
	ProjectID   types.String `tfsdk:"project_id"`
	WidgetTypes types.List   `tfsdk:"widget_types"`
}

func (d *DashboardWidgetTypesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_dashboard_widget_types"
}

func (d *DashboardWidgetTypesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *DashboardWidgetTypesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) schema.Attribute {
		return schema.StringAttribute{Computed: true, Description: desc}
	}
	flag := func(desc string) schema.Attribute {
		return schema.BoolAttribute{Computed: true, Description: desc}
	}
	strList := func(desc string) schema.Attribute {
		return schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: desc}
	}

	resp.Schema = schema.Schema{
		Description: "Lists the dashboard widget types (the widget catalogue) that can be added to a dashboard at a scope, including types hidden from the catalogue.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The scope the catalogue was read for, prefixed by the project ID when one was given (`<project_id>/<scope>`).",
			},
			"scope": schema.StringAttribute{
				Required:    true,
				Description: "The widget scope to list the types of: `project_Team` (dashboards of a team) or `collection_User` (a user's organisation-level dashboards).",
				Validators: []validator.String{
					stringvalidator.OneOf(
						string(azdodashboard.WidgetScopeValues.Project_Team),
						string(azdodashboard.WidgetScopeValues.Collection_User),
					),
				},
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID or name of the project to read the catalogue in. Omit it to read the organisation-wide catalogue.",
			},
			"widget_types": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The widget types, in the alphabetical order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"allowed_sizes": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The sizes the widget supports.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"column_span": schema.Int64Attribute{Computed: true, Description: "The width of the widget, in dashboard grid columns."},
									"row_span":    schema.Int64Attribute{Computed: true, Description: "The height of the widget, in dashboard grid rows."},
								},
							},
						},
						"analytics_service_required":             flag("Whether the widget needs the Analytics service to function."),
						"catalog_icon_url":                       str("The URL of the widget's icon in the catalogue."),
						"catalog_info_url":                       str("The URL of the widget's information page."),
						"configuration_contribution_id":          str("The ID of the contribution that defines the widget's custom configuration UI, if it has one."),
						"configuration_contribution_relative_id": str("The relative ID of the contribution that defines the widget's custom configuration UI, if it has one."),
						"configuration_required":                 flag("Whether the widget must be configured before it is added to a dashboard."),
						"content_uri":                            str("The URI the widget content is loaded from."),
						"contribution_id":                        str("The globally unique ID of the contribution that defines the widget."),
						"default_settings":                       str("The default settings copied into a new widget, as a JSON string."),
						"description":                            str("A summary of the widget."),
						"is_enabled":                             flag("Whether the widget is enabled (the marketplace can disable a widget)."),
						"is_name_configurable":                   flag("Whether the widget supports a configurable name."),
						"is_visible_from_catalog":                flag("Whether the widget is shown in the catalogue."),
						"keywords":                               strList("Keywords of the widget; not filterable and not shown."),
						"lightbox_options": schema.SingleNestedAttribute{
							Computed:    true,
							Description: "How the widget is presented in a lightbox dialog.",
							Attributes: map[string]schema.Attribute{
								"height":    schema.Int64Attribute{Computed: true, Description: "The height of the lightbox, in pixels."},
								"resizable": schema.BoolAttribute{Computed: true, Description: "Whether the lightbox can be resized."},
								"width":     schema.Int64Attribute{Computed: true, Description: "The width of the lightbox, in pixels."},
							},
						},
						"loading_image_url": str("The URL of the widget's loading placeholder image."),
						"name":              str("The user-facing name of the widget type."),
						"publisher_name":    str("The name of the widget's publisher."),
						"supported_scopes":  strList("The scopes the widget works in (`project_Team`, `collection_User`)."),
						"tags":              strList("Tags of the widget, shown on it and used to filter the catalogue."),
						"targets":           strList("The contribution target IDs of the widget."),
						"type_id":           str("The deprecated, locally unique ID of the widget type; `contribution_id` is the globally unique one."),
					},
				},
			},
		},
	}
}

func (d *DashboardWidgetTypesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_dashboard_widget_types data source Read: provider client not configured")
		return
	}

	var model dashboardWidgetTypesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	scope := azdodashboard.WidgetScope(model.Scope.ValueString())
	args := azdodashboard.GetWidgetTypesArgs{Scope: &scope}
	id := string(scope)
	if !model.ProjectID.IsNull() && model.ProjectID.ValueString() != "" {
		project := model.ProjectID.ValueString()
		args.Project = &project
		id = project + "/" + id
	}

	got, err := d.client.DashboardClient.GetWidgetTypes(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error reading dashboard widget types",
			fmt.Sprintf("listing the widget types of scope %s: %s", scope, err))
		return
	}

	var metadata []azdodashboard.WidgetMetadata
	if got != nil && got.WidgetTypes != nil {
		metadata = *got.WidgetTypes
	}
	list, diags := flattenDashboardWidgetTypes(ctx, metadata)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(id)
	model.WidgetTypes = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
