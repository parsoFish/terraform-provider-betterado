//go:build all || testplan

package testplan

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testresults"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// ── helpers ───────────────────────────────────────────────────────────────────

// testListNotFound is the 404 the service returns for a missing run or result.
func testListNotFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(404), Message: converter.String("not found")}
}

// testListStringSet builds a tftypes set-of-string config value.
func testListStringSet(values ...string) tftypes.Value {
	vals := make([]tftypes.Value, 0, len(values))
	for _, v := range values {
		vals = append(vals, tftypes.NewValue(tftypes.String, v))
	}
	return tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, vals)
}

// testListRead runs Read on a data source with the given config overrides (every
// other attribute null) and returns the response.
func testListRead(t *testing.T, ds datasource.DataSource, overrides map[string]tftypes.Value) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	sResp := &datasource.SchemaResponse{}
	ds.Schema(ctx, datasource.SchemaRequest{}, sResp)
	require.False(t, sResp.Diagnostics.HasError(), "schema: %v", sResp.Diagnostics)

	typ := sResp.Schema.Type().TerraformType(ctx)
	obj, ok := typ.(tftypes.Object)
	require.True(t, ok, "schema type must be an object")
	vals := make(map[string]tftypes.Value, len(obj.AttributeTypes))
	for name, at := range obj.AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	for k, v := range overrides {
		vals[k] = v
	}
	req := datasource.ReadRequest{Config: tfsdk.Config{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, vals)}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	ds.Read(ctx, req, resp)
	return resp
}

func testListStr(v string) tftypes.Value { return tftypes.NewValue(tftypes.String, v) }
func testListNum(v int64) tftypes.Value  { return tftypes.NewValue(tftypes.Number, v) }
func testListBool(v bool) tftypes.Value  { return tftypes.NewValue(tftypes.Bool, v) }

// testListTestClient returns a mock test client wired into an aggregated client.
func testListTestClient(t *testing.T) (*azdosdkmocks.MockTestClient, *client.AggregatedClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTestClient(ctrl)
	return mock, &client.AggregatedClient{TestClient: mock, Ctx: context.Background()}
}

// testListResultsClientStub implements only the log-store attachment listing of
// testresults.Client; any other method panics on the nil embedded interface.
type testListResultsClientStub struct {
	testresults.Client
	attachments *[]test.TestLogStoreAttachment
	err         error
	gotArgs     testresults.GetTestRunLogStoreAttachmentsArgs
}

func (s *testListResultsClientStub) GetTestRunLogStoreAttachments(_ context.Context, args testresults.GetTestRunLogStoreAttachmentsArgs) (*[]test.TestLogStoreAttachment, error) {
	s.gotArgs = args
	return s.attachments, s.err
}

func testListDate(s string) *azuredevops.Time {
	ts, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return &azuredevops.Time{Time: ts}
}

// ── metadata and schema ───────────────────────────────────────────────────────

func TestUnitTestListDataSources_MetadataAndSchema(t *testing.T) {
	cases := []struct {
		name     string
		ds       datasource.DataSource
		typeName string
		required []string
		computed []string
	}{
		{"runs", NewTestRunsDataSource(), "betterado_test_runs", []string{"project_id"}, []string{"id", "runs"}},
		{"results", NewTestResultsDataSource(), "betterado_test_results", []string{"project_id", "run_id"}, []string{"id", "results"}},
		{"run attachments", NewTestRunAttachmentsDataSource(), "betterado_test_run_attachments", []string{"project_id", "run_id"}, []string{"id", "attachments"}},
		{"result attachments", NewTestResultAttachmentsDataSource(), "betterado_test_result_attachments", []string{"project_id", "run_id", "result_id"}, []string{"id", "attachments"}},
		{"run log attachments", NewTestRunLogAttachmentsDataSource(), "betterado_test_run_log_attachments", []string{"project_id", "run_id"}, []string{"id", "attachments"}},
		{"sessions", NewTestSessionsDataSource(), "betterado_test_sessions", []string{"project_id"}, []string{"id", "sessions"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			meta := &datasource.MetadataResponse{}
			tc.ds.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "betterado"}, meta)
			assert.Equal(t, tc.typeName, meta.TypeName)

			sResp := &datasource.SchemaResponse{}
			tc.ds.Schema(ctx, datasource.SchemaRequest{}, sResp)
			require.False(t, sResp.Diagnostics.HasError(), "%v", sResp.Diagnostics)
			require.Empty(t, sResp.Schema.ValidateImplementation(ctx))
			for _, attrName := range tc.required {
				assert.True(t, sResp.Schema.Attributes[attrName].IsRequired(), "%s must be required", attrName)
			}
			for _, attrName := range tc.computed {
				assert.True(t, sResp.Schema.Attributes[attrName].IsComputed(), "%s must be computed", attrName)
			}
		})
	}
}

func TestUnitTestListDataSources_ReadWithoutClientFails(t *testing.T) {
	for name, ds := range map[string]datasource.DataSource{
		"runs":                NewTestRunsDataSource(),
		"results":             NewTestResultsDataSource(),
		"run attachments":     NewTestRunAttachmentsDataSource(),
		"result attachments":  NewTestResultAttachmentsDataSource(),
		"run log attachments": NewTestRunLogAttachmentsDataSource(),
		"sessions":            NewTestSessionsDataSource(),
	} {
		t.Run(name, func(t *testing.T) {
			resp := testListRead(t, ds, map[string]tftypes.Value{"project_id": testListStr("p")})
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Provider not configured")
		})
	}
}

func TestUnitTestListDataSources_ConfigureRejectsWrongProviderData(t *testing.T) {
	ds := NewTestRunsDataSource().(*TestRunsDataSource)
	resp := &datasource.ConfigureResponse{}
	ds.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: "nope"}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Nil(t, ds.client)

	ok := &datasource.ConfigureResponse{}
	agg := &client.AggregatedClient{}
	ds.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: agg}, ok)
	require.False(t, ok.Diagnostics.HasError())
	assert.Same(t, agg, ds.client)
}

// ── betterado_test_runs ───────────────────────────────────────────────────────

func TestUnitTestRuns_ReadFlattensRunsAndPassesFilters(t *testing.T) {
	mock, agg := testListTestClient(t)
	project := "proj"
	run1, run2 := 7, 8
	automated := true
	state := "Completed"
	mock.EXPECT().GetTestRuns(gomock.Any(), test.GetTestRunsArgs{
		Project:   &project,
		BuildUri:  converter.String("vstfs:///Build/Build/42"),
		Owner:     converter.String("owner-1"),
		PlanId:    converter.Int(3),
		Automated: &automated,
		Skip:      converter.Int(0),
		Top:       converter.Int(testListPageSize),
	}).Return(&[]test.TestRun{
		{
			Id: &run1, Name: converter.String("Nightly"), State: &state, IsAutomated: &automated,
			TotalTests: converter.Int(10), PassedTests: converter.Int(8), UnanalyzedTests: converter.Int(1), IncompleteTests: converter.Int(1),
			Build:       &test.ShallowReference{Id: converter.String("42")},
			Plan:        &test.ShallowReference{Id: converter.String("3")},
			StartedDate: testListDate("2026-01-02T03:04:05Z"), CompletedDate: testListDate("2026-01-02T04:00:00Z"),
			Url: converter.String("https://x/runs/7"), WebAccessUrl: converter.String("https://x/web/7"),
		},
		{Id: &run2},
	}, nil)

	ds := NewTestRunsDataSource().(*TestRunsDataSource)
	ds.client = agg
	resp := testListRead(t, ds, map[string]tftypes.Value{
		"project_id": testListStr(project),
		"build_uri":  testListStr("vstfs:///Build/Build/42"),
		"owner":      testListStr("owner-1"),
		"plan_id":    testListStr("3"),
		"automated":  testListBool(true),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model testRunsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "proj", model.ID.ValueString())
	require.Len(t, model.Runs, 2)
	got := model.Runs[0]
	assert.Equal(t, "7", got.ID.ValueString())
	assert.Equal(t, "Nightly", got.Name.ValueString())
	assert.Equal(t, "Completed", got.State.ValueString())
	assert.True(t, got.IsAutomated.ValueBool())
	assert.Equal(t, int64(10), got.TotalTests.ValueInt64())
	assert.Equal(t, int64(8), got.PassedTests.ValueInt64())
	assert.Equal(t, int64(1), got.FailedTests.ValueInt64())
	assert.Equal(t, int64(1), got.IncompleteTests.ValueInt64())
	assert.Equal(t, "42", got.BuildID.ValueString())
	assert.Equal(t, "3", got.PlanID.ValueString())
	assert.Equal(t, "2026-01-02T03:04:05Z", got.StartedDate.ValueString())
	assert.Equal(t, "2026-01-02T04:00:00Z", got.CompletedDate.ValueString())
	assert.Equal(t, "https://x/runs/7", got.URL.ValueString())
	assert.Equal(t, "https://x/web/7", got.WebAccessURL.ValueString())
	// A sparse run flattens to empty values, never to nulls or a panic.
	sparse := model.Runs[1]
	assert.Equal(t, "8", sparse.ID.ValueString())
	assert.Equal(t, "", sparse.Name.ValueString())
	assert.False(t, sparse.IsAutomated.ValueBool())
	assert.Equal(t, "", sparse.BuildID.ValueString())
	assert.Equal(t, "", sparse.StartedDate.ValueString())
}

func TestUnitTestRuns_ReadWalksEveryPage(t *testing.T) {
	mock, agg := testListTestClient(t)
	project := "proj"
	page := func(from, n int) *[]test.TestRun {
		runs := make([]test.TestRun, 0, n)
		for i := from; i < from+n; i++ {
			id := i
			runs = append(runs, test.TestRun{Id: &id})
		}
		return &runs
	}
	mock.EXPECT().GetTestRuns(gomock.Any(), test.GetTestRunsArgs{Project: &project, Skip: converter.Int(0), Top: converter.Int(testListPageSize)}).Return(page(1, testListPageSize), nil)
	mock.EXPECT().GetTestRuns(gomock.Any(), test.GetTestRunsArgs{Project: &project, Skip: converter.Int(testListPageSize), Top: converter.Int(testListPageSize)}).Return(page(testListPageSize+1, 5), nil)

	ds := NewTestRunsDataSource().(*TestRunsDataSource)
	ds.client = agg
	resp := testListRead(t, ds, map[string]tftypes.Value{"project_id": testListStr(project)})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model testRunsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	require.Len(t, model.Runs, testListPageSize+5)
	assert.Equal(t, "1", model.Runs[0].ID.ValueString())
	assert.Equal(t, "105", model.Runs[testListPageSize+4].ID.ValueString())
}

func TestUnitTestRuns_ReadTopCapsTheListing(t *testing.T) {
	mock, agg := testListTestClient(t)
	project := "proj"
	id1, id2 := 1, 2
	mock.EXPECT().GetTestRuns(gomock.Any(), test.GetTestRunsArgs{Project: &project, Skip: converter.Int(0), Top: converter.Int(2)}).
		Return(&[]test.TestRun{{Id: &id1}, {Id: &id2}}, nil).Times(1)

	ds := NewTestRunsDataSource().(*TestRunsDataSource)
	ds.client = agg
	resp := testListRead(t, ds, map[string]tftypes.Value{"project_id": testListStr(project), "top": testListNum(2)})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model testRunsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Len(t, model.Runs, 2)
}

func TestUnitTestRuns_ReadEmptyListIsNotAnError(t *testing.T) {
	mock, agg := testListTestClient(t)
	mock.EXPECT().GetTestRuns(gomock.Any(), gomock.Any()).Return(&[]test.TestRun{}, nil)

	ds := NewTestRunsDataSource().(*TestRunsDataSource)
	ds.client = agg
	resp := testListRead(t, ds, map[string]tftypes.Value{"project_id": testListStr("proj")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model testRunsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Empty(t, model.Runs)
	assert.False(t, model.ID.IsNull())
}

func TestUnitTestRuns_ReadRejectsNonNumericPlanID(t *testing.T) {
	_, agg := testListTestClient(t)
	ds := NewTestRunsDataSource().(*TestRunsDataSource)
	ds.client = agg
	resp := testListRead(t, ds, map[string]tftypes.Value{"project_id": testListStr("proj"), "plan_id": testListStr("abc")})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "plan_id must be a numeric string")
}

func TestUnitTestRuns_ReadSurfacesAPIError(t *testing.T) {
	mock, agg := testListTestClient(t)
	mock.EXPECT().GetTestRuns(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	ds := NewTestRunsDataSource().(*TestRunsDataSource)
	ds.client = agg
	resp := testListRead(t, ds, map[string]tftypes.Value{"project_id": testListStr("proj")})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestUnitTestRuns_ReadStopsAfterTheMaxPages(t *testing.T) {
	mock, agg := testListTestClient(t)
	full := make([]test.TestRun, testListPageSize)
	mock.EXPECT().GetTestRuns(gomock.Any(), gomock.Any()).Return(&full, nil).Times(testListMaxPages)

	ds := NewTestRunsDataSource().(*TestRunsDataSource)
	ds.client = agg
	resp := testListRead(t, ds, map[string]tftypes.Value{"project_id": testListStr("proj")})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "full pages")
}

// ── betterado_test_results ────────────────────────────────────────────────────

func TestUnitTestResults_ReadFlattensResultsAndFiltersOutcomes(t *testing.T) {
	mock, agg := testListTestClient(t)
	project := "proj"
	runID := 12
	resultID := 100
	outcomes := []test.TestOutcome{test.TestOutcomeValues.Failed}
	mock.EXPECT().GetTestResults(gomock.Any(), test.GetTestResultsArgs{
		Project: &project, RunId: &runID, Outcomes: &outcomes,
		Skip: converter.Int(0), Top: converter.Int(testResultsMaxPageSize),
	}).Return(&[]test.TestCaseResult{
		{
			Id: &resultID, TestCaseTitle: converter.String("Login works"), TestCase: &test.ShallowReference{Id: converter.String("55")},
			AutomatedTestName: converter.String("Suite.Login"), Outcome: converter.String("Failed"), State: converter.String("Completed"),
			DurationInMs: floatPtr(1500.7), FailureType: converter.String("Regression"), ErrorMessage: converter.String("bad"),
			Comment: converter.String("flaky"), ComputerName: converter.String("agent-1"), Priority: converter.Int(2),
			StartedDate: testListDate("2026-02-03T04:05:06Z"), CompletedDate: testListDate("2026-02-03T04:05:08Z"),
		},
		{},
	}, nil)

	ds := NewTestResultsDataSource().(*TestResultsDataSource)
	ds.client = agg
	resp := testListRead(t, ds, map[string]tftypes.Value{
		"project_id": testListStr(project),
		"run_id":     testListStr("12"),
		"outcomes":   testListStringSet("failed"),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model testResultsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "proj/12", model.ID.ValueString())
	require.Len(t, model.Results, 2)
	got := model.Results[0]
	assert.Equal(t, "100", got.ID.ValueString())
	assert.Equal(t, "Login works", got.TestCaseTitle.ValueString())
	assert.Equal(t, "55", got.TestCaseID.ValueString())
	assert.Equal(t, "Suite.Login", got.AutomatedTestName.ValueString())
	assert.Equal(t, "Failed", got.Outcome.ValueString())
	assert.Equal(t, "Completed", got.State.ValueString())
	assert.Equal(t, int64(1500), got.DurationInMs.ValueInt64())
	assert.Equal(t, "Regression", got.FailureType.ValueString())
	assert.Equal(t, "bad", got.ErrorMessage.ValueString())
	assert.Equal(t, "flaky", got.Comment.ValueString())
	assert.Equal(t, "agent-1", got.ComputerName.ValueString())
	assert.Equal(t, int64(2), got.Priority.ValueInt64())
	assert.Equal(t, "2026-02-03T04:05:06Z", got.StartedDate.ValueString())
	assert.Equal(t, "2026-02-03T04:05:08Z", got.CompletedDate.ValueString())
	assert.Equal(t, "", model.Results[1].ID.ValueString(), "a sparse result flattens to empty values")
	assert.Equal(t, int64(0), model.Results[1].DurationInMs.ValueInt64())
}

func floatPtr(f float64) *float64 { return &f }

func TestUnitTestResults_ReadWalksPagesAndHonoursTop(t *testing.T) {
	mock, agg := testListTestClient(t)
	project := "proj"
	runID := 3
	mock.EXPECT().GetTestResults(gomock.Any(), test.GetTestResultsArgs{Project: &project, RunId: &runID, Skip: converter.Int(0), Top: converter.Int(5)}).
		Return(&[]test.TestCaseResult{{}, {}, {}, {}, {}}, nil).Times(1)

	ds := NewTestResultsDataSource().(*TestResultsDataSource)
	ds.client = agg
	resp := testListRead(t, ds, map[string]tftypes.Value{"project_id": testListStr(project), "run_id": testListStr("3"), "top": testListNum(5)})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model testResultsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Len(t, model.Results, 5)

	// Without top, a full page is followed by the next one.
	full := make([]test.TestCaseResult, testResultsMaxPageSize)
	mock.EXPECT().GetTestResults(gomock.Any(), test.GetTestResultsArgs{Project: &project, RunId: &runID, Skip: converter.Int(0), Top: converter.Int(testResultsMaxPageSize)}).Return(&full, nil)
	mock.EXPECT().GetTestResults(gomock.Any(), test.GetTestResultsArgs{Project: &project, RunId: &runID, Skip: converter.Int(testResultsMaxPageSize), Top: converter.Int(testResultsMaxPageSize)}).Return(&[]test.TestCaseResult{{}}, nil)
	resp = testListRead(t, ds, map[string]tftypes.Value{"project_id": testListStr(project), "run_id": testListStr("3")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Len(t, model.Results, testResultsMaxPageSize+1)
}

func TestUnitTestResults_ReadErrors(t *testing.T) {
	t.Run("not found", func(t *testing.T) {
		mock, agg := testListTestClient(t)
		mock.EXPECT().GetTestResults(gomock.Any(), gomock.Any()).Return(nil, testListNotFound())
		ds := NewTestResultsDataSource().(*TestResultsDataSource)
		ds.client = agg
		resp := testListRead(t, ds, map[string]tftypes.Value{"project_id": testListStr("p"), "run_id": testListStr("9")})
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Test run not found", resp.Diagnostics.Errors()[0].Summary())
	})
	t.Run("api error", func(t *testing.T) {
		mock, agg := testListTestClient(t)
		mock.EXPECT().GetTestResults(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		ds := NewTestResultsDataSource().(*TestResultsDataSource)
		ds.client = agg
		resp := testListRead(t, ds, map[string]tftypes.Value{"project_id": testListStr("p"), "run_id": testListStr("9")})
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
	})
	t.Run("non-numeric run id", func(t *testing.T) {
		_, agg := testListTestClient(t)
		ds := NewTestResultsDataSource().(*TestResultsDataSource)
		ds.client = agg
		resp := testListRead(t, ds, map[string]tftypes.Value{"project_id": testListStr("p"), "run_id": testListStr("x")})
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "run_id must be a numeric string")
	})
}

func TestUnitTestResults_OutcomeFilterAcceptsOnlyServiceOutcomes(t *testing.T) {
	ctx := context.Background()
	sResp := &datasource.SchemaResponse{}
	NewTestResultsDataSource().Schema(ctx, datasource.SchemaRequest{}, sResp)
	outcomesAttr, ok := sResp.Schema.Attributes["outcomes"].(dsschema.SetAttribute)
	require.True(t, ok)

	rejects := func(values ...string) bool {
		elems := make([]attr.Value, 0, len(values))
		for _, v := range values {
			elems = append(elems, types.StringValue(v))
		}
		set, diags := types.SetValue(types.StringType, elems)
		require.False(t, diags.HasError())
		resp := &validator.SetResponse{}
		for _, v := range outcomesAttr.Validators {
			v.ValidateSet(ctx, validator.SetRequest{Path: path.Root("outcomes"), ConfigValue: set}, resp)
		}
		return resp.Diagnostics.HasError()
	}
	assert.False(t, rejects("passed"))
	assert.False(t, rejects("notExecuted", "failed"))
	assert.True(t, rejects("exploded"))
	assert.True(t, rejects(), "an empty outcome set filters out everything and is rejected")
}

func TestUnitTestSessions_SourceFilterAcceptsOnlyServiceSources(t *testing.T) {
	ctx := context.Background()
	sResp := &datasource.SchemaResponse{}
	NewTestSessionsDataSource().Schema(ctx, datasource.SchemaRequest{}, sResp)
	sourceAttr, ok := sResp.Schema.Attributes["source"].(dsschema.StringAttribute)
	require.True(t, ok)

	rejects := func(value string) bool {
		resp := &validator.StringResponse{}
		for _, v := range sourceAttr.Validators {
			v.ValidateString(ctx, validator.StringRequest{Path: path.Root("source"), ConfigValue: types.StringValue(value)}, resp)
		}
		return resp.Diagnostics.HasError()
	}
	assert.False(t, rejects("xtWeb"))
	assert.False(t, rejects("sessionInsightsForAll"))
	assert.True(t, rejects("carrierPigeon"))
}

func TestUnitTestRuns_TopMustBePositive(t *testing.T) {
	ctx := context.Background()
	sResp := &datasource.SchemaResponse{}
	NewTestRunsDataSource().Schema(ctx, datasource.SchemaRequest{}, sResp)
	topAttr, ok := sResp.Schema.Attributes["top"].(dsschema.Int64Attribute)
	require.True(t, ok)

	rejects := func(value int64) bool {
		resp := &validator.Int64Response{}
		for _, v := range topAttr.Validators {
			v.ValidateInt64(ctx, validator.Int64Request{Path: path.Root("top"), ConfigValue: types.Int64Value(value)}, resp)
		}
		return resp.Diagnostics.HasError()
	}
	assert.False(t, rejects(1))
	assert.True(t, rejects(0))
	assert.True(t, rejects(-5))
}

// ── attachments ───────────────────────────────────────────────────────────────

func TestUnitTestRunAttachments_ReadFlattensAttachments(t *testing.T) {
	mock, agg := testListTestClient(t)
	project := "proj"
	runID := 4
	attID := 9
	general := test.AttachmentTypeValues.GeneralAttachment
	mock.EXPECT().GetTestRunAttachments(gomock.Any(), test.GetTestRunAttachmentsArgs{Project: &project, RunId: &runID}).
		Return(&[]test.TestAttachment{
			{
				Id: &attID, FileName: converter.String("out.txt"), Size: converter.UInt64(42), AttachmentType: &general,
				Comment: converter.String("log"), CreatedDate: testListDate("2026-03-04T05:06:07Z"), Url: converter.String("https://x/att/9"),
			},
			{},
		}, nil)

	ds := NewTestRunAttachmentsDataSource().(*TestRunAttachmentsDataSource)
	ds.client = agg
	resp := testListRead(t, ds, map[string]tftypes.Value{"project_id": testListStr(project), "run_id": testListStr("4")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model testRunAttachmentsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "proj/4", model.ID.ValueString())
	require.Len(t, model.Attachments, 2)
	got := model.Attachments[0]
	assert.Equal(t, "9", got.ID.ValueString())
	assert.Equal(t, "out.txt", got.FileName.ValueString())
	assert.Equal(t, int64(42), got.Size.ValueInt64())
	assert.Equal(t, "generalAttachment", got.AttachmentType.ValueString())
	assert.Equal(t, "log", got.Comment.ValueString())
	assert.Equal(t, "2026-03-04T05:06:07Z", got.CreatedDate.ValueString())
	assert.Equal(t, "https://x/att/9", got.URL.ValueString())
	assert.Equal(t, "", model.Attachments[1].FileName.ValueString())
}

func TestUnitTestRunAttachments_ReadErrors(t *testing.T) {
	t.Run("not found", func(t *testing.T) {
		mock, agg := testListTestClient(t)
		mock.EXPECT().GetTestRunAttachments(gomock.Any(), gomock.Any()).Return(nil, testListNotFound())
		ds := NewTestRunAttachmentsDataSource().(*TestRunAttachmentsDataSource)
		ds.client = agg
		resp := testListRead(t, ds, map[string]tftypes.Value{"project_id": testListStr("p"), "run_id": testListStr("4")})
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Test run not found", resp.Diagnostics.Errors()[0].Summary())
	})
	t.Run("api error", func(t *testing.T) {
		mock, agg := testListTestClient(t)
		mock.EXPECT().GetTestRunAttachments(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		ds := NewTestRunAttachmentsDataSource().(*TestRunAttachmentsDataSource)
		ds.client = agg
		resp := testListRead(t, ds, map[string]tftypes.Value{"project_id": testListStr("p"), "run_id": testListStr("4")})
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
	})
	t.Run("non-numeric run id", func(t *testing.T) {
		_, agg := testListTestClient(t)
		ds := NewTestRunAttachmentsDataSource().(*TestRunAttachmentsDataSource)
		ds.client = agg
		resp := testListRead(t, ds, map[string]tftypes.Value{"project_id": testListStr("p"), "run_id": testListStr("x")})
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "run_id must be a numeric string")
	})
}

func TestUnitTestResultAttachments_ReadFlattensAttachments(t *testing.T) {
	mock, agg := testListTestClient(t)
	project := "proj"
	runID, resultID := 4, 100000
	attID := 3
	mock.EXPECT().GetTestResultAttachments(gomock.Any(), test.GetTestResultAttachmentsArgs{Project: &project, RunId: &runID, TestCaseResultId: &resultID}).
		Return(&[]test.TestAttachment{{Id: &attID, FileName: converter.String("shot.png"), Size: converter.UInt64(7)}}, nil)

	ds := NewTestResultAttachmentsDataSource().(*TestResultAttachmentsDataSource)
	ds.client = agg
	resp := testListRead(t, ds, map[string]tftypes.Value{"project_id": testListStr(project), "run_id": testListStr("4"), "result_id": testListStr("100000")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model testResultAttachmentsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "proj/4/100000", model.ID.ValueString())
	require.Len(t, model.Attachments, 1)
	assert.Equal(t, "3", model.Attachments[0].ID.ValueString())
	assert.Equal(t, "shot.png", model.Attachments[0].FileName.ValueString())
	assert.Equal(t, int64(7), model.Attachments[0].Size.ValueInt64())
}

func TestUnitTestResultAttachments_ReadErrors(t *testing.T) {
	t.Run("not found", func(t *testing.T) {
		mock, agg := testListTestClient(t)
		mock.EXPECT().GetTestResultAttachments(gomock.Any(), gomock.Any()).Return(nil, testListNotFound())
		ds := NewTestResultAttachmentsDataSource().(*TestResultAttachmentsDataSource)
		ds.client = agg
		resp := testListRead(t, ds, map[string]tftypes.Value{"project_id": testListStr("p"), "run_id": testListStr("4"), "result_id": testListStr("5")})
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Test result not found", resp.Diagnostics.Errors()[0].Summary())
	})
	t.Run("api error", func(t *testing.T) {
		mock, agg := testListTestClient(t)
		mock.EXPECT().GetTestResultAttachments(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		ds := NewTestResultAttachmentsDataSource().(*TestResultAttachmentsDataSource)
		ds.client = agg
		resp := testListRead(t, ds, map[string]tftypes.Value{"project_id": testListStr("p"), "run_id": testListStr("4"), "result_id": testListStr("5")})
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
	})
	t.Run("non-numeric result id", func(t *testing.T) {
		_, agg := testListTestClient(t)
		ds := NewTestResultAttachmentsDataSource().(*TestResultAttachmentsDataSource)
		ds.client = agg
		resp := testListRead(t, ds, map[string]tftypes.Value{"project_id": testListStr("p"), "run_id": testListStr("4"), "result_id": testListStr("y")})
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "result_id must be a numeric string")
	})
}

func TestUnitTestRunLogAttachments_ReadFlattensAttachments(t *testing.T) {
	general := test.AttachmentTypeValues.GeneralAttachment
	stub := &testListResultsClientStub{attachments: &[]test.TestLogStoreAttachment{
		{FileName: converter.String("run.log"), Size: converter.UInt64(1024), AttachmentType: &general, Comment: converter.String("c"), CreatedDate: testListDate("2026-04-05T06:07:08Z"), Url: converter.String("https://x/log")},
		{},
	}}
	ds := NewTestRunLogAttachmentsDataSource().(*TestRunLogAttachmentsDataSource)
	ds.client = &client.AggregatedClient{TestResultsClient: stub, Ctx: context.Background()}
	resp := testListRead(t, ds, map[string]tftypes.Value{"project_id": testListStr("proj"), "run_id": testListStr("4")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "proj", *stub.gotArgs.Project)
	assert.Equal(t, 4, *stub.gotArgs.RunId)
	var model testRunLogAttachmentsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "proj/4", model.ID.ValueString())
	require.Len(t, model.Attachments, 2)
	got := model.Attachments[0]
	assert.Equal(t, "run.log", got.FileName.ValueString())
	assert.Equal(t, int64(1024), got.Size.ValueInt64())
	assert.Equal(t, "generalAttachment", got.AttachmentType.ValueString())
	assert.Equal(t, "c", got.Comment.ValueString())
	assert.Equal(t, "2026-04-05T06:07:08Z", got.CreatedDate.ValueString())
	assert.Equal(t, "https://x/log", got.URL.ValueString())
	assert.Equal(t, "", model.Attachments[1].FileName.ValueString())
}

func TestUnitTestRunLogAttachments_ReadErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		err     error
		summary string
	}{
		"not found": {testListNotFound(), "Test run not found"},
		"api error": {errors.New("boom"), "Error listing test run log attachments"},
	} {
		t.Run(name, func(t *testing.T) {
			ds := NewTestRunLogAttachmentsDataSource().(*TestRunLogAttachmentsDataSource)
			ds.client = &client.AggregatedClient{TestResultsClient: &testListResultsClientStub{err: tc.err}, Ctx: context.Background()}
			resp := testListRead(t, ds, map[string]tftypes.Value{"project_id": testListStr("p"), "run_id": testListStr("4")})
			require.True(t, resp.Diagnostics.HasError())
			assert.Equal(t, tc.summary, resp.Diagnostics.Errors()[0].Summary())
		})
	}
	t.Run("non-numeric run id", func(t *testing.T) {
		ds := NewTestRunLogAttachmentsDataSource().(*TestRunLogAttachmentsDataSource)
		ds.client = &client.AggregatedClient{TestResultsClient: &testListResultsClientStub{}, Ctx: context.Background()}
		resp := testListRead(t, ds, map[string]tftypes.Value{"project_id": testListStr("p"), "run_id": testListStr("x")})
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "run_id must be a numeric string")
	})
}

// ── betterado_test_sessions ───────────────────────────────────────────────────

func TestUnitTestSessions_ReadFlattensSessionsAndPassesFilters(t *testing.T) {
	mock, agg := testListTestClient(t)
	project, team := "proj", "proj Team"
	sessionID, rev := 11, 3
	state := test.TestSessionStateValues.InProgress
	source := test.TestSessionSourceValues.XtWeb
	mock.EXPECT().GetTestSessions(gomock.Any(), test.GetTestSessionsArgs{
		Project: &project, Team: &team, Period: converter.Int(30), AllSessions: converter.Bool(true),
		IncludeAllProperties: converter.Bool(true), IncludeOnlyCompletedSessions: converter.Bool(false), Source: &source,
	}).Return(&[]test.TestSession{
		{
			Id: &sessionID, Title: converter.String("Explore checkout"), State: &state, Source: &source, Comment: converter.String("c"),
			Area:      &test.ShallowReference{Name: converter.String("proj\\Area")},
			Owner:     &webapi.IdentityRef{Id: converter.String("owner-1"), DisplayName: converter.String("Ada")},
			StartDate: testListDate("2026-05-06T07:08:09Z"), EndDate: testListDate("2026-05-06T08:00:00Z"), LastUpdatedDate: testListDate("2026-05-06T08:01:00Z"),
			Revision: &rev, Url: converter.String("https://x/session/11"),
		},
		{},
	}, nil)

	ds := NewTestSessionsDataSource().(*TestSessionsDataSource)
	ds.client = agg
	resp := testListRead(t, ds, map[string]tftypes.Value{
		"project_id":                      testListStr(project),
		"team":                            testListStr(team),
		"period":                          testListNum(30),
		"all_sessions":                    testListBool(true),
		"include_all_properties":          testListBool(true),
		"include_only_completed_sessions": testListBool(false),
		"source":                          testListStr("xtWeb"),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model testSessionsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "proj/proj Team", model.ID.ValueString())
	require.Len(t, model.Sessions, 2)
	got := model.Sessions[0]
	assert.Equal(t, "11", got.ID.ValueString())
	assert.Equal(t, "Explore checkout", got.Title.ValueString())
	assert.Equal(t, "inProgress", got.State.ValueString())
	assert.Equal(t, "xtWeb", got.Source.ValueString())
	assert.Equal(t, "c", got.Comment.ValueString())
	assert.Equal(t, "proj\\Area", got.AreaPath.ValueString())
	assert.Equal(t, "owner-1", got.OwnerID.ValueString())
	assert.Equal(t, "Ada", got.OwnerDisplayName.ValueString())
	assert.Equal(t, "2026-05-06T07:08:09Z", got.StartDate.ValueString())
	assert.Equal(t, "2026-05-06T08:00:00Z", got.EndDate.ValueString())
	assert.Equal(t, "2026-05-06T08:01:00Z", got.LastUpdatedDate.ValueString())
	assert.Equal(t, int64(3), got.Revision.ValueInt64())
	assert.Equal(t, "https://x/session/11", got.URL.ValueString())
	assert.Equal(t, "", model.Sessions[1].ID.ValueString())
	assert.Equal(t, "", model.Sessions[1].OwnerDisplayName.ValueString())
}

func TestUnitTestSessions_ReadWithoutTeamOrFiltersAndEmpty(t *testing.T) {
	mock, agg := testListTestClient(t)
	project := "proj"
	mock.EXPECT().GetTestSessions(gomock.Any(), test.GetTestSessionsArgs{Project: &project}).Return(&[]test.TestSession{}, nil)

	ds := NewTestSessionsDataSource().(*TestSessionsDataSource)
	ds.client = agg
	resp := testListRead(t, ds, map[string]tftypes.Value{"project_id": testListStr(project)})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model testSessionsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "proj", model.ID.ValueString())
	assert.Empty(t, model.Sessions)
}

func TestUnitTestSessions_ReadSurfacesAPIError(t *testing.T) {
	mock, agg := testListTestClient(t)
	mock.EXPECT().GetTestSessions(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	ds := NewTestSessionsDataSource().(*TestSessionsDataSource)
	ds.client = agg
	resp := testListRead(t, ds, map[string]tftypes.Value{"project_id": testListStr("p")})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}
