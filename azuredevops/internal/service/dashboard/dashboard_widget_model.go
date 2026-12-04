package dashboard

import (
	"encoding/json"
	"reflect"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
)

// dashboardWidgetModel is the state model shared by the betterado_dashboard_widget
// resource and data source.
type dashboardWidgetModel struct {
	ID                                  types.String `tfsdk:"id"`
	ProjectID                           types.String `tfsdk:"project_id"`
	TeamID                              types.String `tfsdk:"team_id"`
	DashboardID                         types.String `tfsdk:"dashboard_id"`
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
	IsNameConfigurable                  types.Bool   `tfsdk:"is_name_configurable"`
	ConfigurationContributionID         types.String `tfsdk:"configuration_contribution_id"`
	ConfigurationContributionRelativeID types.String `tfsdk:"configuration_contribution_relative_id"`
	LoadingImageURL                     types.String `tfsdk:"loading_image_url"`
	TypeID                              types.String `tfsdk:"type_id"`
	ETag                                types.String `tfsdk:"etag"`
	DashboardETag                       types.String `tfsdk:"dashboard_etag"`
}

// dashboardWidgetKnown reports whether v carries a configured or planned value.
func dashboardWidgetKnown(v attr.Value) bool {
	return !v.IsNull() && !v.IsUnknown()
}

func dashboardWidgetIntPtr(v types.Int64) *int {
	if !dashboardWidgetKnown(v) {
		return nil
	}
	i := int(v.ValueInt64())
	return &i
}

func dashboardWidgetStringPtr(v types.String) *string {
	if !dashboardWidgetKnown(v) {
		return nil
	}
	s := v.ValueString()
	return &s
}

// dashboardWidgetExpand builds the REST body of a widget from the plan. Values that
// are null or still unknown are left out so the service applies its own default.
func dashboardWidgetExpand(m *dashboardWidgetModel) *azdodashboard.Widget {
	w := &azdodashboard.Widget{
		Name:           dashboardWidgetStringPtr(m.Name),
		ContributionId: dashboardWidgetStringPtr(m.ContributionID),
		Settings:       dashboardWidgetStringPtr(m.Settings),
		ArtifactId:     dashboardWidgetStringPtr(m.ArtifactID),
	}
	if dashboardWidgetKnown(m.PositionRow) || dashboardWidgetKnown(m.PositionColumn) {
		w.Position = &azdodashboard.WidgetPosition{
			Row:    dashboardWidgetIntPtr(m.PositionRow),
			Column: dashboardWidgetIntPtr(m.PositionColumn),
		}
	}
	if dashboardWidgetKnown(m.SizeRowSpan) || dashboardWidgetKnown(m.SizeColumnSpan) {
		w.Size = &azdodashboard.WidgetSize{
			RowSpan:    dashboardWidgetIntPtr(m.SizeRowSpan),
			ColumnSpan: dashboardWidgetIntPtr(m.SizeColumnSpan),
		}
	}
	if dashboardWidgetKnown(m.SettingsVersionMajor) || dashboardWidgetKnown(m.SettingsVersionMinor) || dashboardWidgetKnown(m.SettingsVersionPatch) {
		w.SettingsVersion = &azdodashboard.SemanticVersion{
			Major: dashboardWidgetIntPtr(m.SettingsVersionMajor),
			Minor: dashboardWidgetIntPtr(m.SettingsVersionMinor),
			Patch: dashboardWidgetIntPtr(m.SettingsVersionPatch),
		}
	}
	return w
}

// The dashboardWidgetOr* helpers pick the value of one attribute out of a widget
// the service returned: a missing field means the service holds no value.
func dashboardWidgetOrString(api *string) types.String {
	if api == nil {
		return types.StringNull()
	}
	return types.StringValue(*api)
}

func dashboardWidgetOrInt(api *int) types.Int64 {
	if api == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*api))
}

func dashboardWidgetOrBool(api *bool) types.Bool {
	if api == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*api)
}

// dashboardWidgetFlatten copies a widget read from the service into m. The route
// attributes (project_id, team_id, dashboard_id) are never touched.
func dashboardWidgetFlatten(w *azdodashboard.Widget, m *dashboardWidgetModel) {
	if w.Id != nil {
		m.ID = types.StringValue(w.Id.String())
	}
	m.Name = dashboardWidgetOrString(w.Name)
	m.ContributionID = dashboardWidgetOrString(w.ContributionId)

	var pos azdodashboard.WidgetPosition
	if w.Position != nil {
		pos = *w.Position
	}
	m.PositionRow = dashboardWidgetOrInt(pos.Row)
	m.PositionColumn = dashboardWidgetOrInt(pos.Column)

	var size azdodashboard.WidgetSize
	if w.Size != nil {
		size = *w.Size
	}
	m.SizeRowSpan = dashboardWidgetOrInt(size.RowSpan)
	m.SizeColumnSpan = dashboardWidgetOrInt(size.ColumnSpan)

	m.Settings = dashboardWidgetFlattenSettings(w.Settings, m.Settings)

	var ver azdodashboard.SemanticVersion
	if w.SettingsVersion != nil {
		ver = *w.SettingsVersion
	}
	m.SettingsVersionMajor = dashboardWidgetOrInt(ver.Major)
	m.SettingsVersionMinor = dashboardWidgetOrInt(ver.Minor)
	m.SettingsVersionPatch = dashboardWidgetOrInt(ver.Patch)

	m.ArtifactID = dashboardWidgetOrString(w.ArtifactId)

	m.IsNameConfigurable = dashboardWidgetOrBool(w.IsNameConfigurable)
	m.ConfigurationContributionID = dashboardWidgetOrString(w.ConfigurationContributionId)
	m.ConfigurationContributionRelativeID = dashboardWidgetOrString(w.ConfigurationContributionRelativeId)
	m.LoadingImageURL = dashboardWidgetOrString(w.LoadingImageUrl)
	m.TypeID = dashboardWidgetOrString(w.TypeId)
	m.ETag = dashboardWidgetOrString(w.ETag)

	var dashboardETag *string
	if w.Dashboard != nil {
		dashboardETag = w.Dashboard.ETag
	}
	m.DashboardETag = dashboardWidgetOrString(dashboardETag)
}

// dashboardWidgetFlattenSettings keeps the configured settings text when the service
// holds the same JSON document in another spelling (key order, whitespace), so an
// equivalent re-serialisation never shows as a change.
func dashboardWidgetFlattenSettings(api *string, cur types.String) types.String {
	if api != nil && dashboardWidgetKnown(cur) && dashboardWidgetJSONEqual(*api, cur.ValueString()) {
		return cur
	}
	return dashboardWidgetOrString(api)
}

// dashboardWidgetJSONEqual reports whether a and b are the same JSON document.
func dashboardWidgetJSONEqual(a, b string) bool {
	var av, bv any
	if err := json.Unmarshal([]byte(a), &av); err != nil {
		return false
	}
	if err := json.Unmarshal([]byte(b), &bv); err != nil {
		return false
	}
	return reflect.DeepEqual(av, bv)
}
