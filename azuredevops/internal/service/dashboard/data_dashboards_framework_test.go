//go:build all || dashboard

package dashboard

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func dashboardsDSRead(t *testing.T, mock *azdosdkmocks.MockDashboardClient, cfg dashboardsDSModel) (*datasource.ReadResponse, dashboardsDSModel) {
	t.Helper()
	var sch datasource.SchemaResponse
	NewDashboardsDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError(), "%v", sch.Diagnostics)

	cfg.ID = types.StringNull()
	cfg.Dashboards = types.ListNull(types.ObjectType{AttrTypes: dashboardsDSEntryAttrTypes})
	st := tfsdk.State{Schema: sch.Schema}
	require.False(t, st.Set(context.Background(), cfg).HasError())

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema, Raw: st.Raw}}
	ds := &DashboardsDataSource{client: &client.AggregatedClient{DashboardClient: mock, Ctx: context.Background()}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: sch.Schema, Raw: st.Raw}}, resp)

	var out dashboardsDSModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func dashboardsDSEntries(t *testing.T, out dashboardsDSModel) []dashboardsDSEntry {
	t.Helper()
	var entries []dashboardsDSEntry
	require.False(t, out.Dashboards.ElementsAs(context.Background(), &entries, false).HasError())
	return entries
}

func TestDashboardsDataSource_Schema(t *testing.T) {
	var sch datasource.SchemaResponse
	NewDashboardsDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError())
	assert.True(t, sch.Schema.Attributes["project_id"].IsRequired())
	assert.True(t, sch.Schema.Attributes["team_id"].IsOptional())
	assert.True(t, sch.Schema.Attributes["dashboards"].IsComputed())
	assert.True(t, sch.Schema.Attributes["id"].IsComputed())

	var meta datasource.MetadataResponse
	NewDashboardsDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_dashboards", meta.TypeName)
}

func TestDashboardsDataSource_Read_Project(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockDashboardClient(ctrl)

	id := uuid.New()
	group := uuid.New()
	owner := uuid.New()
	modifiedBy := uuid.New()
	modified := azuredevops.Time{Time: time.Date(2026, 12, 4, 13, 42, 36, 0, time.UTC)}
	scope := azdodashboard.DashboardScopeValues.Project_Team
	name, desc, etag := "Overview", "the default", "3"
	refresh, position := 5, 2

	mock.EXPECT().GetDashboardsByProject(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azdodashboard.GetDashboardsByProjectArgs) (*[]azdodashboard.Dashboard, error) {
			require.Equal(t, "proj", *args.Project)
			require.Nil(t, args.Team, "no team was configured")
			return &[]azdodashboard.Dashboard{{
				Id: &id, Name: &name, Description: &desc, RefreshInterval: &refresh, Position: &position,
				ETag: &etag, GroupId: &group, OwnerId: &owner, ModifiedBy: &modifiedBy, ModifiedDate: &modified,
				DashboardScope: &scope,
			}}, nil
		},
	)

	resp, out := dashboardsDSRead(t, mock, dashboardsDSModel{ProjectID: types.StringValue("proj"), TeamID: types.StringNull()})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "proj", out.ID.ValueString())

	entries := dashboardsDSEntries(t, out)
	require.Len(t, entries, 1)
	e := entries[0]
	assert.Equal(t, id.String(), e.ID.ValueString())
	assert.Equal(t, "Overview", e.Name.ValueString())
	assert.Equal(t, "the default", e.Description.ValueString())
	assert.Equal(t, int64(5), e.RefreshInterval.ValueInt64())
	assert.Equal(t, int64(2), e.Position.ValueInt64())
	assert.Equal(t, "3", e.ETag.ValueString())
	assert.Equal(t, group.String(), e.GroupID.ValueString())
	assert.Equal(t, owner.String(), e.OwnerID.ValueString())
	assert.Equal(t, modifiedBy.String(), e.ModifiedBy.ValueString())
	assert.Equal(t, "2026-12-04T13:42:36Z", e.ModifiedDate.ValueString())
	assert.Equal(t, "project_Team", e.DashboardScope.ValueString())
}

func TestDashboardsDataSource_Read_Team(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockDashboardClient(ctrl)
	mock.EXPECT().GetDashboardsByProject(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azdodashboard.GetDashboardsByProjectArgs) (*[]azdodashboard.Dashboard, error) {
			require.Equal(t, "team-1", *args.Team)
			return &[]azdodashboard.Dashboard{}, nil
		},
	)

	resp, out := dashboardsDSRead(t, mock, dashboardsDSModel{ProjectID: types.StringValue("proj"), TeamID: types.StringValue("team-1")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "proj/team-1", out.ID.ValueString())
	assert.False(t, out.Dashboards.IsNull(), "an empty list is an empty list, not null")
	assert.Empty(t, dashboardsDSEntries(t, out))
}

func TestDashboardsDataSource_Read_OmittedFieldsAreNull(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockDashboardClient(ctrl)
	id := uuid.New()
	mock.EXPECT().GetDashboardsByProject(gomock.Any(), gomock.Any()).Return(
		&[]azdodashboard.Dashboard{{Id: &id}}, nil,
	)

	resp, out := dashboardsDSRead(t, mock, dashboardsDSModel{ProjectID: types.StringValue("proj"), TeamID: types.StringNull()})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	e := dashboardsDSEntries(t, out)[0]
	assert.True(t, e.Name.IsNull())
	assert.True(t, e.RefreshInterval.IsNull())
	assert.True(t, e.ModifiedDate.IsNull())
	assert.True(t, e.GroupID.IsNull())
	assert.True(t, e.DashboardScope.IsNull())
}

func TestDashboardsDataSource_Read_ErrorIsReturned(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockDashboardClient(ctrl)
	mock.EXPECT().GetDashboardsByProject(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp, _ := dashboardsDSRead(t, mock, dashboardsDSModel{ProjectID: types.StringValue("proj"), TeamID: types.StringNull()})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestDashboardsDataSource_Read_NilResponseIsAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockDashboardClient(ctrl)
	mock.EXPECT().GetDashboardsByProject(gomock.Any(), gomock.Any()).Return(nil, nil)

	resp, _ := dashboardsDSRead(t, mock, dashboardsDSModel{ProjectID: types.StringValue("proj"), TeamID: types.StringNull()})
	require.True(t, resp.Diagnostics.HasError())
}

func TestDashboardsDataSource_Configure(t *testing.T) {
	ds := &DashboardsDataSource{}
	resp := &datasource.ConfigureResponse{}
	ds.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: "wrong"}, resp)
	assert.True(t, resp.Diagnostics.HasError())

	resp = &datasource.ConfigureResponse{}
	agg := &client.AggregatedClient{}
	ds.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: agg}, resp)
	assert.False(t, resp.Diagnostics.HasError())
	assert.Same(t, agg, ds.client)
}
