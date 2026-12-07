//go:build all || dashboard

package dashboard

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func dashboardWidgetsDSRead(t *testing.T, mock *azdosdkmocks.MockDashboardClient, cfg dashboardWidgetsDSModel) (*datasource.ReadResponse, dashboardWidgetsDSModel) {
	t.Helper()
	var sch datasource.SchemaResponse
	NewDashboardWidgetsDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError(), "%v", sch.Diagnostics)

	cfg.ID = types.StringNull()
	cfg.ETag = types.StringNull()
	cfg.Widgets = types.ListNull(types.ObjectType{AttrTypes: dashboardWidgetsDSEntryAttrTypes})
	st := tfsdk.State{Schema: sch.Schema}
	require.False(t, st.Set(context.Background(), cfg).HasError())

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema, Raw: st.Raw}}
	ds := &DashboardWidgetsDataSource{client: &client.AggregatedClient{DashboardClient: mock, Ctx: context.Background()}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: sch.Schema, Raw: st.Raw}}, resp)

	var out dashboardWidgetsDSModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func dashboardWidgetsDSEntries(t *testing.T, out dashboardWidgetsDSModel) []dashboardWidgetsDSEntry {
	t.Helper()
	var entries []dashboardWidgetsDSEntry
	require.False(t, out.Widgets.ElementsAs(context.Background(), &entries, false).HasError())
	return entries
}

func dashboardWidgetsDSConfig(dashboardID string, team types.String) dashboardWidgetsDSModel {
	return dashboardWidgetsDSModel{
		ProjectID:   types.StringValue("proj"),
		DashboardID: types.StringValue(dashboardID),
		TeamID:      team,
	}
}

func TestDashboardWidgetsDataSource_Schema(t *testing.T) {
	var sch datasource.SchemaResponse
	NewDashboardWidgetsDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError())
	assert.True(t, sch.Schema.Attributes["project_id"].IsRequired())
	assert.True(t, sch.Schema.Attributes["dashboard_id"].IsRequired())
	assert.True(t, sch.Schema.Attributes["team_id"].IsOptional())
	assert.True(t, sch.Schema.Attributes["etag"].IsComputed())
	assert.True(t, sch.Schema.Attributes["widgets"].IsComputed())

	var meta datasource.MetadataResponse
	NewDashboardWidgetsDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_dashboard_widgets", meta.TypeName)
}

func TestDashboardWidgetsDataSource_Read_Widgets(t *testing.T) {
	dashboardID := uuid.New()
	w1, w2 := uuid.New(), uuid.New()
	str := func(s string) *string { return &s }
	num := func(i int) *int { return &i }
	flag := func(b bool) *bool { return &b }

	mock := azdosdkmocks.NewMockDashboardClient(gomock.NewController(t))
	mock.EXPECT().GetWidgets(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azdodashboard.GetWidgetsArgs) (*azdodashboard.WidgetsVersionedList, error) {
			require.Equal(t, "proj", *args.Project)
			require.Equal(t, dashboardID, *args.DashboardId)
			require.Equal(t, "team-1", *args.Team)
			return &azdodashboard.WidgetsVersionedList{
				ETag: &[]string{"7"},
				Widgets: &[]azdodashboard.Widget{
					{
						Id: &w1, Name: str("Notes"), ContributionId: str("ms.vss.Markdown"), IsEnabled: flag(true),
						Position:        &azdodashboard.WidgetPosition{Row: num(1), Column: num(2)},
						Size:            &azdodashboard.WidgetSize{RowSpan: num(2), ColumnSpan: num(3)},
						Settings:        str(`{"content":"hi"}`),
						SettingsVersion: &azdodashboard.SemanticVersion{Major: num(1), Minor: num(2), Patch: num(3)},
						ArtifactId:      str("artifact"), IsNameConfigurable: flag(true),
						ConfigurationContributionId:         str("ms.vss.Markdown.Configuration"),
						ConfigurationContributionRelativeId: str("Markdown.Configuration"),
						LoadingImageUrl:                     str("https://example.test/loading.png"),
						ContentUri:                          str("https://example.test/content"),
						TypeId:                              str("Markdown"), ETag: str("w1-etag"),
					},
					{Id: &w2},
				},
			}, nil
		},
	)

	resp, out := dashboardWidgetsDSRead(t, mock, dashboardWidgetsDSConfig(dashboardID.String(), types.StringValue("team-1")))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, dashboardID.String(), out.ID.ValueString())
	assert.Equal(t, "7", out.ETag.ValueString())

	entries := dashboardWidgetsDSEntries(t, out)
	require.Len(t, entries, 2)
	e := entries[0]
	assert.Equal(t, w1.String(), e.ID.ValueString())
	assert.Equal(t, "Notes", e.Name.ValueString())
	assert.Equal(t, "ms.vss.Markdown", e.ContributionID.ValueString())
	assert.Equal(t, int64(1), e.PositionRow.ValueInt64())
	assert.Equal(t, int64(2), e.PositionColumn.ValueInt64())
	assert.Equal(t, int64(2), e.SizeRowSpan.ValueInt64())
	assert.Equal(t, int64(3), e.SizeColumnSpan.ValueInt64())
	assert.Equal(t, `{"content":"hi"}`, e.Settings.ValueString())
	assert.Equal(t, int64(1), e.SettingsVersionMajor.ValueInt64())
	assert.Equal(t, int64(2), e.SettingsVersionMinor.ValueInt64())
	assert.Equal(t, int64(3), e.SettingsVersionPatch.ValueInt64())
	assert.Equal(t, "artifact", e.ArtifactID.ValueString())
	assert.True(t, e.IsEnabled.ValueBool())
	assert.True(t, e.IsNameConfigurable.ValueBool())
	assert.Equal(t, "ms.vss.Markdown.Configuration", e.ConfigurationContributionID.ValueString())
	assert.Equal(t, "Markdown.Configuration", e.ConfigurationContributionRelativeID.ValueString())
	assert.Equal(t, "https://example.test/loading.png", e.LoadingImageURL.ValueString())
	assert.Equal(t, "https://example.test/content", e.ContentURI.ValueString())
	assert.Equal(t, "Markdown", e.TypeID.ValueString())
	assert.Equal(t, "w1-etag", e.ETag.ValueString())

	sparse := entries[1]
	assert.Equal(t, w2.String(), sparse.ID.ValueString())
	assert.True(t, sparse.Name.IsNull())
	assert.True(t, sparse.PositionRow.IsNull())
	assert.True(t, sparse.SizeColumnSpan.IsNull())
	assert.True(t, sparse.SettingsVersionMajor.IsNull())
	assert.True(t, sparse.IsEnabled.IsNull())
}

func TestDashboardWidgetsDataSource_Read_NoTeamSendsNone(t *testing.T) {
	dashboardID := uuid.New()
	mock := azdosdkmocks.NewMockDashboardClient(gomock.NewController(t))
	mock.EXPECT().GetWidgets(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azdodashboard.GetWidgetsArgs) (*azdodashboard.WidgetsVersionedList, error) {
			require.Nil(t, args.Team)
			return &azdodashboard.WidgetsVersionedList{Widgets: &[]azdodashboard.Widget{}, ETag: &[]string{"2"}}, nil
		},
	)
	resp, out := dashboardWidgetsDSRead(t, mock, dashboardWidgetsDSConfig(dashboardID.String(), types.StringNull()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, out.Widgets.IsNull(), "no widgets is an empty list, not null")
	assert.Empty(t, dashboardWidgetsDSEntries(t, out))
}

// The service sends no ETag header for a dashboard that has never held a widget;
// the SDK then reports a one-element list holding an empty string.
func TestDashboardWidgetsDataSource_Read_AbsentETagIsNull(t *testing.T) {
	for name, etag := range map[string]*[]string{
		"nil list":     nil,
		"empty list":   {},
		"empty header": {""},
	} {
		t.Run(name, func(t *testing.T) {
			mock := azdosdkmocks.NewMockDashboardClient(gomock.NewController(t))
			mock.EXPECT().GetWidgets(gomock.Any(), gomock.Any()).Return(
				&azdodashboard.WidgetsVersionedList{Widgets: &[]azdodashboard.Widget{}, ETag: etag}, nil,
			)
			resp, out := dashboardWidgetsDSRead(t, mock, dashboardWidgetsDSConfig(uuid.NewString(), types.StringNull()))
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.True(t, out.ETag.IsNull())
		})
	}
}

func TestDashboardWidgetsDataSource_Read_InvalidDashboardID(t *testing.T) {
	mock := azdosdkmocks.NewMockDashboardClient(gomock.NewController(t)) // no call expected
	resp, _ := dashboardWidgetsDSRead(t, mock, dashboardWidgetsDSConfig("not-a-uuid", types.StringNull()))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "not-a-uuid")
}

func TestDashboardWidgetsDataSource_Read_ErrorIsReturned(t *testing.T) {
	mock := azdosdkmocks.NewMockDashboardClient(gomock.NewController(t))
	mock.EXPECT().GetWidgets(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp, _ := dashboardWidgetsDSRead(t, mock, dashboardWidgetsDSConfig(uuid.NewString(), types.StringNull()))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestDashboardWidgetsDataSource_Read_NilResponseIsAnError(t *testing.T) {
	mock := azdosdkmocks.NewMockDashboardClient(gomock.NewController(t))
	mock.EXPECT().GetWidgets(gomock.Any(), gomock.Any()).Return(nil, nil)
	resp, _ := dashboardWidgetsDSRead(t, mock, dashboardWidgetsDSConfig(uuid.NewString(), types.StringNull()))
	require.True(t, resp.Diagnostics.HasError())
}

func TestDashboardWidgetsDataSource_Configure(t *testing.T) {
	ds := &DashboardWidgetsDataSource{}
	resp := &datasource.ConfigureResponse{}
	ds.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: 42}, resp)
	assert.True(t, resp.Diagnostics.HasError())

	resp = &datasource.ConfigureResponse{}
	agg := &client.AggregatedClient{}
	ds.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: agg}, resp)
	assert.False(t, resp.Diagnostics.HasError())
	assert.Same(t, agg, ds.client)
}
