//go:build all || resource_test_suite_test_case

package testplan

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const testSuiteTestCaseProject = "44444444-4444-4444-4444-444444444444"

func testSuiteTestCaseResource(t *testing.T) (*TestSuiteTestCaseResource, *azdosdkmocks.MockTestplanClient) {
	t.Helper()
	mock := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	return &TestSuiteTestCaseResource{client: &client.AggregatedClient{TestPlanClient: mock, Ctx: context.Background()}}, mock
}

func testSuiteTestCaseFastSettle(t *testing.T) {
	t.Helper()
	timeout, interval := testSuiteTestCaseSettleTimeout, testSuiteTestCaseSettleInterval
	testSuiteTestCaseSettleTimeout, testSuiteTestCaseSettleInterval = 50*time.Millisecond, time.Millisecond
	t.Cleanup(func() { testSuiteTestCaseSettleTimeout, testSuiteTestCaseSettleInterval = timeout, interval })
}

func testSuiteTestCaseKeyFixture() testSuiteTestCaseKey {
	return testSuiteTestCaseKey{project: testSuiteTestCaseProject, planID: 5, suiteID: 7, testCaseID: 42}
}

// testSuiteTestCaseServed is the suite's entry for test case 42 with one point per configuration.
func testSuiteTestCaseServed(configurations ...int) []testplan.TestCase {
	points := make([]testplan.PointAssignment, 0, len(configurations))
	for i, id := range configurations {
		points = append(points, testplan.PointAssignment{Id: converter.Int(100 + i), ConfigurationId: converter.Int(id)})
	}
	return []testplan.TestCase{{WorkItem: &testplan.WorkItemDetails{Id: converter.Int(42)}, PointAssignments: &points}}
}

func testSuiteTestCaseOpenPlan() testSuiteTestCaseModel {
	return testSuiteTestCaseModel{
		ID:                              types.StringUnknown(),
		ProjectID:                       types.StringValue(testSuiteTestCaseProject),
		PlanID:                          types.StringValue("5"),
		SuiteID:                         types.StringValue("7"),
		TestCaseID:                      types.StringValue("42"),
		PointAssignmentConfigurationIDs: types.SetUnknown(types.StringType),
	}
}

func testSuiteTestCaseConfigurationSet(t *testing.T, ids ...string) types.Set {
	t.Helper()
	set, diags := types.SetValueFrom(context.Background(), types.StringType, append([]string{}, ids...))
	require.False(t, diags.HasError())
	return set
}

func testSuiteTestCaseState(t *testing.T, r *TestSuiteTestCaseResource, m testSuiteTestCaseModel) tfsdk.State {
	t.Helper()
	var schemaResp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &schemaResp)
	state := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, state.Set(context.Background(), &m).HasError())
	return state
}

func testSuiteTestCaseCreate(t *testing.T, r *TestSuiteTestCaseResource, m testSuiteTestCaseModel) *resource.CreateResponse {
	t.Helper()
	state := testSuiteTestCaseState(t, r, testSuiteTestCaseOpenPlan())
	plan := tfsdk.Plan{Schema: state.Schema, Raw: state.Raw}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: state.Schema, Raw: tftypes.NewValue(state.Schema.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
	return resp
}

func TestUnitTestSuiteTestCase_SchemaShape(t *testing.T) {
	var resp resource.SchemaResponse
	NewTestSuiteTestCaseResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	attrs := resp.Schema.Attributes

	for _, name := range []string{"project_id", "plan_id", "suite_id", "test_case_id"} {
		assert.True(t, attrs[name].IsRequired(), name)
	}
	set, ok := attrs["point_assignment_configuration_ids"].(schema.SetAttribute)
	require.True(t, ok)
	assert.True(t, set.IsOptional() && set.IsComputed())
}

func TestUnitTestSuiteTestCase_ConfigurationIdsValidator(t *testing.T) {
	var resp resource.SchemaResponse
	NewTestSuiteTestCaseResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	set := resp.Schema.Attributes["point_assignment_configuration_ids"].(schema.SetAttribute)

	for name, c := range map[string]struct {
		value    types.Set
		accepted bool
	}{
		"numbers":      {testSuiteTestCaseConfigurationSet(t, "1", "22"), true},
		"empty":        {testSuiteTestCaseConfigurationSet(t), false},
		"not a number": {testSuiteTestCaseConfigurationSet(t, "one"), false},
	} {
		rejected := false
		for _, v := range set.Validators {
			res := &validator.SetResponse{}
			v.ValidateSet(context.Background(), validator.SetRequest{ConfigValue: c.value}, res)
			rejected = rejected || res.Diagnostics.HasError()
		}
		assert.Equal(t, c.accepted, !rejected, name)
	}
}

func TestUnitTestSuiteTestCase_IdsMustBeNumbers(t *testing.T) {
	var resp resource.SchemaResponse
	NewTestSuiteTestCaseResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	for _, name := range []string{"plan_id", "suite_id", "test_case_id"} {
		attr := resp.Schema.Attributes[name].(schema.StringAttribute)
		for value, accepted := range map[string]bool{"12": true, "x": false, "": false, "1/2": false} {
			rejected := false
			for _, v := range attr.Validators {
				res := &validator.StringResponse{}
				v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, res)
				rejected = rejected || res.Diagnostics.HasError()
			}
			assert.Equal(t, accepted, !rejected, "%s=%q", name, value)
		}
	}
}

func TestUnitTestSuiteTestCase_Create_SendsTheConfigurationsAndBuildsStateFromTheResponse(t *testing.T) {
	r, mock := testSuiteTestCaseResource(t)
	var sent []testplan.SuiteTestCaseCreateUpdateParameters
	served := testSuiteTestCaseServed(3, 9)
	mock.EXPECT().AddTestCasesToSuite(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a testplan.AddTestCasesToSuiteArgs) (*[]testplan.TestCase, error) {
			sent = *a.SuiteTestCaseCreateUpdateParameters
			assert.Equal(t, 5, *a.PlanId)
			assert.Equal(t, 7, *a.SuiteId)
			return &served, nil
		})
	// no read: the write's own response is what the state is built from

	model := testSuiteTestCaseOpenPlan()
	model.PointAssignmentConfigurationIDs = testSuiteTestCaseConfigurationSet(t, "9", "3")
	resp := testSuiteTestCaseCreate(t, r, model)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, sent, 1)
	assert.Equal(t, 42, *sent[0].WorkItem.Id)
	require.Len(t, *sent[0].PointAssignments, 2)
	assert.Equal(t, 3, *(*sent[0].PointAssignments)[0].ConfigurationId, "configurations are sent in order")
	assert.Equal(t, 9, *(*sent[0].PointAssignments)[1].ConfigurationId)

	var got testSuiteTestCaseModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, testSuiteTestCaseProject+"/5/7/42", got.ID.ValueString())
	var ids []string
	require.False(t, got.PointAssignmentConfigurationIDs.ElementsAs(context.Background(), &ids, false).HasError())
	assert.ElementsMatch(t, []string{"3", "9"}, ids)
}

func TestUnitTestSuiteTestCase_Create_WithoutConfigurationsSendsNoPointsAndReadsTheDefault(t *testing.T) {
	r, mock := testSuiteTestCaseResource(t)
	var sent []testplan.SuiteTestCaseCreateUpdateParameters
	served := testSuiteTestCaseServed(1)
	mock.EXPECT().AddTestCasesToSuite(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a testplan.AddTestCasesToSuiteArgs) (*[]testplan.TestCase, error) {
			sent = *a.SuiteTestCaseCreateUpdateParameters
			return &served, nil
		})

	resp := testSuiteTestCaseCreate(t, r, testSuiteTestCaseOpenPlan())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Nil(t, sent[0].PointAssignments, "an open value is not sent")

	var got testSuiteTestCaseModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.False(t, got.PointAssignmentConfigurationIDs.IsUnknown(), "no attribute may stay unknown after apply")
	assert.Equal(t, 1, len(got.PointAssignmentConfigurationIDs.Elements()))
}

// The service is eventually consistent: a write's response, or the first reads, can still
// lack the test case or show the old configurations. Create polls until they agree and
// never builds state from the stale reading.
func TestUnitTestSuiteTestCase_Create_WaitsForAStaleRead(t *testing.T) {
	testSuiteTestCaseFastSettle(t)
	r, mock := testSuiteTestCaseResource(t)
	empty := []testplan.TestCase{}
	stale, fresh := testSuiteTestCaseServed(3), testSuiteTestCaseServed(3, 9)
	gomock.InOrder(
		mock.EXPECT().AddTestCasesToSuite(gomock.Any(), gomock.Any()).Return(&empty, nil), // the response does not show it yet
		mock.EXPECT().GetTestCase(gomock.Any(), gomock.Any()).Return(&empty, nil),
		mock.EXPECT().GetTestCase(gomock.Any(), gomock.Any()).Return(nil, testSuiteTestCaseNotFound()),
		mock.EXPECT().GetTestCase(gomock.Any(), gomock.Any()).Return(&stale, nil),
		mock.EXPECT().GetTestCase(gomock.Any(), gomock.Any()).Return(&fresh, nil),
	)

	model := testSuiteTestCaseOpenPlan()
	model.PointAssignmentConfigurationIDs = testSuiteTestCaseConfigurationSet(t, "3", "9")
	resp := testSuiteTestCaseCreate(t, r, model)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got testSuiteTestCaseModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, 2, len(got.PointAssignmentConfigurationIDs.Elements()))
}

func TestUnitTestSuiteTestCase_Create_ErrorsWhenTheServiceNeverShowsTheWrite(t *testing.T) {
	testSuiteTestCaseFastSettle(t)
	r, mock := testSuiteTestCaseResource(t)
	stale := testSuiteTestCaseServed(3)
	mock.EXPECT().AddTestCasesToSuite(gomock.Any(), gomock.Any()).Return(&stale, nil)
	mock.EXPECT().GetTestCase(gomock.Any(), gomock.Any()).Return(&stale, nil).AnyTimes()

	model := testSuiteTestCaseOpenPlan()
	model.PointAssignmentConfigurationIDs = testSuiteTestCaseConfigurationSet(t, "3", "9")
	resp := testSuiteTestCaseCreate(t, r, model)
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "the test case is in the suite: the resource is tracked so a destroy removes it")
	var got testSuiteTestCaseModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, 1, len(got.PointAssignmentConfigurationIDs.Elements()), "the state holds what the service reports")
}

func TestUnitTestSuiteTestCase_Create_RefusedWriteTracksNothing(t *testing.T) {
	r, mock := testSuiteTestCaseResource(t)
	mock.EXPECT().AddTestCasesToSuite(gomock.Any(), gomock.Any()).Return(nil, errors.New("refused"))
	resp := testSuiteTestCaseCreate(t, r, testSuiteTestCaseOpenPlan())
	require.True(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())
}

func testSuiteTestCaseNotFound() error {
	status := http.StatusNotFound
	return azuredevops.WrappedError{StatusCode: &status}
}

func TestUnitTestSuiteTestCase_Update_SendsTheNewConfigurationsAndWaitsForThem(t *testing.T) {
	testSuiteTestCaseFastSettle(t)
	r, mock := testSuiteTestCaseResource(t)
	stale, fresh := testSuiteTestCaseServed(3), testSuiteTestCaseServed(4, 6)
	var sent []testplan.SuiteTestCaseCreateUpdateParameters
	gomock.InOrder(
		mock.EXPECT().UpdateSuiteTestCases(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, a testplan.UpdateSuiteTestCasesArgs) (*[]testplan.TestCase, error) {
				sent = *a.SuiteTestCaseCreateUpdateParameters
				return &stale, nil // the response is stale
			}),
		mock.EXPECT().GetTestCase(gomock.Any(), gomock.Any()).Return(&stale, nil),
		mock.EXPECT().GetTestCase(gomock.Any(), gomock.Any()).Return(&fresh, nil),
	)

	stateModel := testSuiteTestCaseOpenPlan()
	stateModel.ID = types.StringValue(testSuiteTestCaseProject + "/5/7/42")
	stateModel.PointAssignmentConfigurationIDs = testSuiteTestCaseConfigurationSet(t, "3")
	planModel := stateModel
	planModel.PointAssignmentConfigurationIDs = testSuiteTestCaseConfigurationSet(t, "4", "6")
	state := testSuiteTestCaseState(t, r, stateModel)
	plan := tfsdk.Plan{Schema: state.Schema, Raw: state.Raw}
	require.False(t, plan.Set(context.Background(), &planModel).HasError())

	resp := resource.UpdateResponse{State: state}
	r.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: state}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, 42, *sent[0].WorkItem.Id)
	require.Len(t, *sent[0].PointAssignments, 2)
	var got testSuiteTestCaseModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	var ids []string
	require.False(t, got.PointAssignmentConfigurationIDs.ElementsAs(context.Background(), &ids, false).HasError())
	assert.ElementsMatch(t, []string{"4", "6"}, ids)
	assert.Equal(t, stateModel.ID.ValueString(), got.ID.ValueString())
}

func TestUnitTestSuiteTestCase_Read(t *testing.T) {
	model := testSuiteTestCaseOpenPlan()
	model.ID = types.StringValue(testSuiteTestCaseProject + "/5/7/42")
	model.PointAssignmentConfigurationIDs = testSuiteTestCaseConfigurationSet(t, "3")
	other := []testplan.TestCase{{WorkItem: &testplan.WorkItemDetails{Id: converter.Int(99)}}}
	served := testSuiteTestCaseServed(3, 3, 8) // one point per configuration, a configuration may repeat

	for name, c := range map[string]struct {
		list     *[]testplan.TestCase
		err      error
		removed  bool
		hasError bool
		want     []string
	}{
		"holds the test case":     {list: &served, want: []string{"3", "8"}},
		"another test case only":  {list: &other, removed: true},
		"empty answer":            {list: &[]testplan.TestCase{}, removed: true},
		"not found":               {err: testSuiteTestCaseNotFound(), removed: true},
		"another error is raised": {err: errors.New("boom"), hasError: true},
	} {
		r, mock := testSuiteTestCaseResource(t)
		mock.EXPECT().GetTestCase(gomock.Any(), gomock.Any()).Return(c.list, c.err)
		state := testSuiteTestCaseState(t, r, model)
		resp := resource.ReadResponse{State: state}
		r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)

		assert.Equal(t, c.hasError, resp.Diagnostics.HasError(), name)
		assert.Equal(t, c.removed, resp.State.Raw.IsNull(), name)
		if c.want != nil {
			var got testSuiteTestCaseModel
			require.False(t, resp.State.Get(context.Background(), &got).HasError())
			var ids []string
			require.False(t, got.PointAssignmentConfigurationIDs.ElementsAs(context.Background(), &ids, false).HasError())
			assert.ElementsMatch(t, c.want, ids, name)
		}
	}
}

func TestUnitTestSuiteTestCase_DeleteRemovesTheTestCaseFromTheSuite(t *testing.T) {
	model := testSuiteTestCaseOpenPlan()
	model.ID = types.StringValue(testSuiteTestCaseProject + "/5/7/42")
	model.PointAssignmentConfigurationIDs = testSuiteTestCaseConfigurationSet(t, "3")

	for name, c := range map[string]struct {
		err      error
		hasError bool
	}{"removed": {nil, false}, "already gone": {testSuiteTestCaseNotFound(), false}, "refused": {errors.New("refused"), true}} {
		r, mock := testSuiteTestCaseResource(t)
		mock.EXPECT().RemoveTestCasesFromSuite(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, a testplan.RemoveTestCasesFromSuiteArgs) error {
				assert.Equal(t, "42", *a.TestCaseIds)
				assert.Equal(t, 5, *a.PlanId)
				assert.Equal(t, 7, *a.SuiteId)
				return c.err
			})
		resp := resource.DeleteResponse{}
		r.Delete(context.Background(), resource.DeleteRequest{State: testSuiteTestCaseState(t, r, model)}, &resp)
		assert.Equal(t, c.hasError, resp.Diagnostics.HasError(), name)
	}
}

func TestUnitTestSuiteTestCase_ImportState(t *testing.T) {
	r, mock := testSuiteTestCaseResource(t)
	served := testSuiteTestCaseServed(3)
	mock.EXPECT().GetTestCase(gomock.Any(), gomock.Any()).Return(&served, nil)
	empty := testSuiteTestCaseState(t, r, testSuiteTestCaseOpenPlan())
	empty.Raw = tftypes.NewValue(empty.Schema.Type().TerraformType(context.Background()), nil)

	resp := resource.ImportStateResponse{State: empty}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: testSuiteTestCaseProject + "/5/7/42"}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got testSuiteTestCaseModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "5", got.PlanID.ValueString())
	assert.Equal(t, "7", got.SuiteID.ValueString())
	assert.Equal(t, "42", got.TestCaseID.ValueString())
	assert.Equal(t, testSuiteTestCaseProject, got.ProjectID.ValueString())

	for _, bad := range []string{"", "x", "p/5/7", "p/5/7/42/1", "p/a/7/42", "/5/7/42", "p/5/7/"} {
		resp := resource.ImportStateResponse{State: empty}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, &resp)
		assert.True(t, resp.Diagnostics.HasError(), "%q", bad)
	}

	// a test case the suite does not hold is an import error, not an empty resource
	missing := []testplan.TestCase{}
	mock.EXPECT().GetTestCase(gomock.Any(), gomock.Any()).Return(&missing, nil)
	resp = resource.ImportStateResponse{State: empty}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: testSuiteTestCaseProject + "/5/7/42"}, &resp)
	assert.True(t, resp.Diagnostics.HasError())
}
