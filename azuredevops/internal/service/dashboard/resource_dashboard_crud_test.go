//go:build all || dashboard

package dashboard

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var (
	dashboardCRUDTestProject   = uuid.MustParse("6ddb680c-093d-4953-9561-2266eb7af800")
	dashboardCRUDTestTeam      = uuid.MustParse("ce2a6dc5-7ad5-4348-a5c5-0b00956ac789")
	dashboardCRUDTestDashboard = uuid.MustParse("0006e62f-18bd-4c04-a429-fa62a90b6bf1")
)

func dashboardCRUDTestError(status int, message string) error {
	return azuredevops.WrappedError{StatusCode: &status, Message: &message}
}

func dashboardCRUDTestResource(t *testing.T) (*DashboardResource, *azdosdkmocks.MockDashboardClient) {
	t.Helper()
	mock := azdosdkmocks.NewMockDashboardClient(gomock.NewController(t))
	return &DashboardResource{client: &client.AggregatedClient{DashboardClient: mock, Ctx: context.Background()}}, mock
}

func dashboardCRUDTestSchema(t *testing.T) tfsdk.State {
	t.Helper()
	resp := &resource.SchemaResponse{}
	(&DashboardResource{}).Schema(context.Background(), resource.SchemaRequest{}, resp)
	require.False(t, resp.Diagnostics.HasError())
	return tfsdk.State{Schema: resp.Schema, Raw: tftypes.NewValue(resp.Schema.Type().TerraformType(context.Background()), nil)}
}

// dashboardCRUDTestModel is a fully known model, as a state holds it.
func dashboardCRUDTestModel() dashboardModel {
	return dashboardModel{
		ID:                     types.StringValue(dashboardCRUDTestDashboard.String()),
		Name:                   types.StringValue("Overview"),
		ProjectID:              types.StringValue(dashboardCRUDTestProject.String()),
		TeamID:                 types.StringNull(),
		Description:            types.StringValue("kept"),
		RefreshInterval:        types.Int64Value(5),
		Position:               types.Int64Value(2),
		OwnerID:                types.StringValue(dashboardCRUDTestTeam.String()),
		DashboardScope:         types.StringValue("project"),
		ETag:                   types.StringValue("1"),
		ModifiedBy:             types.StringNull(),
		ModifiedDate:           types.StringNull(),
		WidgetIDs:              types.ListValueMust(types.StringType, []attr.Value{}),
		GlobalParametersConfig: types.StringNull(),
	}
}

// dashboardCRUDTestPlan is a create plan: the computed attributes are unknown.
func dashboardCRUDTestPlan() dashboardModel {
	return dashboardModel{
		ID:                     types.StringUnknown(),
		Name:                   types.StringValue("Overview"),
		ProjectID:              types.StringValue(dashboardCRUDTestProject.String()),
		TeamID:                 types.StringNull(),
		Description:            types.StringUnknown(),
		RefreshInterval:        types.Int64Unknown(),
		Position:               types.Int64Unknown(),
		OwnerID:                types.StringUnknown(),
		DashboardScope:         types.StringUnknown(),
		ETag:                   types.StringUnknown(),
		ModifiedBy:             types.StringUnknown(),
		ModifiedDate:           types.StringUnknown(),
		WidgetIDs:              types.ListUnknown(types.StringType),
		GlobalParametersConfig: types.StringUnknown(),
	}
}

func dashboardCRUDTestState(t *testing.T, m dashboardModel) tfsdk.State {
	t.Helper()
	state := dashboardCRUDTestSchema(t)
	require.False(t, state.Set(context.Background(), &m).HasError())
	return state
}

func dashboardCRUDTestPlanFor(t *testing.T, m dashboardModel) tfsdk.Plan {
	t.Helper()
	s := dashboardCRUDTestState(t, m)
	return tfsdk.Plan{Schema: s.Schema, Raw: s.Raw}
}

// dashboardCRUDTestCreatedAPI is what the service reads back for a create
// planned without a description.
func dashboardCRUDTestCreatedAPI() *azdodashboard.Dashboard {
	d := dashboardCRUDTestAPI()
	d.Description = nil
	return d
}

func dashboardCRUDTestAPI() *azdodashboard.Dashboard {
	scope := azdodashboard.DashboardScope("project")
	etag := "3"
	return &azdodashboard.Dashboard{
		Id:              &dashboardCRUDTestDashboard,
		Name:            converter.String("Overview"),
		Description:     converter.String("kept"),
		RefreshInterval: converter.Int(5),
		Position:        converter.Int(2),
		OwnerId:         &dashboardCRUDTestTeam,
		DashboardScope:  &scope,
		ETag:            &etag,
	}
}

// dashboardCRUDTestConverge shortens the wait for the service to show a write.
func dashboardCRUDTestConverge(t *testing.T) {
	t.Helper()
	previous := dashboardDefaultConverge
	dashboardDefaultConverge = dashboardConvergeConfig{timeout: time.Second, interval: time.Millisecond}
	t.Cleanup(func() { dashboardDefaultConverge = previous })
}

func TestDashboardCreate_BuildsStateFromTheRead(t *testing.T) {
	dashboardCRUDTestConverge(t)
	r, mock := dashboardCRUDTestResource(t)
	var sent azdodashboard.CreateDashboardArgs
	created := dashboardCRUDTestAPI()
	created.DashboardScope = nil // the create response omits the scope
	created.ETag = nil
	mock.EXPECT().GetDashboard(gomock.Any(), gomock.Any()).Return(dashboardCRUDTestCreatedAPI(), nil)
	mock.EXPECT().CreateDashboard(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a azdodashboard.CreateDashboardArgs) (*azdodashboard.Dashboard, error) {
		sent = a
		return created, nil
	})

	plan := dashboardCRUDTestPlan()
	plan.Position = types.Int64Value(2)
	resp := &resource.CreateResponse{State: dashboardCRUDTestSchema(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: dashboardCRUDTestPlanFor(t, plan)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent.Dashboard.Position)
	assert.Equal(t, 2, *sent.Dashboard.Position, "a configured position is sent")
	var got dashboardModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, dashboardCRUDTestDashboard.String(), got.ID.ValueString())
	assert.Equal(t, "project", got.DashboardScope.ValueString(), "the scope comes from the read, the create response omits it")
	assert.Equal(t, "3", got.ETag.ValueString())
	assert.Equal(t, int64(2), got.Position.ValueInt64())
	assert.True(t, got.ModifiedBy.IsNull(), "an attribute the service omits is a known null")
	assert.False(t, got.WidgetIDs.IsUnknown())
	assert.Empty(t, got.WidgetIDs.Elements())
}

func TestDashboardCreate_OmitsAnUnsetPosition(t *testing.T) {
	dashboardCRUDTestConverge(t)
	r, mock := dashboardCRUDTestResource(t)
	var sent azdodashboard.CreateDashboardArgs
	mock.EXPECT().GetDashboard(gomock.Any(), gomock.Any()).Return(dashboardCRUDTestCreatedAPI(), nil)
	mock.EXPECT().CreateDashboard(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a azdodashboard.CreateDashboardArgs) (*azdodashboard.Dashboard, error) {
		sent = a
		return dashboardCRUDTestAPI(), nil
	})
	resp := &resource.CreateResponse{State: dashboardCRUDTestSchema(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: dashboardCRUDTestPlanFor(t, dashboardCRUDTestPlan())}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Nil(t, sent.Dashboard.Position, "an unset position is left to the service")
}

func dashboardCRUDTestRenamePlan() (state, plan dashboardModel) {
	state = dashboardCRUDTestModel()
	plan = dashboardCRUDTestModel()
	plan.Name = types.StringValue("Renamed")
	plan.ETag = types.StringUnknown()
	plan.ModifiedBy = types.StringUnknown()
	plan.ModifiedDate = types.StringUnknown()
	plan.WidgetIDs = types.ListUnknown(types.StringType)
	plan.GlobalParametersConfig = types.StringUnknown()
	return state, plan
}

// TestDashboardUpdate_SendsNoWidgetsAndWaitsOutStaleReads covers the service
// answering the first reads after the write with "not found" and then with the
// old name, and the update body leaving the widget list out.
func TestDashboardUpdate_SendsNoWidgetsAndWaitsOutStaleReads(t *testing.T) {
	dashboardCRUDTestConverge(t)
	r, mock := dashboardCRUDTestResource(t)
	var sent azdodashboard.ReplaceDashboardArgs
	mock.EXPECT().ReplaceDashboard(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a azdodashboard.ReplaceDashboardArgs) (*azdodashboard.Dashboard, error) {
		sent = a
		return &azdodashboard.Dashboard{Id: &dashboardCRUDTestDashboard}, nil
	})
	renamed := dashboardCRUDTestAPI()
	renamed.Name = converter.String("Renamed")
	gomock.InOrder(
		mock.EXPECT().GetDashboard(gomock.Any(), gomock.Any()).Return(nil, dashboardCRUDTestError(http.StatusNotFound, "not yet")),
		mock.EXPECT().GetDashboard(gomock.Any(), gomock.Any()).Return(dashboardCRUDTestAPI(), nil), // the old name
		mock.EXPECT().GetDashboard(gomock.Any(), gomock.Any()).Return(renamed, nil),
	)

	state, plan := dashboardCRUDTestRenamePlan()
	resp := &resource.UpdateResponse{State: dashboardCRUDTestState(t, state)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: dashboardCRUDTestPlanFor(t, plan), State: dashboardCRUDTestState(t, state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent.Dashboard)
	assert.Nil(t, sent.Dashboard.Widgets, "the update must not send the widget list")
	assert.Equal(t, "Renamed", *sent.Dashboard.Name)
	assert.Equal(t, "kept", *sent.Dashboard.Description, "a description not in the configuration is kept, not blanked")
	require.NotNil(t, sent.Dashboard.Position)
	assert.Equal(t, 2, *sent.Dashboard.Position)
	assert.Equal(t, dashboardCRUDTestDashboard, *sent.DashboardId)
	require.NotNil(t, sent.Dashboard.OwnerId, "the service refuses an update without the owner")
	assert.Equal(t, dashboardCRUDTestTeam, *sent.Dashboard.OwnerId)

	var got dashboardModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "Renamed", got.Name.ValueString())
	assert.Equal(t, "project", got.DashboardScope.ValueString())
}

func TestDashboardUpdate_FailsWhenTheServiceNeverShowsTheWrite(t *testing.T) {
	dashboardCRUDTestConverge(t)
	r, mock := dashboardCRUDTestResource(t)
	mock.EXPECT().ReplaceDashboard(gomock.Any(), gomock.Any()).Return(&azdodashboard.Dashboard{}, nil)
	mock.EXPECT().GetDashboard(gomock.Any(), gomock.Any()).Return(dashboardCRUDTestAPI(), nil).AnyTimes() // always the old name

	state, plan := dashboardCRUDTestRenamePlan()
	resp := &resource.UpdateResponse{State: dashboardCRUDTestState(t, state)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: dashboardCRUDTestPlanFor(t, plan), State: dashboardCRUDTestState(t, state)}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not show the write")
}

func TestDashboardCreate_WaitsOutAReadThatFindsNothingYet(t *testing.T) {
	dashboardCRUDTestConverge(t)
	r, mock := dashboardCRUDTestResource(t)
	mock.EXPECT().CreateDashboard(gomock.Any(), gomock.Any()).Return(dashboardCRUDTestAPI(), nil)
	gomock.InOrder(
		mock.EXPECT().GetDashboard(gomock.Any(), gomock.Any()).Return(nil, dashboardCRUDTestError(http.StatusNotFound, "not yet")).Times(2),
		mock.EXPECT().GetDashboard(gomock.Any(), gomock.Any()).Return(dashboardCRUDTestCreatedAPI(), nil),
	)
	resp := &resource.CreateResponse{State: dashboardCRUDTestSchema(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: dashboardCRUDTestPlanFor(t, dashboardCRUDTestPlan())}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestDashboardCreate_ReturnsAReadError(t *testing.T) {
	dashboardCRUDTestConverge(t)
	r, mock := dashboardCRUDTestResource(t)
	mock.EXPECT().CreateDashboard(gomock.Any(), gomock.Any()).Return(dashboardCRUDTestAPI(), nil)
	mock.EXPECT().GetDashboard(gomock.Any(), gomock.Any()).Return(nil, dashboardCRUDTestError(http.StatusForbidden, "denied"))
	resp := &resource.CreateResponse{State: dashboardCRUDTestSchema(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: dashboardCRUDTestPlanFor(t, dashboardCRUDTestPlan())}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestDashboardUpdate_ReturnsTheServiceError(t *testing.T) {
	t.Parallel()
	r, mock := dashboardCRUDTestResource(t)
	mock.EXPECT().ReplaceDashboard(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	state := dashboardCRUDTestModel()
	resp := &resource.UpdateResponse{State: dashboardCRUDTestState(t, state)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: dashboardCRUDTestPlanFor(t, state), State: dashboardCRUDTestState(t, state)}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestDashboardRead_RemovesAResourceTheServiceReportsGone(t *testing.T) {
	t.Parallel()
	r, mock := dashboardCRUDTestResource(t)
	mock.EXPECT().GetDashboard(gomock.Any(), gomock.Any()).Return(nil, dashboardCRUDTestError(http.StatusNotFound, "gone"))
	state := dashboardCRUDTestState(t, dashboardCRUDTestModel())
	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a 404 means deleted outside Terraform")
}

func TestDashboardRead_KeepsTheResourceOnOtherErrors(t *testing.T) {
	t.Parallel()
	for name, err := range map[string]error{
		"transport": errors.New("connection reset"),
		"server":    dashboardCRUDTestError(http.StatusInternalServerError, "boom"),
		"auth":      dashboardCRUDTestError(http.StatusUnauthorized, "no"),
	} {
		t.Run(name, func(t *testing.T) {
			r, mock := dashboardCRUDTestResource(t)
			mock.EXPECT().GetDashboard(gomock.Any(), gomock.Any()).Return(nil, err)
			state := dashboardCRUDTestState(t, dashboardCRUDTestModel())
			resp := &resource.ReadResponse{State: state}
			r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
			assert.True(t, resp.Diagnostics.HasError(), "the error must surface")
			assert.False(t, resp.State.Raw.IsNull(), "the resource must stay in state, or the next apply duplicates it")
		})
	}
}

func TestDashboardRead_PopulatesTheComputedAttributes(t *testing.T) {
	t.Parallel()
	r, mock := dashboardCRUDTestResource(t)
	api := dashboardCRUDTestAPI()
	api.ModifiedBy = &dashboardCRUDTestTeam
	api.GlobalParametersConfig = map[string]interface{}{"timeSpan": "last7days"}
	widgetA, widgetB := uuid.New(), uuid.New()
	api.Widgets = &[]azdodashboard.Widget{{Id: &widgetA}, {Id: &widgetB}}
	mock.EXPECT().GetDashboard(gomock.Any(), gomock.Any()).Return(api, nil)

	state := dashboardCRUDTestState(t, dashboardCRUDTestModel())
	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got dashboardModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, dashboardCRUDTestTeam.String(), got.ModifiedBy.ValueString())
	assert.Equal(t, `{"timeSpan":"last7days"}`, got.GlobalParametersConfig.ValueString())
	var ids []string
	for _, e := range got.WidgetIDs.Elements() {
		ids = append(ids, e.(types.String).ValueString())
	}
	assert.Equal(t, []string{widgetA.String(), widgetB.String()}, ids)
}

func TestDashboardRead_ZeroModifiedDateIsNull(t *testing.T) {
	t.Parallel()
	m := dashboardCRUDTestModel()
	api := dashboardCRUDTestAPI()
	api.ModifiedDate = &azuredevops.Time{}
	require.NoError(t, dashboardApplyResponse(&m, api))
	assert.True(t, m.ModifiedDate.IsNull())

	when := time.Date(2026, 12, 4, 13, 20, 50, 0, time.UTC)
	api.ModifiedDate = &azuredevops.Time{Time: when}
	require.NoError(t, dashboardApplyResponse(&m, api))
	assert.Equal(t, "2026-12-04T13:20:50Z", m.ModifiedDate.ValueString())
}

func TestDashboardDelete_Outcomes(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		err      error
		wantErr  bool
		wantWarn bool
	}{
		"deleted":          {err: nil},
		"already gone":     {err: dashboardCRUDTestError(http.StatusNotFound, "gone")},
		"last team":        {err: dashboardCRUDTestError(http.StatusBadRequest, "VS402433: You can't delete the last dashboard"), wantWarn: true},
		"other error":      {err: dashboardCRUDTestError(http.StatusInternalServerError, "boom"), wantErr: true},
		"transport error ": {err: errors.New("connection reset"), wantErr: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			r, mock := dashboardCRUDTestResource(t)
			mock.EXPECT().DeleteDashboard(gomock.Any(), gomock.Any()).Return(tc.err)
			state := dashboardCRUDTestState(t, dashboardCRUDTestModel())
			resp := &resource.DeleteResponse{State: state}
			r.Delete(context.Background(), resource.DeleteRequest{State: state}, resp)
			assert.Equal(t, tc.wantErr, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, tc.wantWarn, resp.Diagnostics.WarningsCount() > 0)
		})
	}
}

func TestDashboardSchema_NewAttributes(t *testing.T) {
	t.Parallel()
	attrs := dashboardCRUDTestSchema(t).Schema.GetAttributes()
	for _, name := range []string{"dashboard_scope", "etag", "modified_by", "modified_date", "widget_ids", "global_parameters_config"} {
		a, ok := attrs[name]
		require.True(t, ok, "attribute %q", name)
		assert.True(t, a.IsComputed(), name)
		assert.False(t, a.IsOptional(), name)
	}
	position, ok := attrs["position"]
	require.True(t, ok)
	assert.True(t, position.IsOptional())
	assert.True(t, position.IsComputed())
}

// TestDashboardSchema_DescriptionKeepsItsStateValue: an update that does not
// touch the description must not plan it unknown, or Update writes "".
func TestDashboardSchema_DescriptionKeepsItsStateValue(t *testing.T) {
	t.Parallel()
	desc, ok := dashboardCRUDTestSchema(t).Schema.GetAttributes()["description"].(rschema.StringAttribute)
	require.True(t, ok)
	plan := types.StringUnknown()
	for _, m := range desc.PlanModifiers {
		resp := &planmodifier.StringResponse{PlanValue: plan}
		m.PlanModifyString(context.Background(), planmodifier.StringRequest{PlanValue: plan, StateValue: types.StringValue("kept")}, resp)
		plan = resp.PlanValue
	}
	assert.Equal(t, "kept", plan.ValueString())
}

// TestDashboardSchema_RefreshIntervalAcceptsWhatTheServiceAccepts: the
// service takes any integer (0 and 5 are what the portal offers), so the
// attribute carries no value restriction.
func TestDashboardSchema_RefreshIntervalAcceptsWhatTheServiceAccepts(t *testing.T) {
	t.Parallel()
	ri, ok := dashboardCRUDTestSchema(t).Schema.GetAttributes()["refresh_interval"].(rschema.Int64Attribute)
	require.True(t, ok)
	assert.Empty(t, ri.Validators)
}

func dashboardCRUDTestValidate(t *testing.T, vs []validator.String, value string) bool {
	t.Helper()
	for _, v := range vs {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
		if resp.Diagnostics.HasError() {
			return false
		}
	}
	return true
}

func TestDashboardValidators_Name(t *testing.T) {
	t.Parallel()
	vs := dashboardNameValidators()
	assert.True(t, dashboardCRUDTestValidate(t, vs, "Team overview"))
	assert.False(t, dashboardCRUDTestValidate(t, vs, ""))
	assert.False(t, dashboardCRUDTestValidate(t, vs, "   "))
	// The service rejects a name of more than 32 characters (VS402422).
	assert.True(t, dashboardCRUDTestValidate(t, vs, strings.Repeat("a", 32)))
	assert.False(t, dashboardCRUDTestValidate(t, vs, strings.Repeat("a", 33)))
	assert.True(t, dashboardCRUDTestValidate(t, vs, strings.Repeat("é", 32)), "the limit counts characters, not bytes")
}

func TestDashboardValidators_IDs(t *testing.T) {
	t.Parallel()
	vs := dashboardIDValidators()
	assert.True(t, dashboardCRUDTestValidate(t, vs, dashboardCRUDTestProject.String()))
	assert.False(t, dashboardCRUDTestValidate(t, vs, "Fabrikam"))
	assert.False(t, dashboardCRUDTestValidate(t, vs, ""))
	assert.False(t, dashboardCRUDTestValidate(t, vs, dashboardCRUDTestProject.String()+"/extra"))
}

func TestDashboardValidators_TeamIDAlsoTakesEmpty(t *testing.T) {
	t.Parallel()
	vs := dashboardTeamIDValidators()
	assert.True(t, dashboardCRUDTestValidate(t, vs, ""))
	assert.True(t, dashboardCRUDTestValidate(t, vs, dashboardCRUDTestTeam.String()))
	assert.False(t, dashboardCRUDTestValidate(t, vs, "Contoso Web"))
	assert.False(t, dashboardCRUDTestValidate(t, vs, dashboardCRUDTestTeam.String()+"x"))
}

func TestDashboardDataSource_ReadsADashboard(t *testing.T) {
	t.Parallel()
	mock := azdosdkmocks.NewMockDashboardClient(gomock.NewController(t))
	d := &dashboardDataSource{client: &client.AggregatedClient{DashboardClient: mock, Ctx: context.Background()}}
	api := dashboardCRUDTestAPI()
	api.GroupId = &dashboardCRUDTestTeam
	var args azdodashboard.GetDashboardArgs
	mock.EXPECT().GetDashboard(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a azdodashboard.GetDashboardArgs) (*azdodashboard.Dashboard, error) {
		args = a
		return api, nil
	})

	schemaResp := &datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())
	config := dashboardDataSourceModel{
		ID:                     types.StringNull(),
		DashboardID:            types.StringValue(dashboardCRUDTestDashboard.String()),
		ProjectID:              types.StringValue(dashboardCRUDTestProject.String()),
		TeamID:                 types.StringNull(),
		Name:                   types.StringNull(),
		Description:            types.StringNull(),
		RefreshInterval:        types.Int64Null(),
		Position:               types.Int64Null(),
		OwnerID:                types.StringNull(),
		DashboardScope:         types.StringNull(),
		ETag:                   types.StringNull(),
		ModifiedBy:             types.StringNull(),
		ModifiedDate:           types.StringNull(),
		WidgetIDs:              types.ListNull(types.StringType),
		GlobalParametersConfig: types.StringNull(),
	}
	rawConfig := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, rawConfig.Set(context.Background(), &config).HasError())

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: rawConfig.Raw}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Nil(t, args.Team, "no team given: project scope")
	var got dashboardDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, dashboardCRUDTestDashboard.String(), got.ID.ValueString())
	assert.Equal(t, "Overview", got.Name.ValueString())
	assert.Equal(t, int64(2), got.Position.ValueInt64())
	assert.Equal(t, "project", got.DashboardScope.ValueString())
	assert.Equal(t, dashboardCRUDTestTeam.String(), got.TeamID.ValueString())
}

func TestDashboardDataSource_NotFoundIsAnError(t *testing.T) {
	t.Parallel()
	mock := azdosdkmocks.NewMockDashboardClient(gomock.NewController(t))
	d := &dashboardDataSource{client: &client.AggregatedClient{DashboardClient: mock, Ctx: context.Background()}}
	mock.EXPECT().GetDashboard(gomock.Any(), gomock.Any()).Return(nil, dashboardCRUDTestError(http.StatusNotFound, "gone"))

	schemaResp := &datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, schemaResp)
	cfg := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, cfg.Set(context.Background(), &dashboardDataSourceModel{
		DashboardID:     types.StringValue(dashboardCRUDTestDashboard.String()),
		ProjectID:       types.StringValue(dashboardCRUDTestProject.String()),
		TeamID:          types.StringNull(),
		ID:              types.StringNull(),
		Name:            types.StringNull(),
		Description:     types.StringNull(),
		RefreshInterval: types.Int64Null(),
		Position:        types.Int64Null(),
		OwnerID:         types.StringNull(), DashboardScope: types.StringNull(), ETag: types.StringNull(),
		ModifiedBy: types.StringNull(), ModifiedDate: types.StringNull(),
		WidgetIDs: types.ListNull(types.StringType), GlobalParametersConfig: types.StringNull(),
	}).HasError())
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: cfg.Raw}}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}
