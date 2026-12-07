//go:build all || dashboard

package dashboard

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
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

func dashboardWidgetTypeDSRead(t *testing.T, mock *azdosdkmocks.MockDashboardClient, contribution string, project types.String) (*datasource.ReadResponse, dashboardWidgetTypeDSModel) {
	t.Helper()
	var sch datasource.SchemaResponse
	NewDashboardWidgetTypeDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError(), "%v", sch.Diagnostics)

	cfg := dashboardWidgetTypeDSNullModel()
	cfg.ContributionID = types.StringValue(contribution)
	cfg.ProjectID = project
	st := tfsdk.State{Schema: sch.Schema}
	require.False(t, st.Set(context.Background(), cfg).HasError())

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema, Raw: st.Raw}}
	ds := &DashboardWidgetTypeDataSource{client: &client.AggregatedClient{DashboardClient: mock, Ctx: context.Background()}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: sch.Schema, Raw: st.Raw}}, resp)

	var out dashboardWidgetTypeDSModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func dashboardWidgetTypeDSStr(s string) *string { return &s }
func dashboardWidgetTypeDSInt(i int) *int       { return &i }
func dashboardWidgetTypeDSBool(b bool) *bool    { return &b }

func dashboardWidgetTypeDSFull() *azdodashboard.WidgetMetadataResponse {
	scopes := []azdodashboard.WidgetScope{azdodashboard.WidgetScopeValues.Project_Team}
	return &azdodashboard.WidgetMetadataResponse{
		Uri: dashboardWidgetTypeDSStr("https://example.test/_apis/Dashboard/WidgetTypes/ms.vss.Widget"),
		WidgetMetadata: &azdodashboard.WidgetMetadata{
			AllowedSizes: &[]azdodashboard.WidgetSize{
				{ColumnSpan: dashboardWidgetTypeDSInt(2), RowSpan: dashboardWidgetTypeDSInt(1)},
				{ColumnSpan: dashboardWidgetTypeDSInt(4), RowSpan: dashboardWidgetTypeDSInt(3)},
			},
			AnalyticsServiceRequired:            dashboardWidgetTypeDSBool(true),
			CatalogIconUrl:                      dashboardWidgetTypeDSStr("https://example.test/icon.png"),
			CatalogInfoUrl:                      dashboardWidgetTypeDSStr("https://example.test/info"),
			ConfigurationContributionId:         dashboardWidgetTypeDSStr("ms.vss.Widget.Configuration"),
			ConfigurationContributionRelativeId: dashboardWidgetTypeDSStr("Widget.Configuration"),
			ConfigurationRequired:               dashboardWidgetTypeDSBool(true),
			ContentUri:                          dashboardWidgetTypeDSStr("https://example.test/content"),
			ContributionId:                      dashboardWidgetTypeDSStr("ms.vss.Widget"),
			DefaultSettings:                     dashboardWidgetTypeDSStr(`{"a":1}`),
			Description:                         dashboardWidgetTypeDSStr("A widget"),
			IsEnabled:                           dashboardWidgetTypeDSBool(true),
			IsNameConfigurable:                  dashboardWidgetTypeDSBool(false),
			IsVisibleFromCatalog:                dashboardWidgetTypeDSBool(true),
			Keywords:                            &[]string{"graph"},
			LightboxOptions: &azdodashboard.LightboxOptions{
				Height: dashboardWidgetTypeDSInt(500), Resizable: dashboardWidgetTypeDSBool(true), Width: dashboardWidgetTypeDSInt(600),
			},
			LoadingImageUrl: dashboardWidgetTypeDSStr("https://example.test/loading.png"),
			Name:            dashboardWidgetTypeDSStr("Markdown"),
			PublisherName:   dashboardWidgetTypeDSStr("ms"),
			SupportedScopes: &scopes,
			Tags:            &[]string{"general", "notes"},
			Targets:         &[]string{"ms.vss-dashboards-web.widget-catalog"},
		},
	}
}

// dashboardWidgetTypeDSNullModel returns a model with every attribute null,
// typed so it can be set into state.
func dashboardWidgetTypeDSNullModel() dashboardWidgetTypeDSModel {
	return dashboardWidgetTypeDSModel{
		ID:                                  types.StringNull(),
		ContributionID:                      types.StringNull(),
		ProjectID:                           types.StringNull(),
		URI:                                 types.StringNull(),
		AllowedSizes:                        types.ListNull(types.ObjectType{AttrTypes: dashboardWidgetTypeDSSizeAttrTypes}),
		AnalyticsServiceRequired:            types.BoolNull(),
		CatalogIconURL:                      types.StringNull(),
		CatalogInfoURL:                      types.StringNull(),
		ConfigurationContributionID:         types.StringNull(),
		ConfigurationContributionRelativeID: types.StringNull(),
		ConfigurationRequired:               types.BoolNull(),
		ContentURI:                          types.StringNull(),
		DefaultSettings:                     types.StringNull(),
		Description:                         types.StringNull(),
		IsEnabled:                           types.BoolNull(),
		IsNameConfigurable:                  types.BoolNull(),
		IsVisibleFromCatalog:                types.BoolNull(),
		Keywords:                            types.ListNull(types.StringType),
		LightboxOptions:                     types.ObjectNull(dashboardWidgetTypeDSLightboxAttrTypes),
		LoadingImageURL:                     types.StringNull(),
		Name:                                types.StringNull(),
		PublisherName:                       types.StringNull(),
		SupportedScopes:                     types.ListNull(types.StringType),
		Tags:                                types.ListNull(types.StringType),
		Targets:                             types.ListNull(types.StringType),
	}
}

func TestDashboardWidgetTypeDataSource_Schema(t *testing.T) {
	var sch datasource.SchemaResponse
	NewDashboardWidgetTypeDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError())
	assert.True(t, sch.Schema.Attributes["contribution_id"].IsRequired())
	assert.True(t, sch.Schema.Attributes["project_id"].IsOptional())
	for _, name := range []string{"id", "uri", "name", "allowed_sizes", "lightbox_options", "supported_scopes"} {
		assert.True(t, sch.Schema.Attributes[name].IsComputed(), name)
	}

	var meta datasource.MetadataResponse
	NewDashboardWidgetTypeDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_dashboard_widget_type", meta.TypeName)
}

func TestDashboardWidgetTypeDataSource_Read_Full(t *testing.T) {
	mock := azdosdkmocks.NewMockDashboardClient(gomock.NewController(t))
	mock.EXPECT().GetWidgetMetadata(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azdodashboard.GetWidgetMetadataArgs) (*azdodashboard.WidgetMetadataResponse, error) {
			require.Equal(t, "ms.vss.Widget", *args.ContributionId)
			require.Equal(t, "proj", *args.Project)
			return dashboardWidgetTypeDSFull(), nil
		},
	)

	resp, out := dashboardWidgetTypeDSRead(t, mock, "ms.vss.Widget", types.StringValue("proj"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "ms.vss.Widget", out.ID.ValueString())
	assert.Equal(t, "ms.vss.Widget", out.ContributionID.ValueString())
	assert.Equal(t, "https://example.test/_apis/Dashboard/WidgetTypes/ms.vss.Widget", out.URI.ValueString())
	assert.Equal(t, "Markdown", out.Name.ValueString())
	assert.Equal(t, "ms", out.PublisherName.ValueString())
	assert.Equal(t, "A widget", out.Description.ValueString())
	assert.Equal(t, `{"a":1}`, out.DefaultSettings.ValueString())
	assert.True(t, out.ConfigurationRequired.ValueBool())
	assert.True(t, out.AnalyticsServiceRequired.ValueBool())
	assert.False(t, out.IsNameConfigurable.ValueBool())
	assert.True(t, out.IsEnabled.ValueBool())
	assert.True(t, out.IsVisibleFromCatalog.ValueBool())
	assert.Equal(t, "ms.vss.Widget.Configuration", out.ConfigurationContributionID.ValueString())

	var sizes []dashboardWidgetTypeDSSize
	require.False(t, out.AllowedSizes.ElementsAs(context.Background(), &sizes, false).HasError())
	require.Len(t, sizes, 2)
	assert.Equal(t, int64(4), sizes[1].ColumnSpan.ValueInt64())
	assert.Equal(t, int64(3), sizes[1].RowSpan.ValueInt64())

	var box dashboardWidgetTypeDSLightbox
	require.False(t, out.LightboxOptions.As(context.Background(), &box, basetypes.ObjectAsOptions{}).HasError())
	assert.Equal(t, int64(500), box.Height.ValueInt64())
	assert.Equal(t, int64(600), box.Width.ValueInt64())
	assert.True(t, box.Resizable.ValueBool())

	var tags, scopes []string
	require.False(t, out.Tags.ElementsAs(context.Background(), &tags, false).HasError())
	assert.Equal(t, []string{"general", "notes"}, tags)
	require.False(t, out.SupportedScopes.ElementsAs(context.Background(), &scopes, false).HasError())
	assert.Equal(t, []string{"project_Team"}, scopes)
}

func TestDashboardWidgetTypeDataSource_Read_NoProject(t *testing.T) {
	mock := azdosdkmocks.NewMockDashboardClient(gomock.NewController(t))
	mock.EXPECT().GetWidgetMetadata(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azdodashboard.GetWidgetMetadataArgs) (*azdodashboard.WidgetMetadataResponse, error) {
			require.Nil(t, args.Project, "the catalogue entry is organisation-wide: no project is sent")
			return dashboardWidgetTypeDSFull(), nil
		},
	)
	resp, out := dashboardWidgetTypeDSRead(t, mock, "ms.vss.Widget", types.StringNull())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "ms.vss.Widget", out.ID.ValueString())
}

func TestDashboardWidgetTypeDataSource_Read_OmittedFieldsAreNull(t *testing.T) {
	mock := azdosdkmocks.NewMockDashboardClient(gomock.NewController(t))
	mock.EXPECT().GetWidgetMetadata(gomock.Any(), gomock.Any()).Return(
		&azdodashboard.WidgetMetadataResponse{WidgetMetadata: &azdodashboard.WidgetMetadata{Name: dashboardWidgetTypeDSStr("Sparse")}}, nil,
	)

	resp, out := dashboardWidgetTypeDSRead(t, mock, "ms.vss.Sparse", types.StringNull())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "Sparse", out.Name.ValueString())
	assert.True(t, out.URI.IsNull())
	assert.True(t, out.Description.IsNull())
	assert.True(t, out.IsEnabled.IsNull())
	assert.True(t, out.LightboxOptions.IsNull())
	assert.True(t, out.AllowedSizes.IsNull())
	assert.True(t, out.Tags.IsNull())
}

func TestDashboardWidgetTypeDataSource_Read_ErrorIsReturned(t *testing.T) {
	mock := azdosdkmocks.NewMockDashboardClient(gomock.NewController(t))
	mock.EXPECT().GetWidgetMetadata(gomock.Any(), gomock.Any()).Return(nil, errors.New("VS402439: No widget metadata can be found in the catalog"))

	resp, _ := dashboardWidgetTypeDSRead(t, mock, "nope.nothing", types.StringNull())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "VS402439")
}

func TestDashboardWidgetTypeDataSource_Read_EmptyResponseIsAnError(t *testing.T) {
	mock := azdosdkmocks.NewMockDashboardClient(gomock.NewController(t))
	mock.EXPECT().GetWidgetMetadata(gomock.Any(), gomock.Any()).Return(&azdodashboard.WidgetMetadataResponse{}, nil)

	resp, _ := dashboardWidgetTypeDSRead(t, mock, "ms.vss.Widget", types.StringNull())
	require.True(t, resp.Diagnostics.HasError())
}

func TestDashboardWidgetTypeDataSource_Configure(t *testing.T) {
	ds := &DashboardWidgetTypeDataSource{}
	resp := &datasource.ConfigureResponse{}
	ds.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: 42}, resp)
	assert.True(t, resp.Diagnostics.HasError())

	resp = &datasource.ConfigureResponse{}
	agg := &client.AggregatedClient{}
	ds.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: agg}, resp)
	assert.False(t, resp.Diagnostics.HasError())
	assert.Same(t, agg, ds.client)
}
