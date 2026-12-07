package dashboard

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*DashboardWidgetTypeDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*DashboardWidgetTypeDataSource)(nil)
)

// DashboardWidgetTypeDataSource is the terraform-plugin-framework implementation
// of the betterado_dashboard_widget_type data source: the catalogue entry of one
// widget type, looked up by its contribution ID.
type DashboardWidgetTypeDataSource struct {
	client *client.AggregatedClient
}

// NewDashboardWidgetTypeDataSource returns a new datasource.DataSource for
// betterado_dashboard_widget_type.
func NewDashboardWidgetTypeDataSource() datasource.DataSource {
	return &DashboardWidgetTypeDataSource{}
}

// dashboardWidgetTypeDSModel is the Terraform model of betterado_dashboard_widget_type.
type dashboardWidgetTypeDSModel struct {
	ID                                  types.String `tfsdk:"id"`
	ContributionID                      types.String `tfsdk:"contribution_id"`
	ProjectID                           types.String `tfsdk:"project_id"`
	URI                                 types.String `tfsdk:"uri"`
	AllowedSizes                        types.List   `tfsdk:"allowed_sizes"`
	AnalyticsServiceRequired            types.Bool   `tfsdk:"analytics_service_required"`
	CatalogIconURL                      types.String `tfsdk:"catalog_icon_url"`
	CatalogInfoURL                      types.String `tfsdk:"catalog_info_url"`
	ConfigurationContributionID         types.String `tfsdk:"configuration_contribution_id"`
	ConfigurationContributionRelativeID types.String `tfsdk:"configuration_contribution_relative_id"`
	ConfigurationRequired               types.Bool   `tfsdk:"configuration_required"`
	ContentURI                          types.String `tfsdk:"content_uri"`
	DefaultSettings                     types.String `tfsdk:"default_settings"`
	Description                         types.String `tfsdk:"description"`
	IsEnabled                           types.Bool   `tfsdk:"is_enabled"`
	IsNameConfigurable                  types.Bool   `tfsdk:"is_name_configurable"`
	IsVisibleFromCatalog                types.Bool   `tfsdk:"is_visible_from_catalog"`
	Keywords                            types.List   `tfsdk:"keywords"`
	LightboxOptions                     types.Object `tfsdk:"lightbox_options"`
	LoadingImageURL                     types.String `tfsdk:"loading_image_url"`
	Name                                types.String `tfsdk:"name"`
	PublisherName                       types.String `tfsdk:"publisher_name"`
	SupportedScopes                     types.List   `tfsdk:"supported_scopes"`
	Tags                                types.List   `tfsdk:"tags"`
	Targets                             types.List   `tfsdk:"targets"`
}

// dashboardWidgetTypeDSSize is one element of allowed_sizes.
type dashboardWidgetTypeDSSize struct {
	ColumnSpan types.Int64 `tfsdk:"column_span"`
	RowSpan    types.Int64 `tfsdk:"row_span"`
}

// dashboardWidgetTypeDSLightbox is lightbox_options.
type dashboardWidgetTypeDSLightbox struct {
	Height    types.Int64 `tfsdk:"height"`
	Resizable types.Bool  `tfsdk:"resizable"`
	Width     types.Int64 `tfsdk:"width"`
}

var (
	dashboardWidgetTypeDSSizeAttrTypes = map[string]attr.Type{
		"column_span": types.Int64Type,
		"row_span":    types.Int64Type,
	}
	dashboardWidgetTypeDSLightboxAttrTypes = map[string]attr.Type{
		"height":    types.Int64Type,
		"resizable": types.BoolType,
		"width":     types.Int64Type,
	}
)

func (d *DashboardWidgetTypeDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_dashboard_widget_type"
}

func (d *DashboardWidgetTypeDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *DashboardWidgetTypeDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) schema.Attribute { return schema.StringAttribute{Computed: true, Description: desc} }
	flag := func(desc string) schema.Attribute { return schema.BoolAttribute{Computed: true, Description: desc} }
	strList := func(desc string) schema.Attribute {
		return schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: desc}
	}

	resp.Schema = schema.Schema{
		Description: "Use this data source to read one dashboard widget type from the widget catalogue by its contribution ID, " +
			"for example to check the sizes a widget supports or whether it needs configuration.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "The contribution ID of the widget type."},
			"contribution_id": schema.StringAttribute{
				Required:    true,
				Description: "The contribution ID of the widget type, for example `ms.vss-dashboards-web.Microsoft.VisualStudioOnline.Dashboards.MarkdownWidget`.",
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID or name of the project to read the catalogue entry in. The entry is the same in every project; leave it unset to read it at the organisation.",
			},
			"uri":                                    str("The URI of the widget type."),
			"analytics_service_required":             flag("Whether the widget needs the Analytics service to function."),
			"catalog_icon_url":                       str("The URL of the widget's icon in the catalogue."),
			"catalog_info_url":                       str("The URL of the widget's information page."),
			"configuration_contribution_id":          str("The ID of the contribution that defines the widget's custom configuration UI, if it has one."),
			"configuration_contribution_relative_id": str("The relative ID of the contribution that defines the widget's custom configuration UI, if it has one."),
			"configuration_required":                 flag("Whether the widget must be configured before it is added to a dashboard."),
			"content_uri":                            str("The URI the widget content is loaded from."),
			"default_settings":                       str("The default settings copied into a new widget, as a JSON string."),
			"description":                            str("A summary of the widget."),
			"is_enabled":                             flag("Whether the widget is enabled (the marketplace can disable a widget)."),
			"is_name_configurable":                   flag("Whether the widget supports a configurable name."),
			"is_visible_from_catalog":                flag("Whether the widget is shown in the catalogue."),
			"keywords":                               strList("Keywords of the widget; not filterable and not shown."),
			"loading_image_url":                      str("The URL of the widget's loading placeholder image."),
			"name":                                   str("The user-facing name of the widget type."),
			"publisher_name":                         str("The name of the widget's publisher."),
			"supported_scopes":                       strList("The scopes the widget works in (`project_Team`, `collection_User`)."),
			"tags":                                   strList("Tags of the widget, shown on it and used to filter the catalogue."),
			"targets":                                strList("The contribution target IDs of the widget."),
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
			"lightbox_options": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "How the widget is presented in a lightbox dialog.",
				Attributes: map[string]schema.Attribute{
					"height":    schema.Int64Attribute{Computed: true, Description: "The height of the lightbox, in pixels."},
					"resizable": schema.BoolAttribute{Computed: true, Description: "Whether the lightbox can be resized."},
					"width":     schema.Int64Attribute{Computed: true, Description: "The width of the lightbox, in pixels."},
				},
			},
		},
	}
}

func (d *DashboardWidgetTypeDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_dashboard_widget_type data source Read: provider client not configured")
		return
	}

	var model dashboardWidgetTypeDSModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	contribution := model.ContributionID.ValueString()
	args := azdodashboard.GetWidgetMetadataArgs{ContributionId: &contribution}
	if !model.ProjectID.IsNull() && model.ProjectID.ValueString() != "" {
		project := model.ProjectID.ValueString()
		args.Project = &project
	}

	got, err := d.client.DashboardClient.GetWidgetMetadata(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Reading dashboard widget type from Azure DevOps",
			fmt.Sprintf("reading the widget type %s: %s", contribution, err))
		return
	}
	if got == nil || got.WidgetMetadata == nil {
		resp.Diagnostics.AddError("Reading dashboard widget type from Azure DevOps",
			fmt.Sprintf("the service returned no metadata for the widget type %s", contribution))
		return
	}

	diags := dashboardWidgetTypeDSFlatten(ctx, got, &model)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(contribution)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// dashboardWidgetTypeDSFlatten copies the service's answer into model. A field
// the service omits or returns as null is null.
func dashboardWidgetTypeDSFlatten(ctx context.Context, in *azdodashboard.WidgetMetadataResponse, model *dashboardWidgetTypeDSModel) diag.Diagnostics {
	var diags diag.Diagnostics
	m := in.WidgetMetadata

	model.URI = types.StringPointerValue(in.Uri)
	model.AnalyticsServiceRequired = types.BoolPointerValue(m.AnalyticsServiceRequired)
	model.CatalogIconURL = types.StringPointerValue(m.CatalogIconUrl)
	model.CatalogInfoURL = types.StringPointerValue(m.CatalogInfoUrl)
	model.ConfigurationContributionID = types.StringPointerValue(m.ConfigurationContributionId)
	model.ConfigurationContributionRelativeID = types.StringPointerValue(m.ConfigurationContributionRelativeId)
	model.ConfigurationRequired = types.BoolPointerValue(m.ConfigurationRequired)
	model.ContentURI = types.StringPointerValue(m.ContentUri)
	model.DefaultSettings = types.StringPointerValue(m.DefaultSettings)
	model.Description = types.StringPointerValue(m.Description)
	model.IsEnabled = types.BoolPointerValue(m.IsEnabled)
	model.IsNameConfigurable = types.BoolPointerValue(m.IsNameConfigurable)
	model.IsVisibleFromCatalog = types.BoolPointerValue(m.IsVisibleFromCatalog)
	model.LoadingImageURL = types.StringPointerValue(m.LoadingImageUrl)
	model.Name = types.StringPointerValue(m.Name)
	model.PublisherName = types.StringPointerValue(m.PublisherName)

	var d diag.Diagnostics
	model.Keywords, d = dashboardWidgetTypeDSStrings(ctx, m.Keywords)
	diags.Append(d...)
	model.Tags, d = dashboardWidgetTypeDSStrings(ctx, m.Tags)
	diags.Append(d...)
	model.Targets, d = dashboardWidgetTypeDSStrings(ctx, m.Targets)
	diags.Append(d...)

	model.SupportedScopes = types.ListNull(types.StringType)
	if m.SupportedScopes != nil {
		scopes := make([]string, 0, len(*m.SupportedScopes))
		for _, s := range *m.SupportedScopes {
			scopes = append(scopes, string(s))
		}
		model.SupportedScopes, d = dashboardWidgetTypeDSStrings(ctx, &scopes)
		diags.Append(d...)
	}

	model.AllowedSizes = types.ListNull(types.ObjectType{AttrTypes: dashboardWidgetTypeDSSizeAttrTypes})
	if m.AllowedSizes != nil {
		sizes := make([]dashboardWidgetTypeDSSize, 0, len(*m.AllowedSizes))
		for _, s := range *m.AllowedSizes {
			sizes = append(sizes, dashboardWidgetTypeDSSize{
				ColumnSpan: dashboardsDSInt(s.ColumnSpan),
				RowSpan:    dashboardsDSInt(s.RowSpan),
			})
		}
		model.AllowedSizes, d = types.ListValueFrom(ctx, types.ObjectType{AttrTypes: dashboardWidgetTypeDSSizeAttrTypes}, sizes)
		diags.Append(d...)
	}

	model.LightboxOptions = types.ObjectNull(dashboardWidgetTypeDSLightboxAttrTypes)
	if m.LightboxOptions != nil {
		model.LightboxOptions, d = types.ObjectValueFrom(ctx, dashboardWidgetTypeDSLightboxAttrTypes, dashboardWidgetTypeDSLightbox{
			Height:    dashboardsDSInt(m.LightboxOptions.Height),
			Resizable: types.BoolPointerValue(m.LightboxOptions.Resizable),
			Width:     dashboardsDSInt(m.LightboxOptions.Width),
		})
		diags.Append(d...)
	}
	return diags
}

func dashboardWidgetTypeDSStrings(ctx context.Context, in *[]string) (types.List, diag.Diagnostics) {
	if in == nil {
		return types.ListNull(types.StringType), nil
	}
	return types.ListValueFrom(ctx, types.StringType, *in)
}
