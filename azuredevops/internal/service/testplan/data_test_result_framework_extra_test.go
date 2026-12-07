//go:build all || resource_test_run

package testplan

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func testResultExtraString(t *testing.T, attrs map[string]attr.Value, key string) string {
	t.Helper()
	v, ok := attrs[key].(types.String)
	require.True(t, ok, "attribute %q is not a string: %T", key, attrs[key])
	return v.ValueString()
}

func testResultExtraInt(t *testing.T, attrs map[string]attr.Value, key string) int64 {
	t.Helper()
	v, ok := attrs[key].(types.Int64)
	require.True(t, ok, "attribute %q is not an int64: %T", key, attrs[key])
	return v.ValueInt64()
}

func testResultExtraFullResult() *test.TestCaseResult {
	ref := func(id, name string) *test.ShallowReference {
		return &test.ShallowReference{Id: converter.String(id), Name: converter.String(name)}
	}
	group := func(g test.ResultGroupType) *test.ResultGroupType { return &g }
	leaf := &test.TestSubResult{
		Id: converter.Int(3), ParentId: converter.Int(2), SequenceId: converter.Int(1),
		DisplayName: converter.String("leaf"), Outcome: converter.String("Failed"),
		ErrorMessage: converter.String("leaf failed"), StackTrace: converter.String("at leaf"),
		ResultGroupType: group(test.ResultGroupTypeValues.None),
	}
	mid := &test.TestSubResult{
		Id: converter.Int(2), ParentId: converter.Int(1), SequenceId: converter.Int(1),
		DisplayName: converter.String("mid"), Outcome: converter.String("Failed"),
		ResultGroupType: group(test.ResultGroupTypeValues.Rerun),
		SubResults:      &[]test.TestSubResult{*leaf},
	}
	durationInMs := uint64(250)
	top := test.TestSubResult{
		Id: converter.Int(1), SequenceId: converter.Int(1), DisplayName: converter.String("top"),
		Outcome: converter.String("Failed"), Comment: converter.String("sub comment"),
		ComputerName: converter.String("agent-2"), DurationInMs: &durationInMs,
		StartedDate:     testResultDetailTime("2026-01-01T00:00:00Z"),
		CompletedDate:   testResultDetailTime("2026-01-01T00:00:01Z"),
		LastUpdatedDate: testResultDetailTime("2026-01-01T00:00:02Z"),
		Configuration:   ref("2", "Windows 10"),
		CustomFields:    &[]test.CustomTestField{{FieldName: converter.String("k"), Value: "v"}},
		TestResult:      &test.TestCaseResultIdentifier{TestResultId: converter.Int(7), TestRunId: converter.Int(10)},
		ResultGroupType: group(test.ResultGroupTypeValues.DataDriven),
		SubResults:      &[]test.TestSubResult{*mid},
	}
	return &test.TestCaseResult{
		Id:                  converter.Int(7),
		Priority:            converter.Int(2),
		Project:             ref("proj-id", "Contoso Web"),
		Release:             ref("12", "Release-12"),
		ReleaseReference:    &test.ReleaseReference{Id: converter.Int(12), Name: converter.String("Release-12"), EnvironmentName: converter.String("prod"), CreationDate: testResultDetailTime("2026-01-01T00:00:00Z")},
		ResetCount:          converter.Int(4),
		ResolutionState:     converter.String("Fixed"),
		ResolutionStateId:   converter.Int(6),
		ResultGroupType:     group(test.ResultGroupTypeValues.Rerun),
		Revision:            converter.Int(9),
		RunBy:               &webapi.IdentityRef{Id: converter.String("u-3"), DisplayName: converter.String("Runner"), UniqueName: converter.String("runner@example.invalid"), Descriptor: converter.String("aad.u-3")},
		StackTrace:          converter.String("at Suite.Login"),
		StartedDate:         testResultDetailTime("2026-01-01T00:00:00Z"),
		State:               converter.String("Completed"),
		SubResults:          &[]test.TestSubResult{top},
		TestCase:            ref("101", "Login works"),
		TestCaseReferenceId: converter.Int(55),
		TestCaseRevision:    converter.Int(3),
		TestPlan:            ref("20", "Sprint plan"),
		TestPoint:           ref("30", "Point 30"),
		TestRun:             ref("10", "Nightly"),
		TestSuite:           ref("40", "Suite 40"),
	}
}

func TestUnitTestResultExtra_Flatten_populatesEveryField(t *testing.T) {
	model := &testResultDataModel{}
	diags := testResultFlattenExtra(context.Background(), model, testResultExtraFullResult())
	require.False(t, diags.HasError(), "%v", diags)

	assert.Equal(t, int64(2), model.Priority.ValueInt64())
	assert.Equal(t, int64(4), model.ResetCount.ValueInt64())
	assert.Equal(t, "Fixed", model.ResolutionState.ValueString())
	assert.Equal(t, int64(6), model.ResolutionStateID.ValueInt64())
	assert.Equal(t, "rerun", model.ResultGroupType.ValueString())
	assert.Equal(t, int64(9), model.Revision.ValueInt64())
	assert.Equal(t, "at Suite.Login", model.StackTrace.ValueString())
	assert.Equal(t, "2026-01-01T00:00:00Z", model.StartedDate.ValueString())
	assert.Equal(t, "Completed", model.State.ValueString())
	assert.Equal(t, int64(55), model.TestCaseReferenceID.ValueInt64())
	assert.Equal(t, int64(3), model.TestCaseRevision.ValueInt64())

	for name, c := range map[string]struct {
		obj      types.Object
		id, name string
	}{
		"project":    {model.Project, "proj-id", "Contoso Web"},
		"release":    {model.Release, "12", "Release-12"},
		"test_case":  {model.TestCase, "101", "Login works"},
		"test_plan":  {model.TestPlan, "20", "Sprint plan"},
		"test_point": {model.TestPoint, "30", "Point 30"},
		"test_run":   {model.TestRun, "10", "Nightly"},
		"test_suite": {model.TestSuite, "40", "Suite 40"},
	} {
		require.False(t, c.obj.IsNull(), name)
		assert.Equal(t, c.id, testResultExtraString(t, c.obj.Attributes(), "id"), name)
		assert.Equal(t, c.name, testResultExtraString(t, c.obj.Attributes(), "name"), name)
	}

	rr := model.ReleaseReference.Attributes()
	assert.Equal(t, int64(12), testResultExtraInt(t, rr, "id"))
	assert.Equal(t, "prod", testResultExtraString(t, rr, "environment_name"))
	assert.Equal(t, "2026-01-01T00:00:00Z", testResultExtraString(t, rr, "creation_date"))

	runBy := model.RunBy.Attributes()
	assert.Equal(t, "u-3", testResultExtraString(t, runBy, "id"))
	assert.Equal(t, "Runner", testResultExtraString(t, runBy, "display_name"))
	assert.Equal(t, "aad.u-3", testResultExtraString(t, runBy, "descriptor"))
}

func TestUnitTestResultExtra_Flatten_subResultsAreFlattenedDepthFirstWithParentIDs(t *testing.T) {
	model := &testResultDataModel{}
	diags := testResultFlattenExtra(context.Background(), model, testResultExtraFullResult())
	require.False(t, diags.HasError(), "%v", diags)

	elems := model.SubResults.Elements()
	require.Len(t, elems, 3, "the tree top > mid > leaf is one list")

	top := elems[0].(types.Object).Attributes()
	mid := elems[1].(types.Object).Attributes()
	leaf := elems[2].(types.Object).Attributes()

	assert.Equal(t, int64(1), testResultExtraInt(t, top, "id"))
	assert.True(t, top["parent_id"].IsNull(), "a root sub result has no parent")
	assert.Equal(t, "top", testResultExtraString(t, top, "display_name"))
	assert.Equal(t, "sub comment", testResultExtraString(t, top, "comment"))
	assert.Equal(t, "agent-2", testResultExtraString(t, top, "computer_name"))
	assert.Equal(t, int64(250), testResultExtraInt(t, top, "duration_in_ms"))
	assert.Equal(t, "dataDriven", testResultExtraString(t, top, "result_group_type"))
	assert.Equal(t, "2026-01-01T00:00:02Z", testResultExtraString(t, top, "last_updated_date"))
	assert.Equal(t, "Windows 10", testResultExtraString(t, top["configuration"].(types.Object).Attributes(), "name"))
	assert.Equal(t, int64(7), testResultExtraInt(t, top["test_result"].(types.Object).Attributes(), "result_id"))
	assert.Equal(t, int64(10), testResultExtraInt(t, top["test_result"].(types.Object).Attributes(), "run_id"))
	assert.Len(t, top["custom_fields"].(types.List).Elements(), 1)

	assert.Equal(t, int64(2), testResultExtraInt(t, mid, "id"))
	assert.Equal(t, int64(1), testResultExtraInt(t, mid, "parent_id"))
	assert.Equal(t, int64(3), testResultExtraInt(t, leaf, "id"))
	assert.Equal(t, int64(2), testResultExtraInt(t, leaf, "parent_id"))
	assert.Equal(t, "at leaf", testResultExtraString(t, leaf, "stack_trace"))
	assert.True(t, leaf["configuration"].IsNull())
	assert.True(t, leaf["test_result"].IsNull())
}

func TestUnitTestResultExtra_Flatten_absentFieldsAreNull(t *testing.T) {
	model := &testResultDataModel{}
	diags := testResultFlattenExtra(context.Background(), model, &test.TestCaseResult{Id: converter.Int(1)})
	require.False(t, diags.HasError(), "%v", diags)

	for name, v := range map[string]attr.Value{
		"priority": model.Priority, "project": model.Project, "release": model.Release,
		"release_reference": model.ReleaseReference, "reset_count": model.ResetCount,
		"resolution_state": model.ResolutionState, "resolution_state_id": model.ResolutionStateID,
		"result_group_type": model.ResultGroupType, "revision": model.Revision, "run_by": model.RunBy,
		"stack_trace": model.StackTrace, "started_date": model.StartedDate, "state": model.State,
		"sub_results": model.SubResults, "test_case": model.TestCase,
		"test_case_reference_id": model.TestCaseReferenceID, "test_case_revision": model.TestCaseRevision,
		"test_plan": model.TestPlan, "test_point": model.TestPoint, "test_run": model.TestRun,
		"test_suite": model.TestSuite,
	} {
		assert.True(t, v.IsNull(), "%s must be null when the service omits it", name)
	}
}

func TestUnitTestResultExtra_Schema_everyAttributeIsComputedAndModelled(t *testing.T) {
	attrs := testResultExtraAttributes()
	want := []string{
		"priority", "project", "release", "release_reference", "reset_count", "resolution_state",
		"resolution_state_id", "result_group_type", "revision", "run_by", "stack_trace", "started_date",
		"state", "sub_results", "test_case", "test_case_reference_id", "test_case_revision", "test_plan",
		"test_point", "test_run", "test_suite",
	}
	assert.Len(t, attrs, len(want))
	for _, name := range want {
		a, ok := attrs[name]
		require.True(t, ok, "missing attribute %s", name)
		assert.True(t, a.IsComputed(), "%s must be computed", name)
		assert.False(t, a.IsRequired() || a.IsOptional(), "%s is read-only", name)
	}
}

func TestUnitTestResultExtra_includeListAsksForSubResults(t *testing.T) {
	assert.Contains(t, string(testResultDetailsToInclude), "subResults")
	assert.Contains(t, string(testResultDetailsToInclude), "iterations")
	assert.Contains(t, string(testResultDetailsToInclude), "workItems")
}

func TestUnitTestResultExtra_Read_setsTheRemainingAttributes(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	testClient := azdosdkmocks.NewMockTestClient(ctrl)
	clients := &client.AggregatedClient{TestClient: testClient, Ctx: context.Background()}
	ds := &TestResultDataSource{client: clients}

	full := testResultExtraFullResult()
	testClient.EXPECT().GetTestResultById(clients.Ctx, gomock.Any()).Return(full, nil).Times(1)

	req, resp := testResultDetailReadConfig(t, ds)
	ds.Read(context.Background(), req, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model testResultDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, int64(2), model.Priority.ValueInt64())
	assert.Equal(t, "Completed", model.State.ValueString())
	assert.Len(t, model.SubResults.Elements(), 3)
	assert.Equal(t, "Contoso Web", testResultExtraString(t, model.Project.Attributes(), "name"))
}
