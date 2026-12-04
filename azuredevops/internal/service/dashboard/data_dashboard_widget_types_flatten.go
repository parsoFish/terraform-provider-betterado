package dashboard

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
)

// dashboardWidgetSizeObject is one entry of widget_types[*].allowed_sizes.
type dashboardWidgetSizeObject struct {
	ColumnSpan types.Int64 `tfsdk:"column_span"`
	RowSpan    types.Int64 `tfsdk:"row_span"`
}

// dashboardWidgetLightboxObject is widget_types[*].lightbox_options.
type dashboardWidgetLightboxObject struct {
	Height    types.Int64 `tfsdk:"height"`
	Resizable types.Bool  `tfsdk:"resizable"`
	Width     types.Int64 `tfsdk:"width"`
}

// dashboardWidgetTypeObject is one entry of widget_types.
type dashboardWidgetTypeObject struct {
	AllowedSizes                        types.List   `tfsdk:"allowed_sizes"`
	AnalyticsServiceRequired            types.Bool   `tfsdk:"analytics_service_required"`
	CatalogIconURL                      types.String `tfsdk:"catalog_icon_url"`
	CatalogInfoURL                      types.String `tfsdk:"catalog_info_url"`
	ConfigurationContributionID         types.String `tfsdk:"configuration_contribution_id"`
	ConfigurationContributionRelativeID types.String `tfsdk:"configuration_contribution_relative_id"`
	ConfigurationRequired               types.Bool   `tfsdk:"configuration_required"`
	ContentURI                          types.String `tfsdk:"content_uri"`
	ContributionID                      types.String `tfsdk:"contribution_id"`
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
	TypeID                              types.String `tfsdk:"type_id"`
}

var (
	dashboardWidgetSizeAttrTypes = map[string]attr.Type{
		"column_span": types.Int64Type,
		"row_span":    types.Int64Type,
	}
	dashboardWidgetLightboxAttrTypes = map[string]attr.Type{
		"height":    types.Int64Type,
		"resizable": types.BoolType,
		"width":     types.Int64Type,
	}
	dashboardWidgetTypeAttrTypes = map[string]attr.Type{
		"allowed_sizes":                          types.ListType{ElemType: types.ObjectType{AttrTypes: dashboardWidgetSizeAttrTypes}},
		"analytics_service_required":             types.BoolType,
		"catalog_icon_url":                       types.StringType,
		"catalog_info_url":                       types.StringType,
		"configuration_contribution_id":          types.StringType,
		"configuration_contribution_relative_id": types.StringType,
		"configuration_required":                 types.BoolType,
		"content_uri":                            types.StringType,
		"contribution_id":                        types.StringType,
		"default_settings":                       types.StringType,
		"description":                            types.StringType,
		"is_enabled":                             types.BoolType,
		"is_name_configurable":                   types.BoolType,
		"is_visible_from_catalog":                types.BoolType,
		"keywords":                               types.ListType{ElemType: types.StringType},
		"lightbox_options":                       types.ObjectType{AttrTypes: dashboardWidgetLightboxAttrTypes},
		"loading_image_url":                      types.StringType,
		"name":                                   types.StringType,
		"publisher_name":                         types.StringType,
		"supported_scopes":                       types.ListType{ElemType: types.StringType},
		"tags":                                   types.ListType{ElemType: types.StringType},
		"targets":                                types.ListType{ElemType: types.StringType},
		"type_id":                                types.StringType,
	}
)

// flattenDashboardWidgetTypes converts the catalogue returned by the service to
// the widget_types list. A field the service omits or returns as null is null.
func flattenDashboardWidgetTypes(ctx context.Context, in []azdodashboard.WidgetMetadata) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	objects := make([]dashboardWidgetTypeObject, 0, len(in))
	for i := range in {
		obj, d := flattenDashboardWidgetType(ctx, &in[i])
		diags.Append(d...)
		objects = append(objects, obj)
	}
	if diags.HasError() {
		return types.ListNull(types.ObjectType{AttrTypes: dashboardWidgetTypeAttrTypes}), diags
	}
	list, d := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: dashboardWidgetTypeAttrTypes}, objects)
	diags.Append(d...)
	return list, diags
}

func flattenDashboardWidgetType(ctx context.Context, in *azdodashboard.WidgetMetadata) (dashboardWidgetTypeObject, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := dashboardWidgetTypeObject{
		AnalyticsServiceRequired:            dashboardWidgetBool(in.AnalyticsServiceRequired),
		CatalogIconURL:                      types.StringPointerValue(in.CatalogIconUrl),
		CatalogInfoURL:                      types.StringPointerValue(in.CatalogInfoUrl),
		ConfigurationContributionID:         types.StringPointerValue(in.ConfigurationContributionId),
		ConfigurationContributionRelativeID: types.StringPointerValue(in.ConfigurationContributionRelativeId),
		ConfigurationRequired:               dashboardWidgetBool(in.ConfigurationRequired),
		ContentURI:                          types.StringPointerValue(in.ContentUri),
		ContributionID:                      types.StringPointerValue(in.ContributionId),
		DefaultSettings:                     types.StringPointerValue(in.DefaultSettings),
		Description:                         types.StringPointerValue(in.Description),
		IsEnabled:                           dashboardWidgetBool(in.IsEnabled),
		IsNameConfigurable:                  dashboardWidgetBool(in.IsNameConfigurable),
		IsVisibleFromCatalog:                dashboardWidgetBool(in.IsVisibleFromCatalog),
		LoadingImageURL:                     types.StringPointerValue(in.LoadingImageUrl),
		Name:                                types.StringPointerValue(in.Name),
		PublisherName:                       types.StringPointerValue(in.PublisherName),
		TypeID:                              types.StringPointerValue(in.TypeId),
	}

	var d diag.Diagnostics
	out.AllowedSizes, d = flattenDashboardWidgetSizes(ctx, in.AllowedSizes)
	diags.Append(d...)
	out.Keywords, d = dashboardWidgetStringList(ctx, in.Keywords)
	diags.Append(d...)
	out.Tags, d = dashboardWidgetStringList(ctx, in.Tags)
	diags.Append(d...)
	out.Targets, d = dashboardWidgetStringList(ctx, in.Targets)
	diags.Append(d...)
	out.LightboxOptions, d = flattenDashboardWidgetLightbox(ctx, in.LightboxOptions)
	diags.Append(d...)

	scopes := make([]string, 0)
	if in.SupportedScopes != nil {
		for _, s := range *in.SupportedScopes {
			scopes = append(scopes, string(s))
		}
		out.SupportedScopes, d = dashboardWidgetStringList(ctx, &scopes)
	} else {
		out.SupportedScopes, d = dashboardWidgetStringList(ctx, nil)
	}
	diags.Append(d...)
	return out, diags
}

func flattenDashboardWidgetSizes(ctx context.Context, in *[]azdodashboard.WidgetSize) (types.List, diag.Diagnostics) {
	elem := types.ObjectType{AttrTypes: dashboardWidgetSizeAttrTypes}
	if in == nil {
		return types.ListNull(elem), nil
	}
	sizes := make([]dashboardWidgetSizeObject, 0, len(*in))
	for _, s := range *in {
		sizes = append(sizes, dashboardWidgetSizeObject{
			ColumnSpan: dashboardWidgetInt64(s.ColumnSpan),
			RowSpan:    dashboardWidgetInt64(s.RowSpan),
		})
	}
	return types.ListValueFrom(ctx, elem, sizes)
}

func flattenDashboardWidgetLightbox(ctx context.Context, in *azdodashboard.LightboxOptions) (types.Object, diag.Diagnostics) {
	if in == nil {
		return types.ObjectNull(dashboardWidgetLightboxAttrTypes), nil
	}
	return types.ObjectValueFrom(ctx, dashboardWidgetLightboxAttrTypes, dashboardWidgetLightboxObject{
		Height:    dashboardWidgetInt64(in.Height),
		Resizable: dashboardWidgetBool(in.Resizable),
		Width:     dashboardWidgetInt64(in.Width),
	})
}

func dashboardWidgetStringList(ctx context.Context, in *[]string) (types.List, diag.Diagnostics) {
	if in == nil {
		return types.ListNull(types.StringType), nil
	}
	return types.ListValueFrom(ctx, types.StringType, *in)
}

func dashboardWidgetBool(in *bool) types.Bool { return types.BoolPointerValue(in) }

func dashboardWidgetInt64(in *int) types.Int64 {
	if in == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*in))
}
