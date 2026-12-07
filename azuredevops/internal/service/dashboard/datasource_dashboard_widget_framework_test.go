//go:build all || dashboard

package dashboard

import (
	"context"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func dashboardWidgetTestDataSource(t *testing.T) (*DashboardWidgetDataSource, *azdosdkmocks.MockDashboardClient) {
	t.Helper()
	m := azdosdkmocks.NewMockDashboardClient(gomock.NewController(t))
	return &DashboardWidgetDataSource{client: &client.AggregatedClient{DashboardClient: m, Ctx: context.Background()}}, m
}

func dashboardWidgetTestDataSourceSchema(t *testing.T) dschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewDashboardWidgetDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	return resp.Schema
}

func dashboardWidgetTestReadDataSource(t *testing.T, d *DashboardWidgetDataSource, cfg dashboardWidgetModel) (*datasource.ReadResponse, dashboardWidgetModel) {
	t.Helper()
	s := dashboardWidgetTestDataSourceSchema(t)
	raw := tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)
	st := tfsdk.State{Schema: s, Raw: raw}
	require.False(t, st.Set(context.Background(), &cfg).HasError())

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: raw}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: st.Raw}}, resp)
	var got dashboardWidgetModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestUnitDashboardWidgetDataSource_Schema(t *testing.T) {
	d := NewDashboardWidgetDataSource().(*DashboardWidgetDataSource)
	var meta datasource.MetadataResponse
	d.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_dashboard_widget", meta.TypeName)

	ds := dashboardWidgetTestDataSourceSchema(t)
	rs := dashboardWidgetTestSchema(t)
	for name := range rs.Attributes {
		assert.Contains(t, ds.Attributes, name, "the data source exposes %s like the resource", name)
	}
	assert.Len(t, ds.Attributes, len(rs.Attributes))
	for _, name := range []string{"id", "project_id", "dashboard_id"} {
		assert.True(t, ds.Attributes[name].IsRequired(), "%s selects the widget", name)
	}
	assert.True(t, ds.Attributes["team_id"].IsOptional())
	for name, a := range ds.Attributes {
		switch name {
		case "id", "project_id", "dashboard_id", "team_id":
		default:
			assert.True(t, a.IsComputed() && !a.IsOptional() && !a.IsRequired(), "%s is read back", name)
		}
	}
}

func TestUnitDashboardWidgetDataSource_Configure(t *testing.T) {
	d := &DashboardWidgetDataSource{}
	var resp datasource.ConfigureResponse
	d.Configure(context.Background(), datasource.ConfigureRequest{}, &resp)
	assert.False(t, resp.Diagnostics.HasError())

	d.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: 42}, &resp)
	assert.True(t, resp.Diagnostics.HasError())

	agg := &client.AggregatedClient{}
	resp = datasource.ConfigureResponse{}
	d.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: agg}, &resp)
	assert.False(t, resp.Diagnostics.HasError())
	assert.Same(t, agg, d.client)
}

func dashboardWidgetTestDataSourceConfig() dashboardWidgetModel {
	return dashboardWidgetModel{
		ID:          types.StringValue(dashboardWidgetTestID),
		ProjectID:   types.StringValue(dashboardWidgetTestProject),
		TeamID:      types.StringValue(dashboardWidgetTestTeam),
		DashboardID: types.StringValue(dashboardWidgetTestDashboard),
	}
}

func TestUnitDashboardWidgetDataSource_Read(t *testing.T) {
	d, m := dashboardWidgetTestDataSource(t)
	m.EXPECT().GetWidget(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args azdodashboard.GetWidgetArgs) (*azdodashboard.Widget, error) {
		assert.Equal(t, dashboardWidgetTestProject, *args.Project)
		require.NotNil(t, args.Team)
		assert.Equal(t, dashboardWidgetTestTeam, *args.Team)
		assert.Equal(t, dashboardWidgetTestDashboard, args.DashboardId.String())
		assert.Equal(t, dashboardWidgetTestID, args.WidgetId.String())
		return dashboardWidgetTestStored(), nil
	})

	resp, got := dashboardWidgetTestReadDataSource(t, d, dashboardWidgetTestDataSourceConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, dashboardWidgetTestID, got.ID.ValueString())
	assert.Equal(t, "title", got.Name.ValueString())
	assert.Equal(t, dashboardWidgetTestMarkdown, got.ContributionID.ValueString())
	assert.EqualValues(t, 4, got.SizeColumnSpan.ValueInt64())
	assert.Equal(t, "5", got.ETag.ValueString())
	assert.Equal(t, dashboardWidgetTestTeam, got.TeamID.ValueString())
}

func TestUnitDashboardWidgetDataSource_Read_Errors(t *testing.T) {
	t.Run("service error", func(t *testing.T) {
		d, m := dashboardWidgetTestDataSource(t)
		m.EXPECT().GetWidget(gomock.Any(), gomock.Any()).Return(nil, dashboardWidgetTestError(http.StatusNotFound, "VS402411: Widget does not exist"))
		resp, _ := dashboardWidgetTestReadDataSource(t, d, dashboardWidgetTestDataSourceConfig())
		require.True(t, resp.Diagnostics.HasError(), "a data source of a missing widget fails, it does not return nothing")
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "VS402411")
	})

	t.Run("no widget returned", func(t *testing.T) {
		d, m := dashboardWidgetTestDataSource(t)
		m.EXPECT().GetWidget(gomock.Any(), gomock.Any()).Return(nil, nil)
		resp, _ := dashboardWidgetTestReadDataSource(t, d, dashboardWidgetTestDataSourceConfig())
		assert.True(t, resp.Diagnostics.HasError())
	})

	t.Run("invalid ids", func(t *testing.T) {
		d, _ := dashboardWidgetTestDataSource(t)
		cfg := dashboardWidgetTestDataSourceConfig()
		cfg.DashboardID = types.StringValue("nope")
		resp, _ := dashboardWidgetTestReadDataSource(t, d, cfg)
		assert.True(t, resp.Diagnostics.HasError())

		cfg = dashboardWidgetTestDataSourceConfig()
		cfg.ID = types.StringValue("nope")
		resp, _ = dashboardWidgetTestReadDataSource(t, d, cfg)
		assert.True(t, resp.Diagnostics.HasError())
	})
}
