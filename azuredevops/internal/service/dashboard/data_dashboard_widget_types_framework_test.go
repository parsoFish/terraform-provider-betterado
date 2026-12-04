//go:build all || dashboard

package dashboard

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func dashboardWidgetTypesSchema(t *testing.T) datasource.SchemaResponse {
	t.Helper()
	var sch datasource.SchemaResponse
	NewDashboardWidgetTypesDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError(), "%v", sch.Diagnostics)
	return sch
}

// dashboardWidgetTypesRead runs Read over a configuration and decodes the state.
func dashboardWidgetTypesRead(t *testing.T, agg *client.AggregatedClient, scope string, project types.String) (*datasource.ReadResponse, dashboardWidgetTypesModel) {
	t.Helper()
	sch := dashboardWidgetTypesSchema(t)
	cfg := dashboardWidgetTypesModel{
		ID:          types.StringNull(),
		Scope:       types.StringValue(scope),
		ProjectID:   project,
		WidgetTypes: types.ListNull(types.ObjectType{AttrTypes: dashboardWidgetTypeAttrTypes}),
	}
	st := tfsdk.State{Schema: sch.Schema}
	require.False(t, st.Set(context.Background(), cfg).HasError())

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema, Raw: st.Raw}}
	ds := &DashboardWidgetTypesDataSource{client: agg}
	ds.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: sch.Schema, Raw: st.Raw}}, resp)

	var out dashboardWidgetTypesModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func dashboardWidgetTypesMock(t *testing.T) (*azdosdkmocks.MockDashboardClient, *client.AggregatedClient) {
	t.Helper()
	mock := azdosdkmocks.NewMockDashboardClient(gomock.NewController(t))
	return mock, &client.AggregatedClient{DashboardClient: mock, Ctx: context.Background()}
}

func dashboardWidgetTypesStr(s string) *string { return &s }
func dashboardWidgetTypesInt(i int) *int       { return &i }
func dashboardWidgetTypesBool(b bool) *bool    { return &b }

func dashboardWidgetTypesFull() azdodashboard.WidgetMetadata {
	scopes := []azdodashboard.WidgetScope{azdodashboard.WidgetScopeValues.Collection_User, azdodashboard.WidgetScopeValues.Project_Team}
	return azdodashboard.WidgetMetadata{
		AllowedSizes: &[]azdodashboard.WidgetSize{
			{ColumnSpan: dashboardWidgetTypesInt(2), RowSpan: dashboardWidgetTypesInt(1)},
			{ColumnSpan: dashboardWidgetTypesInt(4), RowSpan: dashboardWidgetTypesInt(3)},
		},
		AnalyticsServiceRequired:            dashboardWidgetTypesBool(true),
		CatalogIconUrl:                      dashboardWidgetTypesStr("https://example.test/icon.svg"),
		CatalogInfoUrl:                      dashboardWidgetTypesStr("https://example.test/info"),
		ConfigurationContributionId:         dashboardWidgetTypesStr("ms.vss.Config"),
		ConfigurationContributionRelativeId: dashboardWidgetTypesStr("Config"),
		ConfigurationRequired:               dashboardWidgetTypesBool(true),
		ContentUri:                          dashboardWidgetTypesStr("https://example.test/content"),
		ContributionId:                      dashboardWidgetTypesStr("ms.vss.Widget"),
		DefaultSettings:                     dashboardWidgetTypesStr(`{"a":1}`),
		Description:                         dashboardWidgetTypesStr("A widget"),
		IsEnabled:                           dashboardWidgetTypesBool(true),
		IsNameConfigurable:                  dashboardWidgetTypesBool(false),
		IsVisibleFromCatalog:                dashboardWidgetTypesBool(true),
		Keywords:                            &[]string{"graph", "trend"},
		LightboxOptions: &azdodashboard.LightboxOptions{
			Height: dashboardWidgetTypesInt(600), Resizable: dashboardWidgetTypesBool(true), Width: dashboardWidgetTypesInt(800),
		},
		LoadingImageUrl: dashboardWidgetTypesStr("https://example.test/loading.png"),
		Name:            dashboardWidgetTypesStr("Burndown"),
		PublisherName:   dashboardWidgetTypesStr("ms"),
		SupportedScopes: &scopes,
		Tags:            &[]string{"boards"},
		Targets:         &[]string{"ms.vss-dashboards-web.widget-catalog"},
		TypeId:          dashboardWidgetTypesStr("Legacy.Burndown"),
	}
}

func dashboardWidgetTypesElements(t *testing.T, out dashboardWidgetTypesModel) []dashboardWidgetTypeObject {
	t.Helper()
	var objs []dashboardWidgetTypeObject
	require.False(t, out.WidgetTypes.ElementsAs(context.Background(), &objs, false).HasError())
	return objs
}

func TestUnitDashboardWidgetTypes_SchemaCoversEveryCatalogueField(t *testing.T) {
	sch := dashboardWidgetTypesSchema(t)
	nested, ok := sch.Schema.Attributes["widget_types"]
	require.True(t, ok)
	got := dashboardWidgetTypeAttrTypes
	for _, name := range []string{
		"allowed_sizes", "analytics_service_required", "catalog_icon_url", "catalog_info_url",
		"configuration_contribution_id", "configuration_contribution_relative_id", "configuration_required",
		"content_uri", "contribution_id", "default_settings", "description", "is_enabled",
		"is_name_configurable", "is_visible_from_catalog", "keywords", "lightbox_options",
		"loading_image_url", "name", "publisher_name", "supported_scopes", "tags", "targets",
	} {
		assert.Contains(t, got, name)
	}
	assert.True(t, nested.IsComputed())
	assert.True(t, sch.Schema.Attributes["scope"].IsRequired())
	assert.True(t, sch.Schema.Attributes["project_id"].IsOptional())
}

func TestUnitDashboardWidgetTypes_ScopeValidator(t *testing.T) {
	sch := dashboardWidgetTypesSchema(t)
	attr, ok := sch.Schema.Attributes["scope"].(interface{ StringValidators() []validator.String })
	require.True(t, ok)
	validators := attr.StringValidators()
	require.NotEmpty(t, validators)
	require.IsType(t, stringvalidator.OneOf(), validators[0])

	for scope, wantErr := range map[string]bool{
		"project_Team": false, "collection_User": false, "bogus": true, "project_team": true, "": true,
	} {
		resp := &validator.StringResponse{}
		for _, v := range validators {
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(scope)}, resp)
		}
		assert.Equal(t, wantErr, resp.Diagnostics.HasError(), "scope %q", scope)
	}
}

func TestUnitDashboardWidgetTypes_ReadsEveryField(t *testing.T) {
	mock, agg := dashboardWidgetTypesMock(t)
	mock.EXPECT().GetWidgetTypes(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azdodashboard.GetWidgetTypesArgs) (*azdodashboard.WidgetTypesResponse, error) {
			assert.Equal(t, azdodashboard.WidgetScopeValues.Project_Team, *args.Scope)
			require.NotNil(t, args.Project)
			assert.Equal(t, "proj-1", *args.Project)
			list := []azdodashboard.WidgetMetadata{dashboardWidgetTypesFull()}
			return &azdodashboard.WidgetTypesResponse{WidgetTypes: &list}, nil
		},
	)

	resp, out := dashboardWidgetTypesRead(t, agg, "project_Team", types.StringValue("proj-1"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "proj-1/project_Team", out.ID.ValueString())

	objs := dashboardWidgetTypesElements(t, out)
	require.Len(t, objs, 1)
	w := objs[0]
	assert.True(t, w.AnalyticsServiceRequired.ValueBool())
	assert.Equal(t, "https://example.test/icon.svg", w.CatalogIconURL.ValueString())
	assert.Equal(t, "https://example.test/info", w.CatalogInfoURL.ValueString())
	assert.Equal(t, "ms.vss.Config", w.ConfigurationContributionID.ValueString())
	assert.Equal(t, "Config", w.ConfigurationContributionRelativeID.ValueString())
	assert.True(t, w.ConfigurationRequired.ValueBool())
	assert.Equal(t, "https://example.test/content", w.ContentURI.ValueString())
	assert.Equal(t, "ms.vss.Widget", w.ContributionID.ValueString())
	assert.Equal(t, `{"a":1}`, w.DefaultSettings.ValueString())
	assert.Equal(t, "A widget", w.Description.ValueString())
	assert.True(t, w.IsEnabled.ValueBool())
	assert.False(t, w.IsEnabled.IsNull())
	assert.False(t, w.IsNameConfigurable.ValueBool())
	assert.False(t, w.IsNameConfigurable.IsNull(), "an explicit false is not null")
	assert.True(t, w.IsVisibleFromCatalog.ValueBool())
	assert.Equal(t, "https://example.test/loading.png", w.LoadingImageURL.ValueString())
	assert.Equal(t, "Burndown", w.Name.ValueString())
	assert.Equal(t, "ms", w.PublisherName.ValueString())
	assert.Equal(t, "Legacy.Burndown", w.TypeID.ValueString())

	var keywords, tags, targets, scopes []string
	require.False(t, w.Keywords.ElementsAs(context.Background(), &keywords, false).HasError())
	require.False(t, w.Tags.ElementsAs(context.Background(), &tags, false).HasError())
	require.False(t, w.Targets.ElementsAs(context.Background(), &targets, false).HasError())
	require.False(t, w.SupportedScopes.ElementsAs(context.Background(), &scopes, false).HasError())
	assert.Equal(t, []string{"graph", "trend"}, keywords)
	assert.Equal(t, []string{"boards"}, tags)
	assert.Equal(t, []string{"ms.vss-dashboards-web.widget-catalog"}, targets)
	assert.Equal(t, []string{"collection_User", "project_Team"}, scopes)

	var sizes []dashboardWidgetSizeObject
	require.False(t, w.AllowedSizes.ElementsAs(context.Background(), &sizes, false).HasError())
	require.Len(t, sizes, 2)
	assert.Equal(t, int64(2), sizes[0].ColumnSpan.ValueInt64())
	assert.Equal(t, int64(1), sizes[0].RowSpan.ValueInt64())
	assert.Equal(t, int64(4), sizes[1].ColumnSpan.ValueInt64())
	assert.Equal(t, int64(3), sizes[1].RowSpan.ValueInt64())

	var lightbox dashboardWidgetLightboxObject
	require.False(t, w.LightboxOptions.As(context.Background(), &lightbox, basetypes.ObjectAsOptions{}).HasError())
	assert.Equal(t, int64(600), lightbox.Height.ValueInt64())
	assert.True(t, lightbox.Resizable.ValueBool())
	assert.Equal(t, int64(800), lightbox.Width.ValueInt64())
}

func TestUnitDashboardWidgetTypes_AbsentFieldsAreNull(t *testing.T) {
	mock, agg := dashboardWidgetTypesMock(t)
	mock.EXPECT().GetWidgetTypes(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azdodashboard.GetWidgetTypesArgs) (*azdodashboard.WidgetTypesResponse, error) {
			assert.Equal(t, azdodashboard.WidgetScopeValues.Collection_User, *args.Scope)
			assert.Nil(t, args.Project, "no project_id: the organisation-wide catalogue")
			list := []azdodashboard.WidgetMetadata{{Name: dashboardWidgetTypesStr("Bare")}}
			return &azdodashboard.WidgetTypesResponse{WidgetTypes: &list}, nil
		},
	)

	resp, out := dashboardWidgetTypesRead(t, agg, "collection_User", types.StringNull())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "collection_User", out.ID.ValueString())

	objs := dashboardWidgetTypesElements(t, out)
	require.Len(t, objs, 1)
	w := objs[0]
	assert.Equal(t, "Bare", w.Name.ValueString())
	assert.True(t, w.Description.IsNull())
	assert.True(t, w.ContentURI.IsNull())
	assert.True(t, w.IsEnabled.IsNull())
	assert.True(t, w.AllowedSizes.IsNull())
	assert.True(t, w.Keywords.IsNull())
	assert.True(t, w.SupportedScopes.IsNull())
	assert.True(t, w.LightboxOptions.IsNull())
}

func TestUnitDashboardWidgetTypes_EmptyCatalogueIsAnEmptyList(t *testing.T) {
	mock, agg := dashboardWidgetTypesMock(t)
	mock.EXPECT().GetWidgetTypes(gomock.Any(), gomock.Any()).Return(&azdodashboard.WidgetTypesResponse{}, nil)

	resp, out := dashboardWidgetTypesRead(t, agg, "project_Team", types.StringNull())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, out.WidgetTypes.IsNull())
	assert.Empty(t, out.WidgetTypes.Elements())
}

func TestUnitDashboardWidgetTypes_ServiceErrorIsReported(t *testing.T) {
	mock, agg := dashboardWidgetTypesMock(t)
	mock.EXPECT().GetWidgetTypes(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp, _ := dashboardWidgetTypesRead(t, agg, "project_Team", types.StringNull())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestUnitDashboardWidgetTypes_UnconfiguredClientIsReported(t *testing.T) {
	resp, _ := dashboardWidgetTypesRead(t, nil, "project_Team", types.StringNull())
	require.True(t, resp.Diagnostics.HasError())
}

func TestUnitDashboardWidgetTypes_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewDashboardWidgetTypesDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_dashboard_widget_types", resp.TypeName)
}
