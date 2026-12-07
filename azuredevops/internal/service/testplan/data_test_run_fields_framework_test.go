//go:build all || resource_test_run

package testplan

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// testRunFieldsFullRun returns a run with every field the data source exposes set.
func testRunFieldsFullRun() *test.TestRun {
	created := azuredevops.Time{Time: time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)}
	substate := test.TestRunSubstateValues.PendingAnalysis
	failed, passed := "Failed", "Passed"
	return &test.TestRun{
		Id:                 converter.Int(7),
		Name:               converter.String("nightly"),
		State:              converter.String("Completed"),
		TotalTests:         converter.Int(9),
		PassedTests:        converter.Int(6),
		UnanalyzedTests:    converter.Int(1),
		Build:              &test.ShallowReference{Id: converter.String("129"), Name: converter.String("build-129")},
		BuildConfiguration: &test.BuildConfiguration{Id: converter.Int(3), BranchName: converter.String("refs/heads/main"), BuildDefinitionId: converter.Int(4), Number: converter.String("20260304.1"), Project: &test.ShallowReference{Id: converter.String("p-1")}, CreationDate: &created},
		Comment:            converter.String("a comment"),
		Controller:         converter.String("a controller"),
		CreatedDate:        &created,
		CustomFields: &[]test.CustomTestField{
			{FieldName: converter.String("text"), Value: "plain"},
			{FieldName: converter.String("number"), Value: float64(3)},
			{FieldName: converter.String("empty")},
		},
		DropLocation:      converter.String("\\\\share\\drop"),
		DtlAutEnvironment: &test.ShallowReference{Id: converter.String("e1")},
		DtlEnvironment:    &test.ShallowReference{Id: converter.String("e2")},
		DtlEnvironmentCreationDetails: &test.DtlEnvironmentDetails{
			CsmContent: converter.String("{}"), CsmParameters: converter.String("[]"), SubscriptionName: converter.String("sub"),
		},
		DueDate:            &created,
		ErrorMessage:       converter.String("boom"),
		Filter:             &test.RunFilter{SourceFilter: converter.String("*.dll"), TestCaseFilter: converter.String("cat=a")},
		IncompleteTests:    converter.Int(2),
		IsAutomated:        converter.Bool(true),
		Iteration:          converter.String("proj\\Iteration 1"),
		LastUpdatedBy:      &webapi.IdentityRef{Id: converter.String("u1"), DisplayName: converter.String("Updater"), UniqueName: converter.String("u@example.invalid"), Descriptor: converter.String("aad.x")},
		LastUpdatedDate:    &created,
		Owner:              &webapi.IdentityRef{Id: converter.String("u2"), DisplayName: converter.String("Owner")},
		NotApplicableTests: converter.Int(3),
		Phase:              converter.String("Execution"),
		PipelineReference: &test.PipelineReference{
			PipelineId:     converter.Int(129),
			StageReference: &test.StageReference{StageName: converter.String("s"), Attempt: converter.Int(1)},
			PhaseReference: &test.PhaseReference{PhaseName: converter.String("p"), Attempt: converter.Int(2)},
			JobReference:   &test.JobReference{JobName: converter.String("j"), Attempt: converter.Int(3)},
		},
		Plan:                  &test.ShallowReference{Id: converter.String("11"), Name: converter.String("plan")},
		PostProcessState:      converter.String("Complete"),
		Project:               &test.ShallowReference{Id: converter.String("proj-id"), Name: converter.String("proj")},
		Release:               &test.ReleaseReference{Id: converter.Int(5), Name: converter.String("Release-5"), Attempt: converter.Int(1), DefinitionId: converter.Int(6), EnvironmentId: converter.Int(7), EnvironmentName: converter.String("Stage 1"), CreationDate: &created},
		ReleaseEnvironmentUri: converter.String("vstfs:///ReleaseManagement/Environment/7"),
		ReleaseUri:            converter.String("vstfs:///ReleaseManagement/Release/5"),
		Revision:              converter.Int(8),
		RunStatistics: &[]test.RunStatistic{
			{Count: converter.Int(6), Outcome: &passed, State: converter.String("Completed")},
			{Count: converter.Int(2), Outcome: &failed, State: converter.String("Completed"), ResolutionState: &test.TestResolutionState{Name: converter.String("Needs investigation")}},
			{Count: converter.Int(1), Outcome: &failed, State: converter.String("Completed")},
		},
		Substate:         &substate,
		Tags:             &[]test.TestTag{{Name: converter.String("smoke")}, {Name: converter.String("nightly")}},
		TestMessageLogId: converter.Int(9),
		TestSettings:     &test.ShallowReference{Id: converter.String("ts")},
		WebAccessUrl:     converter.String("https://example.invalid/run/7"),
	}
}

func testRunFieldsObject(t *testing.T, o types.Object) map[string]attr.Value {
	t.Helper()
	require.False(t, o.IsNull(), "object must be set")
	return o.Attributes()
}

func TestUnitTestRun_FlattenEveryField(t *testing.T) {
	model := &testRunDataModel{}
	diags := flattenTestRunData(model, testRunFieldsFullRun())
	require.False(t, diags.HasError(), "%v", diags)

	// test-099..test-133: scalars.
	assert.Equal(t, "a comment", model.Comment.ValueString())
	assert.Equal(t, "a controller", model.Controller.ValueString())
	assert.Equal(t, "2026-03-04T05:06:07Z", model.CreatedDate.ValueString())
	assert.Equal(t, "\\\\share\\drop", model.DropLocation.ValueString())
	assert.Equal(t, "2026-03-04T05:06:07Z", model.DueDate.ValueString())
	assert.Equal(t, "boom", model.ErrorMessage.ValueString())
	assert.Equal(t, int64(2), model.IncompleteTests.ValueInt64())
	assert.True(t, model.IsAutomated.ValueBool())
	assert.Equal(t, "proj\\Iteration 1", model.Iteration.ValueString())
	assert.Equal(t, "2026-03-04T05:06:07Z", model.LastUpdatedDate.ValueString())
	assert.Equal(t, int64(3), model.NotApplicableTests.ValueInt64())
	assert.Equal(t, "Execution", model.Phase.ValueString())
	assert.Equal(t, "Complete", model.PostProcessState.ValueString())
	assert.Equal(t, "vstfs:///ReleaseManagement/Environment/7", model.ReleaseEnvironmentURI.ValueString())
	assert.Equal(t, "vstfs:///ReleaseManagement/Release/5", model.ReleaseURI.ValueString())
	assert.Equal(t, int64(8), model.Revision.ValueInt64())
	assert.Equal(t, "pendingAnalysis", model.Substate.ValueString())
	assert.Equal(t, int64(9), model.TestMessageLogID.ValueInt64())
	assert.Equal(t, int64(1), model.UnanalyzedTests.ValueInt64())
	assert.Equal(t, "https://example.invalid/run/7", model.WebAccessURL.ValueString())

	// failed_tests is the Failed outcome of the statistics (2 + 1), not unanalyzedTests (1).
	assert.Equal(t, int64(3), model.FailedTests.ValueInt64())

	// shallow references.
	for name, got := range map[string]struct {
		obj types.Object
		id  string
	}{
		"build":               {model.Build, "129"},
		"dtl_aut_environment": {model.DtlAutEnvironment, "e1"},
		"dtl_environment":     {model.DtlEnvironment, "e2"},
		"plan":                {model.Plan, "11"},
		"project":             {model.Project, "proj-id"},
		"test_settings":       {model.TestSettings, "ts"},
	} {
		assert.Equal(t, types.StringValue(got.id), testRunFieldsObject(t, got.obj)["id"], name)
	}
	assert.Equal(t, types.StringValue("plan"), model.Plan.Attributes()["name"])

	// identities.
	lub := testRunFieldsObject(t, model.LastUpdatedBy)
	assert.Equal(t, types.StringValue("Updater"), lub["display_name"])
	assert.Equal(t, types.StringValue("u@example.invalid"), lub["unique_name"])
	assert.Equal(t, types.StringValue("aad.x"), lub["descriptor"])
	owner := testRunFieldsObject(t, model.Owner)
	assert.Equal(t, types.StringValue("Owner"), owner["display_name"])
	assert.True(t, owner["unique_name"].IsNull())

	// build configuration, including its nested project reference.
	bc := testRunFieldsObject(t, model.BuildConfiguration)
	assert.Equal(t, types.StringValue("refs/heads/main"), bc["branch_name"])
	assert.Equal(t, types.Int64Value(4), bc["build_definition_id"])
	assert.Equal(t, types.StringValue("20260304.1"), bc["number"])
	assert.Equal(t, types.StringValue("2026-03-04T05:06:07Z"), bc["creation_date"])
	assert.Equal(t, types.StringValue("p-1"), bc["project"].(types.Object).Attributes()["id"])

	// environment details, filter, release.
	assert.Equal(t, types.StringValue("sub"), testRunFieldsObject(t, model.DtlEnvironmentCreationDetails)["subscription_name"])
	assert.Equal(t, types.StringValue("cat=a"), testRunFieldsObject(t, model.Filter)["test_case_filter"])
	rel := testRunFieldsObject(t, model.Release)
	assert.Equal(t, types.Int64Value(5), rel["id"])
	assert.Equal(t, types.StringValue("Stage 1"), rel["environment_name"])
	assert.Equal(t, types.Int64Value(6), rel["definition_id"])

	// pipeline reference.
	pr := testRunFieldsObject(t, model.PipelineReference)
	assert.Equal(t, types.Int64Value(129), pr["pipeline_id"])
	assert.Equal(t, types.StringValue("s"), pr["stage_reference"].(types.Object).Attributes()["stage_name"])
	assert.Equal(t, types.Int64Value(2), pr["phase_reference"].(types.Object).Attributes()["attempt"])
	assert.Equal(t, types.StringValue("j"), pr["job_reference"].(types.Object).Attributes()["job_name"])

	// lists.
	cf := model.CustomFields.Elements()
	require.Len(t, cf, 3)
	assert.Equal(t, types.StringValue("plain"), cf[0].(types.Object).Attributes()["value"])
	assert.Equal(t, types.StringValue("3"), cf[1].(types.Object).Attributes()["value"])
	assert.True(t, cf[2].(types.Object).Attributes()["value"].IsNull())
	stats := model.RunStatistics.Elements()
	require.Len(t, stats, 3)
	assert.Equal(t, types.StringValue("Needs investigation"), stats[1].(types.Object).Attributes()["resolution_state_name"])
	assert.Equal(t, []attr.Value{types.StringValue("smoke"), types.StringValue("nightly")}, model.Tags.Elements())
}

func TestUnitTestRun_FlattenAbsentFieldsAreNull(t *testing.T) {
	model := &testRunDataModel{}
	diags := flattenTestRunData(model, &test.TestRun{Id: converter.Int(1)})
	require.False(t, diags.HasError(), "%v", diags)

	for name, o := range map[string]types.Object{
		"build": model.Build, "build_configuration": model.BuildConfiguration, "dtl_aut_environment": model.DtlAutEnvironment,
		"dtl_environment": model.DtlEnvironment, "dtl_environment_creation_details": model.DtlEnvironmentCreationDetails,
		"filter": model.Filter, "last_updated_by": model.LastUpdatedBy, "owner": model.Owner,
		"pipeline_reference": model.PipelineReference, "plan": model.Plan, "project": model.Project,
		"release": model.Release, "test_settings": model.TestSettings,
	} {
		assert.True(t, o.IsNull(), name)
	}
	assert.True(t, model.CustomFields.IsNull())
	assert.True(t, model.RunStatistics.IsNull())
	assert.True(t, model.Tags.IsNull())
	assert.True(t, model.Comment.IsNull())
	assert.True(t, model.CreatedDate.IsNull())
	assert.True(t, model.IsAutomated.IsNull())
	assert.True(t, model.Revision.IsNull())
	assert.True(t, model.Substate.IsNull())
	// The original attributes keep their zero values.
	assert.Equal(t, int64(0), model.FailedTests.ValueInt64())
	assert.Equal(t, "", model.StartedDate.ValueString())
}

func TestUnitTestRun_PipelineReferencePartial(t *testing.T) {
	model := &testRunDataModel{}
	diags := flattenTestRunData(model, &test.TestRun{PipelineReference: &test.PipelineReference{
		PipelineId: converter.Int(5), StageReference: &test.StageReference{StageName: converter.String("only")},
	}})
	require.False(t, diags.HasError(), "%v", diags)
	pr := testRunFieldsObject(t, model.PipelineReference)
	assert.False(t, pr["stage_reference"].IsNull())
	assert.True(t, pr["phase_reference"].IsNull())
	assert.True(t, pr["job_reference"].IsNull())
}

func TestUnitTestRun_FailedTestsIsTheFailedOutcome(t *testing.T) {
	failed, passed := "Failed", "Passed"
	cases := map[string]struct {
		stats *[]test.RunStatistic
		want  int64
	}{
		"no statistics":          {nil, 0},
		"only passed":            {&[]test.RunStatistic{{Outcome: &passed, Count: converter.Int(4)}}, 0},
		"failed":                 {&[]test.RunStatistic{{Outcome: &failed, Count: converter.Int(4)}}, 4},
		"failed twice":           {&[]test.RunStatistic{{Outcome: &failed, Count: converter.Int(4)}, {Outcome: &failed, Count: converter.Int(3)}}, 7},
		"failed without a count": {&[]test.RunStatistic{{Outcome: &failed}}, 0},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			// unanalyzedTests is set to a value that must not leak into failed_tests.
			model := &testRunDataModel{}
			diags := flattenTestRunData(model, &test.TestRun{UnanalyzedTests: converter.Int(99), RunStatistics: tc.stats})
			require.False(t, diags.HasError(), "%v", diags)
			assert.Equal(t, tc.want, model.FailedTests.ValueInt64())
		})
	}
}

func TestUnitTestRun_SchemaExposesEveryField(t *testing.T) {
	ds := NewTestRunDataSource()
	resp := &datasource.SchemaResponse{}
	ds.Schema(context.Background(), datasource.SchemaRequest{}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	computed := []string{
		"id", "name", "state", "total_tests", "passed_tests", "failed_tests", "started_date", "completed_date",
		"build", "build_configuration", "comment", "controller", "created_date", "custom_fields", "drop_location",
		"dtl_aut_environment", "dtl_environment", "dtl_environment_creation_details", "due_date", "error_message",
		"filter", "incomplete_tests", "is_automated", "iteration", "last_updated_by", "last_updated_date",
		"not_applicable_tests", "owner", "phase", "pipeline_reference", "plan", "post_process_state", "project",
		"release", "release_environment_uri", "release_uri", "revision", "run_statistics", "substate", "tags",
		"test_message_log_id", "test_settings", "unanalyzed_tests", "web_access_url",
	}
	for _, name := range computed {
		a, ok := resp.Schema.Attributes[name]
		require.True(t, ok, "attribute %q missing", name)
		assert.True(t, a.IsComputed(), "attribute %q must be computed", name)
		assert.False(t, a.IsRequired(), "attribute %q must not be required", name)
	}
	assert.True(t, resp.Schema.Attributes["project_id"].IsRequired())
	assert.True(t, resp.Schema.Attributes["run_id"].IsRequired())
	assert.Len(t, resp.Schema.Attributes, len(computed)+2, "an attribute is missing from this list")
}

// testRunFieldsReadRequest builds a Read request for the data source with the two inputs set.
func testRunFieldsReadRequest(t *testing.T, ds datasource.DataSource, runID string) (datasource.ReadRequest, *datasource.ReadResponse) {
	t.Helper()
	sr := &datasource.SchemaResponse{}
	ds.Schema(context.Background(), datasource.SchemaRequest{}, sr)
	objType := sr.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
	values := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		values[name] = tftypes.NewValue(typ, nil)
	}
	values["project_id"] = tftypes.NewValue(tftypes.String, "proj")
	values["run_id"] = tftypes.NewValue(tftypes.String, runID)
	raw := tftypes.NewValue(objType, values)
	return datasource.ReadRequest{Config: tfsdk.Config{Schema: sr.Schema, Raw: raw}},
		&datasource.ReadResponse{State: tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(objType, nil)}}
}

func TestUnitTestRun_ReadSetsState(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	testClient := azdosdkmocks.NewMockTestClient(ctrl)
	ds := &TestRunDataSource{client: &client.AggregatedClient{TestClient: testClient, Ctx: context.Background()}}

	projectID, runID := "proj", 7
	testClient.EXPECT().
		GetTestRunById(gomock.Any(), test.GetTestRunByIdArgs{Project: &projectID, RunId: &runID}).
		Return(testRunFieldsFullRun(), nil).Times(1)

	req, resp := testRunFieldsReadRequest(t, ds, "7")
	ds.Read(context.Background(), req, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got testRunDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "a comment", got.Comment.ValueString())
	assert.Equal(t, int64(3), got.FailedTests.ValueInt64())
	assert.Equal(t, types.StringValue("129"), got.Build.Attributes()["id"])
	assert.Len(t, got.RunStatistics.Elements(), 3)
}

func TestUnitTestRun_ReadErrorsAreReported(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	testClient := azdosdkmocks.NewMockTestClient(ctrl)
	ds := &TestRunDataSource{client: &client.AggregatedClient{TestClient: testClient, Ctx: context.Background()}}

	testClient.EXPECT().GetTestRunById(gomock.Any(), gomock.Any()).
		Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(500), Message: converter.String("server error")}).Times(1)

	req, resp := testRunFieldsReadRequest(t, ds, "7")
	ds.Read(context.Background(), req, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Error reading test run", resp.Diagnostics.Errors()[0].Summary())

	req, resp = testRunFieldsReadRequest(t, ds, "not-a-number")
	ds.Read(context.Background(), req, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Invalid run_id", resp.Diagnostics.Errors()[0].Summary())
}
