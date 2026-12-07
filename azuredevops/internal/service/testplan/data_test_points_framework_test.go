//go:build all || test_09

package testplan

import (
	"context"
	"errors"
	"testing"
	"time"

	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func test09PointsInput() testPointsDataModel {
	return testPointsDataModel{
		ID: types.StringNull(), ProjectID: types.StringValue("Fabrikam"), PlanID: types.StringValue("7"), SuiteID: types.StringValue("8"),
		TestCaseID: types.StringNull(), TestPointIDs: types.ListNull(types.StringType),
		IsRecursive: types.BoolNull(), IncludePointDetails: types.BoolNull(),
		Points: types.ListNull(types.ObjectType{AttrTypes: testPointsAttrTypes}),
	}
}

func test09PointFixture(id int, testerID string) testplan.TestPoint {
	updated := azuredevops.Time{Time: time.Date(2026, 5, 2, 10, 0, 0, 0, time.UTC)}
	outcome := testplan.Outcome("passed")
	failure := testplan.FailureType("regression")
	point := testplan.TestPoint{
		Id: converter.Int(id), Comment: converter.String("note"), IsActive: converter.Bool(true), IsAutomated: converter.Bool(false),
		Configuration:     &testplan.TestConfigurationReference{Id: converter.Int(213), Name: converter.String("Windows 10")},
		TestCaseReference: &testplan.TestCaseReference{Id: converter.Int(900), Name: converter.String("Login works"), State: converter.String("Design")},
		TestPlan:          &testplan.TestPlanReference{Id: converter.Int(7)},
		TestSuite:         &testplan.TestSuiteReference{Id: converter.Int(8), Name: converter.String("Smoke")},
		LastUpdatedDate:   &updated, LastUpdatedBy: &webapi.IdentityRef{DisplayName: converter.String("Bob Updater")},
		Results: &testplan.TestPointResults{Outcome: &outcome, FailureType: &failure, LastTestRunId: converter.Int(55)},
	}
	if testerID != "" {
		point.Tester = &webapi.IdentityRef{Id: converter.String(testerID), DisplayName: converter.String("Ada Tester"), UniqueName: converter.String("ada.tester")}
	}
	return point
}

func TestUnitTestPointsDataSource_Schema(t *testing.T) {
	ds := NewTestPointsDataSource()
	meta := datasource.MetadataResponse{}
	ds.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_test_points", meta.TypeName)

	s := datasource.SchemaResponse{}
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &s)
	require.False(t, s.Diagnostics.HasError(), "%v", s.Diagnostics)
	attrs := s.Schema.Attributes
	for _, name := range []string{"project_id", "plan_id", "suite_id"} {
		assert.True(t, attrs[name].IsRequired(), name)
	}
	for _, name := range []string{"test_case_id", "test_point_ids", "is_recursive", "include_point_details"} {
		assert.True(t, attrs[name].IsOptional(), name)
	}
	assert.True(t, attrs["points"].IsComputed())
}

func TestUnitTestPointsDataSource_ReadPassesFiltersAndMapsPoints(t *testing.T) {
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	m.EXPECT().GetPointsList(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args testplan.GetPointsListArgs) (*testplan.GetPointsListResponseValue, error) {
			assert.Equal(t, "Fabrikam", *args.Project)
			assert.Equal(t, 7, *args.PlanId)
			assert.Equal(t, 8, *args.SuiteId)
			assert.Equal(t, "900", *args.TestCaseId)
			assert.Equal(t, "1,2", *args.TestPointIds)
			assert.True(t, *args.IsRecursive)
			assert.False(t, *args.IncludePointDetails)
			assert.True(t, *args.ReturnIdentityRef)
			return &testplan.GetPointsListResponseValue{Value: []testplan.TestPoint{test09PointFixture(1, "tester-1")}}, nil
		},
	)
	ds := &TestPointsDataSource{client: &client.AggregatedClient{TestPlanClient: m, Ctx: context.Background()}}

	in := test09PointsInput()
	in.TestCaseID = types.StringValue("900")
	ids, diags := types.ListValueFrom(context.Background(), types.StringType, []string{"1", "2"})
	require.False(t, diags.HasError())
	in.TestPointIDs = ids
	in.IsRecursive = types.BoolValue(true)
	in.IncludePointDetails = types.BoolValue(false)
	var out testPointsDataModel
	resp := test09DataRead(t, ds, &in, &out)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "Fabrikam/7/8", out.ID.ValueString())
	require.Len(t, out.Points.Elements(), 1)
	p := out.Points.Elements()[0].(types.Object).Attributes()
	want := map[string]attr.Value{
		"id": types.StringValue("1"), "plan_id": types.StringValue("7"), "suite_id": types.StringValue("8"), "suite_name": types.StringValue("Smoke"),
		"test_case_id": types.StringValue("900"), "test_case_name": types.StringValue("Login works"), "test_case_state": types.StringValue("Design"),
		"configuration_id": types.StringValue("213"), "configuration_name": types.StringValue("Windows 10"),
		"comment": types.StringValue("note"), "is_active": types.BoolValue(true), "is_automated": types.BoolValue(false),
		"tester_id": types.StringValue("tester-1"), "tester_display_name": types.StringValue("Ada Tester"), "tester_unique_name": types.StringValue("ada.tester"),
		"last_updated_date": types.StringValue("2026-05-02T10:00:00Z"), "last_updated_by_display_name": types.StringValue("Bob Updater"),
		"outcome": types.StringValue("passed"), "failure_type": types.StringValue("regression"), "last_test_run_id": types.Int64Value(55),
	}
	for k, v := range want {
		assert.Equal(t, v, p[k], k)
	}
	// What the service did not send is null.
	for _, k := range []string{"last_reset_to_active", "state", "last_result_id", "last_run_build_number"} {
		assert.True(t, p[k].IsNull(), k)
	}
}

func TestUnitTestPointsDataSource_ReadUnassignedPointHasNullTester(t *testing.T) {
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	m.EXPECT().GetPointsList(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args testplan.GetPointsListArgs) (*testplan.GetPointsListResponseValue, error) {
			assert.Nil(t, args.TestCaseId)
			assert.Nil(t, args.TestPointIds)
			assert.Nil(t, args.IsRecursive)
			return &testplan.GetPointsListResponseValue{Value: []testplan.TestPoint{test09PointFixture(1, "")}}, nil
		},
	)
	ds := &TestPointsDataSource{client: &client.AggregatedClient{TestPlanClient: m, Ctx: context.Background()}}

	in := test09PointsInput()
	var out testPointsDataModel
	resp := test09DataRead(t, ds, &in, &out)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	p := out.Points.Elements()[0].(types.Object).Attributes()
	assert.True(t, p["tester_id"].IsNull())
	assert.True(t, p["tester_display_name"].IsNull())
}

func TestUnitTestPointsDataSource_ReadPages(t *testing.T) {
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	gomock.InOrder(
		m.EXPECT().GetPointsList(gomock.Any(), gomock.Any()).Return(&testplan.GetPointsListResponseValue{
			Value: []testplan.TestPoint{test09PointFixture(1, "")}, ContinuationToken: "more",
		}, nil),
		m.EXPECT().GetPointsList(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args testplan.GetPointsListArgs) (*testplan.GetPointsListResponseValue, error) {
				require.NotNil(t, args.ContinuationToken)
				assert.Equal(t, "more", *args.ContinuationToken)
				return &testplan.GetPointsListResponseValue{Value: []testplan.TestPoint{test09PointFixture(2, "")}}, nil
			},
		),
	)
	ds := &TestPointsDataSource{client: &client.AggregatedClient{TestPlanClient: m, Ctx: context.Background()}}

	in := test09PointsInput()
	var out testPointsDataModel
	resp := test09DataRead(t, ds, &in, &out)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Len(t, out.Points.Elements(), 2)
}

func TestUnitTestPointsDataSource_ReadRejectsANonNumericPlanOrSuite(t *testing.T) {
	for name, mutate := range map[string]func(*testPointsDataModel){
		"plan_id":  func(m *testPointsDataModel) { m.PlanID = types.StringValue("seven") },
		"suite_id": func(m *testPointsDataModel) { m.SuiteID = types.StringValue("0") },
	} {
		t.Run(name, func(t *testing.T) {
			m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
			ds := &TestPointsDataSource{client: &client.AggregatedClient{TestPlanClient: m, Ctx: context.Background()}}
			in := test09PointsInput()
			mutate(&in)
			var out testPointsDataModel
			resp := test09DataRead(t, ds, &in, &out)
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), name)
		})
	}
}

func TestUnitTestPointsDataSource_ReadReturnsTheAPIError(t *testing.T) {
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	m.EXPECT().GetPointsList(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied"))
	ds := &TestPointsDataSource{client: &client.AggregatedClient{TestPlanClient: m, Ctx: context.Background()}}

	in := test09PointsInput()
	var out testPointsDataModel
	resp := test09DataRead(t, ds, &in, &out)

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
}
