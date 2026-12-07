//go:build all || reporting

package reporting

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/reportingchart"
	"github.com/stretchr/testify/require"
)

func init() {
	chartSettleTimeout = 15 * time.Second
}

// chartFake is an in-memory chart service. After a write, the next staleReads
// reads answer with the state before the write (nothing, for a create).
type chartFake struct {
	mu         sync.Mutex
	charts     map[uuid.UUID]*reportingchart.ChartConfiguration
	previous   map[uuid.UUID]*reportingchart.ChartConfiguration
	staleReads int
	staleLeft  int
	created    []*reportingchart.ChartConfiguration
	updated    []*reportingchart.ChartConfiguration
	deleted    []uuid.UUID
	writeErr   error
	getErr     error
}

func newChartFake() *chartFake {
	return &chartFake{charts: map[uuid.UUID]*reportingchart.ChartConfiguration{}, previous: map[uuid.UUID]*reportingchart.ChartConfiguration{}}
}

func chartHTTPError(code int) error { return azuredevops.WrappedError{StatusCode: &code} }

// chartServedForm is the chart as the service stores it: unset strings come back "".
func chartServedForm(in *reportingchart.ChartConfiguration, transformID string) *reportingchart.ChartConfiguration {
	out := *in
	t := *in.TransformOptions
	empty := ""
	for _, p := range []**string{&t.GroupBy, &t.Series, &t.HistoryRange} {
		if *p == nil {
			*p = &empty
		}
	}
	m := *t.Measure
	if m.PropertyName == nil {
		m.PropertyName = &empty
	}
	t.Measure = &m
	t.TransformID = &transformID
	out.TransformOptions = &t
	return &out
}

func (f *chartFake) CreateChartConfiguration(_ context.Context, args reportingchart.WriteArgs) (*reportingchart.ChartConfiguration, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.writeErr != nil {
		return nil, f.writeErr
	}
	f.created = append(f.created, args.Chart)
	id := uuid.New()
	stored := chartServedForm(args.Chart, "transform-1")
	stored.ID = &id
	f.previous[id] = nil
	f.charts[id] = stored
	f.staleLeft = f.staleReads
	return stored, nil
}

func (f *chartFake) UpdateChartConfiguration(_ context.Context, args reportingchart.WriteArgs) (*reportingchart.ChartConfiguration, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.writeErr != nil {
		return nil, f.writeErr
	}
	f.updated = append(f.updated, args.Chart)
	f.previous[*args.Chart.ID] = f.charts[*args.Chart.ID]
	stored := chartServedForm(args.Chart, "transform-1")
	f.charts[*args.Chart.ID] = stored
	f.staleLeft = f.staleReads
	return stored, nil
}

func (f *chartFake) GetChartConfiguration(_ context.Context, args reportingchart.GetArgs) (*reportingchart.ChartConfiguration, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.getErr != nil {
		return nil, f.getErr
	}
	chart := f.charts[*args.ID]
	if f.staleLeft > 0 {
		f.staleLeft--
		chart = f.previous[*args.ID]
	}
	if chart == nil {
		return nil, chartHTTPError(http.StatusNotFound)
	}
	return chart, nil
}

func (f *chartFake) DeleteChartConfiguration(_ context.Context, args reportingchart.GetArgs) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleted = append(f.deleted, *args.ID)
	f.previous[*args.ID] = f.charts[*args.ID]
	delete(f.charts, *args.ID)
	f.staleLeft = f.staleReads
	return nil
}

func chartResourceFor(t *testing.T, f *chartFake) (*ChartConfigurationResource, resource.SchemaResponse) {
	t.Helper()
	r := NewChartConfigurationResource().(*ChartConfigurationResource)
	var cfg resource.ConfigureResponse
	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: &client.AggregatedClient{ReportingChartClient: f}}, &cfg)
	require.False(t, cfg.Diagnostics.HasError(), "%v", cfg.Diagnostics)
	var sr resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &sr)
	require.False(t, sr.Diagnostics.HasError(), "%v", sr.Diagnostics)
	return r, sr
}

func chartPlan() chartConfigurationModel {
	return chartConfigurationModel{
		ID: types.StringUnknown(), ProjectID: types.StringValue("Contoso"), Scope: types.StringValue("WorkItemTracking.Queries"),
		GroupKey: types.StringValue("query-1"), Title: types.StringValue("By state"), ChartType: types.StringValue("pieChart"),
		TransformOptions: &chartTransformOptions{
			Filter: types.StringValue("query-1"), GroupBy: types.StringValue("System.State"), Series: types.StringNull(), HistoryRange: types.StringNull(),
			OrderBy: &chartOrderBy{Direction: types.StringValue("ascending"), PropertyName: types.StringValue("System.State")},
			Measure: &chartMeasure{Aggregation: types.StringValue("count"), PropertyName: types.StringNull()},
		},
	}
}

func chartEmptyState(sr resource.SchemaResponse) tfsdk.State {
	return tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}
}

func chartPlanOf(t *testing.T, sr resource.SchemaResponse, m chartConfigurationModel) tfsdk.Plan {
	t.Helper()
	pl := tfsdk.Plan{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, pl.Set(context.Background(), &m).HasError())
	return pl
}

func chartStateModel(t *testing.T, st tfsdk.State) chartConfigurationModel {
	t.Helper()
	var m chartConfigurationModel
	require.False(t, st.Get(context.Background(), &m).HasError())
	return m
}

func chartCreate(t *testing.T, f *chartFake, m chartConfigurationModel) (*resource.CreateResponse, resource.SchemaResponse) {
	t.Helper()
	r, sr := chartResourceFor(t, f)
	resp := &resource.CreateResponse{State: chartEmptyState(sr)}
	r.Create(context.Background(), resource.CreateRequest{Plan: chartPlanOf(t, sr, m)}, resp)
	return resp, sr
}

func TestChartConfiguration_CreateSendsTheTransformAndBuildsStateFromTheStoredChart(t *testing.T) {
	f := newChartFake()
	resp, _ := chartCreate(t, f, chartPlan())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	sent := f.created[0]
	require.Nil(t, sent.ID, "the service assigns the ID")
	require.Equal(t, "query-1", *sent.TransformOptions.Filter)
	require.Equal(t, "System.State", *sent.TransformOptions.GroupBy)
	require.Nil(t, sent.TransformOptions.Series, "an unset option is not sent")
	require.Equal(t, "ascending", *sent.TransformOptions.OrderBy.Direction)

	got := chartStateModel(t, resp.State)
	require.NotEmpty(t, got.ID.ValueString())
	require.Equal(t, "By state", got.Title.ValueString())
	require.True(t, got.TransformOptions.Series.IsNull(), "the service's empty string is not a configured value")
	require.True(t, got.TransformOptions.Measure.PropertyName.IsNull())
	require.Equal(t, "count", got.TransformOptions.Measure.Aggregation.ValueString())
}

func TestChartConfiguration_CreateSurvivesStaleReads(t *testing.T) {
	f := newChartFake()
	f.staleReads = 3
	resp, _ := chartCreate(t, f, chartPlan())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.NotEmpty(t, chartStateModel(t, resp.State).ID.ValueString())
}

func TestChartConfiguration_CreateReportsAWriteError(t *testing.T) {
	f := newChartFake()
	f.writeErr = chartHTTPError(400)
	resp, _ := chartCreate(t, f, chartPlan())
	require.True(t, resp.Diagnostics.HasError())
	require.Equal(t, "Error creating chart configuration", resp.Diagnostics.Errors()[0].Summary())
}

func TestChartConfiguration_UpdateCarriesTheStoredTransformID(t *testing.T) {
	f := newChartFake()
	created, sr := chartCreate(t, f, chartPlan())
	prior := chartStateModel(t, created.State)
	plan := prior
	plan.Title = types.StringValue("Renamed")
	plan.ChartType = types.StringValue("barChart")
	f.staleReads = 2

	r, _ := chartResourceFor(t, f)
	resp := &resource.UpdateResponse{State: created.State}
	r.Update(context.Background(), resource.UpdateRequest{Plan: chartPlanOf(t, sr, plan), State: created.State}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	sent := f.updated[0]
	require.Equal(t, prior.ID.ValueString(), sent.ID.String())
	require.Equal(t, "transform-1", *sent.TransformOptions.TransformID, "the service refuses an update without the stored transform id")
	got := chartStateModel(t, resp.State)
	require.Equal(t, "Renamed", got.Title.ValueString())
	require.Equal(t, "barChart", got.ChartType.ValueString())
}

func TestChartConfiguration_UpdateOfAVanishedChartIsAnError(t *testing.T) {
	f := newChartFake()
	created, sr := chartCreate(t, f, chartPlan())
	prior := chartStateModel(t, created.State)
	delete(f.charts, uuid.MustParse(prior.ID.ValueString()))

	r, _ := chartResourceFor(t, f)
	resp := &resource.UpdateResponse{State: created.State}
	r.Update(context.Background(), resource.UpdateRequest{Plan: chartPlanOf(t, sr, prior), State: created.State}, resp)
	require.True(t, resp.Diagnostics.HasError())
	require.Empty(t, f.updated)
}

func TestChartConfiguration_ReadRemovesAChartTheServiceNoLongerHas(t *testing.T) {
	f := newChartFake()
	created, _ := chartCreate(t, f, chartPlan())
	delete(f.charts, uuid.MustParse(chartStateModel(t, created.State).ID.ValueString()))

	r, _ := chartResourceFor(t, f)
	resp := &resource.ReadResponse{State: created.State}
	r.Read(context.Background(), resource.ReadRequest{State: created.State}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.True(t, resp.State.Raw.IsNull())
}

func TestChartConfiguration_ReadReturnsOtherErrors(t *testing.T) {
	f := newChartFake()
	created, _ := chartCreate(t, f, chartPlan())
	f.getErr = chartHTTPError(500)

	r, _ := chartResourceFor(t, f)
	resp := &resource.ReadResponse{State: created.State}
	r.Read(context.Background(), resource.ReadRequest{State: created.State}, resp)
	require.True(t, resp.Diagnostics.HasError())
	require.False(t, resp.State.Raw.IsNull(), "an error is not a deletion")
}

func TestChartConfiguration_ReadKeepsTheConfiguredValues(t *testing.T) {
	f := newChartFake()
	created, _ := chartCreate(t, f, chartPlan())
	r, _ := chartResourceFor(t, f)
	resp := &resource.ReadResponse{State: created.State}
	r.Read(context.Background(), resource.ReadRequest{State: created.State}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, chartStateModel(t, created.State), chartStateModel(t, resp.State), "a read of an unchanged chart is no drift")
}

func TestChartConfiguration_DeleteWaitsUntilTheServiceStopsServingIt(t *testing.T) {
	f := newChartFake()
	created, _ := chartCreate(t, f, chartPlan())
	f.staleReads = 2

	r, _ := chartResourceFor(t, f)
	resp := &resource.DeleteResponse{State: created.State}
	r.Delete(context.Background(), resource.DeleteRequest{State: created.State}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, f.deleted, 1)
	require.Zero(t, f.staleLeft, "delete polled until the stale reads were over")
}

func TestChartConfiguration_ImportStateParsesTheID(t *testing.T) {
	f := newChartFake()
	r, sr := chartResourceFor(t, f)
	id := uuid.NewString()
	resp := &resource.ImportStateResponse{State: chartEmptyState(sr)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "Contoso/" + id}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var gotID, gotProject types.String
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &gotID).HasError())
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("project_id"), &gotProject).HasError())
	require.Equal(t, id, gotID.ValueString())
	require.Equal(t, "Contoso", gotProject.ValueString())

	for _, bad := range []string{"", "nothing", "/" + id, "Contoso/not-a-uuid"} {
		resp := &resource.ImportStateResponse{State: chartEmptyState(sr)}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, resp)
		require.True(t, resp.Diagnostics.HasError(), "%q", bad)
	}
}

func TestChartConfiguration_SchemaRequiresTheTransformAndTheForceNewKeys(t *testing.T) {
	_, sr := chartResourceFor(t, newChartFake())
	for _, name := range []string{"project_id", "scope", "group_key", "title", "chart_type", "transform_options"} {
		require.True(t, sr.Schema.Attributes[name].IsRequired(), "%s is required", name)
	}
	require.True(t, sr.Schema.Attributes["id"].IsComputed())
}
