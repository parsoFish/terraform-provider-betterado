//go:build all || dashboard

package dashboard

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func dashboardWidgetTestResource(t *testing.T) (*DashboardWidgetResource, *azdosdkmocks.MockDashboardClient) {
	t.Helper()
	m := azdosdkmocks.NewMockDashboardClient(gomock.NewController(t))
	return &DashboardWidgetResource{client: &client.AggregatedClient{DashboardClient: m, Ctx: context.Background()}}, m
}

func dashboardWidgetTestSchema(t *testing.T) rschema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewDashboardWidgetResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	return resp.Schema
}

func dashboardWidgetTestNullRaw(s rschema.Schema) tftypes.Value {
	return tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)
}

func dashboardWidgetTestState(t *testing.T, m dashboardWidgetModel) tfsdk.State {
	t.Helper()
	s := dashboardWidgetTestSchema(t)
	st := tfsdk.State{Schema: s, Raw: dashboardWidgetTestNullRaw(s)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func dashboardWidgetTestPlan(t *testing.T, m dashboardWidgetModel) tfsdk.Plan {
	t.Helper()
	st := dashboardWidgetTestState(t, m)
	return tfsdk.Plan{Schema: st.Schema, Raw: st.Raw}
}

// dashboardWidgetTestPlanned is the plan Terraform hands to Create: what the
// configuration sets is known, everything the service decides is unknown.
func dashboardWidgetTestPlanned() dashboardWidgetModel {
	return dashboardWidgetModel{
		ID:                                  types.StringUnknown(),
		ProjectID:                           types.StringValue(dashboardWidgetTestProject),
		TeamID:                              types.StringNull(),
		DashboardID:                         types.StringValue(dashboardWidgetTestDashboard),
		Name:                                types.StringValue("title"),
		ContributionID:                      types.StringValue(dashboardWidgetTestMarkdown),
		PositionRow:                         types.Int64Value(2),
		PositionColumn:                      types.Int64Unknown(),
		SizeRowSpan:                         types.Int64Value(1),
		SizeColumnSpan:                      types.Int64Value(4),
		Settings:                            types.StringValue(`{"markdown":"x","b":[1,2]}`),
		SettingsVersionMajor:                types.Int64Unknown(),
		SettingsVersionMinor:                types.Int64Unknown(),
		SettingsVersionPatch:                types.Int64Unknown(),
		ArtifactID:                          types.StringUnknown(),
		IsNameConfigurable:                  types.BoolUnknown(),
		ConfigurationContributionID:         types.StringUnknown(),
		ConfigurationContributionRelativeID: types.StringUnknown(),
		LoadingImageURL:                     types.StringUnknown(),
		TypeID:                              types.StringUnknown(),
		ETag:                                types.StringUnknown(),
		DashboardETag:                       types.StringUnknown(),
	}
}

// dashboardWidgetTestStored is the widget as the service holds it for the planned values.
func dashboardWidgetTestStored() *azdodashboard.Widget {
	w := dashboardWidgetTestAPIWidget()
	w.Position.Column = converter.Int(1)
	return w
}

func dashboardWidgetTestRead(t *testing.T, r *DashboardWidgetResource, state tfsdk.State) (*resource.ReadResponse, dashboardWidgetModel) {
	t.Helper()
	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	var got dashboardWidgetModel
	if !resp.Diagnostics.HasError() && !resp.State.Raw.IsNull() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func dashboardWidgetTestStateModel() dashboardWidgetModel {
	m := dashboardWidgetTestPlanned()
	dashboardWidgetFlatten(dashboardWidgetTestStored(), &m)
	return m
}

func TestUnitDashboardWidgetResource_Schema(t *testing.T) {
	r := NewDashboardWidgetResource().(*DashboardWidgetResource)
	var meta resource.MetadataResponse
	r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_dashboard_widget", meta.TypeName)

	s := dashboardWidgetTestSchema(t)
	for _, name := range []string{"project_id", "dashboard_id", "name", "contribution_id", "size_row_span", "size_column_span"} {
		assert.True(t, s.Attributes[name].IsRequired(), "%s is required", name)
	}
	for _, name := range []string{"team_id"} {
		assert.True(t, s.Attributes[name].IsOptional(), "%s is optional", name)
	}
	for _, name := range []string{"position_row", "position_column", "settings", "settings_version_major", "settings_version_minor", "settings_version_patch", "artifact_id"} {
		assert.True(t, s.Attributes[name].IsOptional() && s.Attributes[name].IsComputed(), "%s is optional and computed", name)
	}
	for _, name := range []string{"id", "is_name_configurable", "configuration_contribution_id", "configuration_contribution_relative_id", "loading_image_url", "type_id", "etag", "dashboard_etag"} {
		assert.True(t, s.Attributes[name].IsComputed() && !s.Attributes[name].IsOptional(), "%s is computed", name)
	}
	assert.Len(t, s.Attributes, 22)
}

func TestUnitDashboardWidgetResource_Configure(t *testing.T) {
	r := &DashboardWidgetResource{}
	var resp resource.ConfigureResponse
	r.Configure(context.Background(), resource.ConfigureRequest{}, &resp)
	assert.False(t, resp.Diagnostics.HasError())
	assert.Nil(t, r.client)

	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: "wrong"}, &resp)
	assert.True(t, resp.Diagnostics.HasError())

	agg := &client.AggregatedClient{}
	resp = resource.ConfigureResponse{}
	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: agg}, &resp)
	assert.False(t, resp.Diagnostics.HasError())
	assert.Same(t, agg, r.client)
}

func TestUnitDashboardWidgetResource_Create_StateComesFromTheReadThatShowsTheWrite(t *testing.T) {
	r, m := dashboardWidgetTestResource(t)
	plan := dashboardWidgetTestPlan(t, dashboardWidgetTestPlanned())

	m.EXPECT().CreateWidget(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args azdodashboard.CreateWidgetArgs) (*azdodashboard.Widget, error) {
		assert.Equal(t, dashboardWidgetTestProject, *args.Project)
		assert.Nil(t, args.Team)
		assert.Equal(t, dashboardWidgetTestDashboard, args.DashboardId.String())
		assert.Equal(t, "title", *args.Widget.Name)
		assert.Equal(t, 2, *args.Widget.Position.Row)
		assert.Nil(t, args.Widget.Position.Column, "an unplanned column is left to the service")
		// The write answers with a thin echo: only the id and what was sent.
		return &azdodashboard.Widget{Id: converter.UUID(dashboardWidgetTestID), Name: converter.String("title")}, nil
	})

	stale := dashboardWidgetTestStored()
	stale.Name = converter.String("an earlier title")
	gomock.InOrder(
		m.EXPECT().GetWidget(gomock.Any(), gomock.Any()).Return(nil, dashboardWidgetTestError(http.StatusNotFound, "VS402411: Widget does not exist")),
		m.EXPECT().GetWidget(gomock.Any(), gomock.Any()).Return(stale, nil),
		m.EXPECT().GetWidget(gomock.Any(), gomock.Any()).Return(dashboardWidgetTestStored(), nil),
	)

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema, Raw: dashboardWidgetTestNullRaw(dashboardWidgetTestSchema(t))}}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got dashboardWidgetModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, dashboardWidgetTestID, got.ID.ValueString())
	assert.Equal(t, "title", got.Name.ValueString())
	assert.EqualValues(t, 1, got.PositionColumn.ValueInt64(), "the column the service chose")
	assert.Equal(t, `{"markdown":"x","b":[1,2]}`, got.Settings.ValueString())
	assert.Equal(t, "5", got.ETag.ValueString())
	assert.Equal(t, "9", got.DashboardETag.ValueString())
	assert.Equal(t, dashboardWidgetTestDashboard, got.DashboardID.ValueString())
	assert.False(t, got.SettingsVersionPatch.IsUnknown(), "no unknown value is left in state")
}

func TestUnitDashboardWidgetResource_Create_TeamRoute(t *testing.T) {
	r, m := dashboardWidgetTestResource(t)
	planned := dashboardWidgetTestPlanned()
	planned.TeamID = types.StringValue(dashboardWidgetTestTeam)
	plan := dashboardWidgetTestPlan(t, planned)

	m.EXPECT().CreateWidget(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args azdodashboard.CreateWidgetArgs) (*azdodashboard.Widget, error) {
		require.NotNil(t, args.Team)
		assert.Equal(t, dashboardWidgetTestTeam, *args.Team)
		return &azdodashboard.Widget{Id: converter.UUID(dashboardWidgetTestID)}, nil
	})
	m.EXPECT().GetWidget(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args azdodashboard.GetWidgetArgs) (*azdodashboard.Widget, error) {
		require.NotNil(t, args.Team)
		assert.Equal(t, dashboardWidgetTestTeam, *args.Team)
		return dashboardWidgetTestStored(), nil
	})

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema, Raw: dashboardWidgetTestNullRaw(dashboardWidgetTestSchema(t))}}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got dashboardWidgetModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, dashboardWidgetTestTeam, got.TeamID.ValueString(), "the configured team is kept")
}

func TestUnitDashboardWidgetResource_Create_ServiceErrors(t *testing.T) {
	t.Run("write fails", func(t *testing.T) {
		r, m := dashboardWidgetTestResource(t)
		m.EXPECT().CreateWidget(gomock.Any(), gomock.Any()).Return(nil, dashboardWidgetTestError(http.StatusBadRequest, "VS402508: size not supported"))
		plan := dashboardWidgetTestPlan(t, dashboardWidgetTestPlanned())
		resp := &resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema, Raw: dashboardWidgetTestNullRaw(dashboardWidgetTestSchema(t))}}
		r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "VS402508")
		assert.True(t, resp.State.Raw.IsNull(), "nothing was created, nothing is stored")
	})

	t.Run("no id returned", func(t *testing.T) {
		r, m := dashboardWidgetTestResource(t)
		m.EXPECT().CreateWidget(gomock.Any(), gomock.Any()).Return(&azdodashboard.Widget{}, nil)
		plan := dashboardWidgetTestPlan(t, dashboardWidgetTestPlanned())
		resp := &resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema, Raw: dashboardWidgetTestNullRaw(dashboardWidgetTestSchema(t))}}
		r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
		assert.True(t, resp.Diagnostics.HasError())
	})

	t.Run("invalid dashboard id", func(t *testing.T) {
		r, _ := dashboardWidgetTestResource(t)
		planned := dashboardWidgetTestPlanned()
		planned.DashboardID = types.StringValue("nope")
		plan := dashboardWidgetTestPlan(t, planned)
		resp := &resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema, Raw: dashboardWidgetTestNullRaw(dashboardWidgetTestSchema(t))}}
		r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
		assert.True(t, resp.Diagnostics.HasError())
	})

	t.Run("the write never shows: the widget stays in state, tainted", func(t *testing.T) {
		defer func(d time.Duration) { dashboardWidgetSettleTimeout = d }(dashboardWidgetSettleTimeout)
		dashboardWidgetSettleTimeout = 1500 * time.Millisecond

		r, m := dashboardWidgetTestResource(t)
		m.EXPECT().CreateWidget(gomock.Any(), gomock.Any()).Return(&azdodashboard.Widget{Id: converter.UUID(dashboardWidgetTestID)}, nil)
		stale := dashboardWidgetTestStored()
		stale.Name = converter.String("an earlier title")
		m.EXPECT().GetWidget(gomock.Any(), gomock.Any()).Return(stale, nil).MinTimes(1)

		plan := dashboardWidgetTestPlan(t, dashboardWidgetTestPlanned())
		resp := &resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema, Raw: dashboardWidgetTestNullRaw(dashboardWidgetTestSchema(t))}}
		r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "name", "the error names what the service does not show")

		var got dashboardWidgetModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, dashboardWidgetTestID, got.ID.ValueString(), "the identity is kept so a destroy can delete it")
		assert.Equal(t, dashboardWidgetTestDashboard, got.DashboardID.ValueString())
		assert.Equal(t, dashboardWidgetTestProject, got.ProjectID.ValueString())
	})
}

func TestUnitDashboardWidgetResource_Read(t *testing.T) {
	t.Run("current", func(t *testing.T) {
		r, m := dashboardWidgetTestResource(t)
		changed := dashboardWidgetTestStored()
		changed.Name = converter.String("renamed outside Terraform")
		m.EXPECT().GetWidget(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args azdodashboard.GetWidgetArgs) (*azdodashboard.Widget, error) {
			assert.Equal(t, dashboardWidgetTestID, args.WidgetId.String())
			assert.Equal(t, dashboardWidgetTestDashboard, args.DashboardId.String())
			assert.Equal(t, dashboardWidgetTestProject, *args.Project)
			return changed, nil
		})
		resp, got := dashboardWidgetTestRead(t, r, dashboardWidgetTestState(t, dashboardWidgetTestStateModel()))
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, "renamed outside Terraform", got.Name.ValueString(), "drift is reported")
	})

	t.Run("deleted outside Terraform", func(t *testing.T) {
		r, m := dashboardWidgetTestResource(t)
		m.EXPECT().GetWidget(gomock.Any(), gomock.Any()).Return(nil, dashboardWidgetTestError(http.StatusNotFound, "VS402411: Widget does not exist"))
		resp, _ := dashboardWidgetTestRead(t, r, dashboardWidgetTestState(t, dashboardWidgetTestStateModel()))
		require.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull(), "the resource is removed from state")
	})

	t.Run("any other error is returned and the state kept", func(t *testing.T) {
		for _, err := range []error{dashboardWidgetTestError(http.StatusInternalServerError, "boom"), dashboardWidgetTestError(http.StatusUnauthorized, "denied"), errors.New("network down")} {
			r, m := dashboardWidgetTestResource(t)
			m.EXPECT().GetWidget(gomock.Any(), gomock.Any()).Return(nil, err)
			resp, _ := dashboardWidgetTestRead(t, r, dashboardWidgetTestState(t, dashboardWidgetTestStateModel()))
			assert.True(t, resp.Diagnostics.HasError(), "%v is not 'gone'", err)
			assert.False(t, resp.State.Raw.IsNull())
		}
	})
}

func dashboardWidgetTestUpdate(t *testing.T, r *DashboardWidgetResource, plan dashboardWidgetModel) (*resource.UpdateResponse, dashboardWidgetModel) {
	t.Helper()
	state := dashboardWidgetTestState(t, dashboardWidgetTestStateModel())
	resp := &resource.UpdateResponse{State: state}
	r.Update(context.Background(), resource.UpdateRequest{Plan: dashboardWidgetTestPlan(t, plan), State: state}, resp)
	var got dashboardWidgetModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func dashboardWidgetTestUpdatePlan() dashboardWidgetModel {
	plan := dashboardWidgetTestStateModel()
	plan.Name = types.StringValue("renamed")
	plan.PositionRow = types.Int64Value(6)
	plan.ETag = types.StringUnknown()
	plan.DashboardETag = types.StringUnknown()
	return plan
}

func dashboardWidgetTestUpdated() *azdodashboard.Widget {
	w := dashboardWidgetTestStored()
	w.Name = converter.String("renamed")
	w.Position.Row = converter.Int(6)
	w.ETag = converter.String("6")
	w.Dashboard = &azdodashboard.Dashboard{ETag: converter.String("10")}
	return w
}

func TestUnitDashboardWidgetResource_Update_SendsTheCurrentVersionTokensAndWaitsForTheRead(t *testing.T) {
	r, m := dashboardWidgetTestResource(t)

	m.EXPECT().GetWidget(gomock.Any(), gomock.Any()).Return(dashboardWidgetTestStored(), nil) // the tokens
	m.EXPECT().ReplaceWidget(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args azdodashboard.ReplaceWidgetArgs) (*azdodashboard.Widget, error) {
		assert.Equal(t, dashboardWidgetTestID, args.WidgetId.String())
		assert.Equal(t, "renamed", *args.Widget.Name)
		assert.Equal(t, 6, *args.Widget.Position.Row)
		assert.Equal(t, 1, *args.Widget.Position.Column, "the replace carries every value, not only the change")
		assert.Equal(t, dashboardWidgetTestID, args.Widget.Id.String())
		assert.Equal(t, "5", *args.Widget.ETag)
		require.NotNil(t, args.Widget.Dashboard)
		assert.Equal(t, "9", *args.Widget.Dashboard.ETag)
		return &azdodashboard.Widget{Id: converter.UUID(dashboardWidgetTestID), Name: converter.String("renamed")}, nil
	})
	// The first read after the write still shows the old widget.
	gomock.InOrder(
		m.EXPECT().GetWidget(gomock.Any(), gomock.Any()).Return(dashboardWidgetTestStored(), nil),
		m.EXPECT().GetWidget(gomock.Any(), gomock.Any()).Return(dashboardWidgetTestUpdated(), nil),
	)

	resp, got := dashboardWidgetTestUpdate(t, r, dashboardWidgetTestUpdatePlan())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "renamed", got.Name.ValueString())
	assert.EqualValues(t, 6, got.PositionRow.ValueInt64())
	assert.Equal(t, "6", got.ETag.ValueString())
	assert.Equal(t, "10", got.DashboardETag.ValueString())
	assert.Equal(t, dashboardWidgetTestID, got.ID.ValueString())
}

func TestUnitDashboardWidgetResource_Update_RetriesAVersionConflict(t *testing.T) {
	r, m := dashboardWidgetTestResource(t)

	newer := dashboardWidgetTestStored()
	newer.ETag = converter.String("7")
	newer.Dashboard = &azdodashboard.Dashboard{ETag: converter.String("11")}
	gomock.InOrder(
		m.EXPECT().GetWidget(gomock.Any(), gomock.Any()).Return(dashboardWidgetTestStored(), nil),
		m.EXPECT().ReplaceWidget(gomock.Any(), gomock.Any()).Return(nil, dashboardWidgetTestError(http.StatusConflict, "Exception of type 'Microsoft.TeamFoundation.Dashboards.WebApi.WidgetETagConflictException' was thrown.")),
		// Another widget of the dashboard was written in between: the second attempt takes the new tokens.
		m.EXPECT().GetWidget(gomock.Any(), gomock.Any()).Return(newer, nil),
		m.EXPECT().ReplaceWidget(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args azdodashboard.ReplaceWidgetArgs) (*azdodashboard.Widget, error) {
			assert.Equal(t, "7", *args.Widget.ETag)
			assert.Equal(t, "11", *args.Widget.Dashboard.ETag)
			return &azdodashboard.Widget{}, nil
		}),
		m.EXPECT().GetWidget(gomock.Any(), gomock.Any()).Return(dashboardWidgetTestUpdated(), nil),
	)

	resp, got := dashboardWidgetTestUpdate(t, r, dashboardWidgetTestUpdatePlan())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "renamed", got.Name.ValueString())
}

func TestUnitDashboardWidgetResource_Update_OtherErrorsAreNotRetried(t *testing.T) {
	t.Run("replace fails", func(t *testing.T) {
		r, m := dashboardWidgetTestResource(t)
		m.EXPECT().GetWidget(gomock.Any(), gomock.Any()).Return(dashboardWidgetTestStored(), nil)
		m.EXPECT().ReplaceWidget(gomock.Any(), gomock.Any()).Return(nil, dashboardWidgetTestError(http.StatusBadRequest, "VS402508: size not supported"))
		resp, _ := dashboardWidgetTestUpdate(t, r, dashboardWidgetTestUpdatePlan())
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "VS402508")
	})

	t.Run("widget gone", func(t *testing.T) {
		r, m := dashboardWidgetTestResource(t)
		m.EXPECT().GetWidget(gomock.Any(), gomock.Any()).Return(nil, dashboardWidgetTestError(http.StatusNotFound, "VS402411: Widget does not exist"))
		resp, _ := dashboardWidgetTestUpdate(t, r, dashboardWidgetTestUpdatePlan())
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestUnitDashboardWidgetResource_Delete(t *testing.T) {
	del := func(t *testing.T, err error) *resource.DeleteResponse {
		t.Helper()
		r, m := dashboardWidgetTestResource(t)
		m.EXPECT().DeleteWidget(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args azdodashboard.DeleteWidgetArgs) (*azdodashboard.Dashboard, error) {
			assert.Equal(t, dashboardWidgetTestID, args.WidgetId.String())
			assert.Equal(t, dashboardWidgetTestDashboard, args.DashboardId.String())
			assert.Equal(t, dashboardWidgetTestProject, *args.Project)
			return nil, err
		})
		state := dashboardWidgetTestState(t, dashboardWidgetTestStateModel())
		resp := &resource.DeleteResponse{State: state}
		r.Delete(context.Background(), resource.DeleteRequest{State: state}, resp)
		return resp
	}

	assert.False(t, del(t, nil).Diagnostics.HasError())
	assert.False(t, del(t, dashboardWidgetTestError(http.StatusNotFound, "VS402411: Widget does not exist")).Diagnostics.HasError(), "already gone is a success")
	assert.True(t, del(t, dashboardWidgetTestError(http.StatusInternalServerError, "boom")).Diagnostics.HasError())
}

func TestUnitDashboardWidgetResource_ImportState(t *testing.T) {
	importWith := func(id string) (*resource.ImportStateResponse, dashboardWidgetModel) {
		r, _ := dashboardWidgetTestResource(t)
		s := dashboardWidgetTestSchema(t)
		resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: dashboardWidgetTestNullRaw(s)}}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
		var got dashboardWidgetModel
		if !resp.Diagnostics.HasError() {
			require.False(t, resp.State.Get(context.Background(), &got).HasError())
		}
		return resp, got
	}

	resp, got := importWith(dashboardWidgetTestProject + "/" + dashboardWidgetTestDashboard + "/" + dashboardWidgetTestID)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, dashboardWidgetTestProject, got.ProjectID.ValueString())
	assert.True(t, got.TeamID.IsNull())
	assert.Equal(t, dashboardWidgetTestDashboard, got.DashboardID.ValueString())
	assert.Equal(t, dashboardWidgetTestID, got.ID.ValueString())

	resp, got = importWith(dashboardWidgetTestProject + "/" + dashboardWidgetTestTeam + "/" + dashboardWidgetTestDashboard + "/" + dashboardWidgetTestID)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, dashboardWidgetTestTeam, got.TeamID.ValueString())
	assert.Equal(t, dashboardWidgetTestDashboard, got.DashboardID.ValueString())
	assert.Equal(t, dashboardWidgetTestID, got.ID.ValueString())

	for _, bad := range []string{
		"",
		dashboardWidgetTestProject,
		dashboardWidgetTestProject + "/" + dashboardWidgetTestDashboard,
		dashboardWidgetTestProject + "/a/b/c/d",
		dashboardWidgetTestProject + "//" + dashboardWidgetTestID,
		dashboardWidgetTestProject + "/not-a-uuid/" + dashboardWidgetTestID,
		dashboardWidgetTestProject + "/" + dashboardWidgetTestDashboard + "/not-a-uuid",
	} {
		resp, _ = importWith(bad)
		assert.True(t, resp.Diagnostics.HasError(), "import id %q is rejected", bad)
	}
	_, err := uuid.Parse(dashboardWidgetTestID)
	require.NoError(t, err)
}

// dashboardWidgetTestError builds the error the SDK returns for an HTTP failure.
func dashboardWidgetTestError(status int, message string) error {
	return azuredevops.WrappedError{StatusCode: &status, Message: &message}
}
